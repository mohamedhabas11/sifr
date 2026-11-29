package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"time"

	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	aws "github.com/aws/aws-sdk-go-v2/aws"
)

// LocalBlobStore implements BlobStore on the local filesystem, mapping a
// storage id onto `<dir>/<key>.enc`, exactly like the pre-abstraction backend.
type LocalBlobStore struct {
	Dir string
}

func NewLocalBlobStore(dir string) *LocalBlobStore {
	return &LocalBlobStore{Dir: dir}
}

// blobPath resolves a logical blob key onto its on-disk path.
func (b *LocalBlobStore) blobPath(key string) string {
	return b.Dir + string(os.PathSeparator) + key + ".enc"
}

// Put writes a complete blob under key, truncating to the written length.
func (b *LocalBlobStore) Put(ctx context.Context, key string, r io.Reader, ttl time.Duration) error {
	filePath := b.blobPath(key)
	file, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if seeker, ok := r.(interface{ Seek(int64, int) (int64, error) }); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			_ = file.Close()
			return err
		}
	}
	written, err := io.Copy(file, r)
	if err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Truncate(int64(written)); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}

	now := time.Now().UTC()
	if err := os.Chtimes(filePath, now, now.Add(ttl)); err != nil {
		return err
	}
	return nil
}

// Open returns a reader over the blob under key.
func (b *LocalBlobStore) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	file, err := os.Open(b.blobPath(key))
	if err != nil {
		return nil, err
	}
	return file, nil
}

// Delete removes the blob under key.
func (b *LocalBlobStore) Delete(ctx context.Context, key string) error {
	return os.Remove(b.blobPath(key))
}

// PutChunk writes one slice of a chunked upload and returns an ETag. The
// local adapter writes the slice at its offset in the assembled blob (part
// numbers are 1-based, mirroring S3); the S3 adapter uploads it as a multipart
// part of the upload identified by key.
func (b *LocalBlobStore) PutChunk(ctx context.Context, key string, partNumber int, r io.Reader, size int64) (string, error) {
	hasher := sha256.New()
	if seeker, ok := r.(interface{ Seek(int64, int) (int64, error) }); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
	}
	written, err := io.Copy(hasher, r)
	if err != nil {
		return "", err
	}
	if written != size {
		return "", io.ErrShortWrite
	}
	etag := hex.EncodeToString(hasher.Sum(nil))

	offset := int64(partNumber-1) * fileChunkBytes
	filePath := b.blobPath(key)
	file, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return "", err
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		_ = file.Close()
		return "", err
	}
	if seeker, ok := r.(interface{ Seek(int64, int) (int64, error) }); ok {
		if _, err := seeker.Seek(offset, io.SeekStart); err != nil {
			_ = file.Close()
			return "", err
		}
	}
	written, err = io.Copy(file, r)
	if err != nil {
		_ = file.Close()
		return "", err
	}
	if err := file.Truncate(offset + written); err != nil {
		_ = file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}

	now := time.Now().UTC()
	if err := os.Chtimes(filePath, now, now.Add(fileUploadTTL)); err != nil {
		return "", err
	}
	return etag, nil
}

// CompleteUpload finalises a chunked upload. For local the slices were written
// at their part offsets already, so finalisation needs no further action.
func (b *LocalBlobStore) CompleteUpload(ctx context.Context, uploadID string, parts []BlobPart) error {
	return nil
}

// AbortUpload abandons an in-progress local upload; the janitor sweeps it.
func (b *LocalBlobStore) AbortUpload(ctx context.Context, uploadID string) error {
	return nil
}

// S3BlobStore implements BlobStore on top of an S3-compatible object store
// (AWS S3 or MinIO). Chunked uploads map onto S3 multipart upload: parts are
// uploaded as they arrive and completed (or aborted) by the upload state
// machine.
type S3BlobStore struct {
	client *awss3.Client
	bucket string
	// parts accumulates uploaded parts per upload id so CompleteUpload can
	// finish exactly the upload that was started. State is per process, which
	// matches the single-replica deployment topology (ADR-006).
	parts map[string][]BlobPart
}

func NewS3BlobStore(client *awss3.Client, bucket string) *S3BlobStore {
	return &S3BlobStore{client: client, bucket: bucket, parts: map[string][]BlobPart{}}
}

func (b *S3BlobStore) Put(ctx context.Context, key string, r io.Reader, ttl time.Duration) error {
	input := &awss3.PutObjectInput{Bucket: &b.bucket, Key: &key, Body: r}
	_, err := b.client.PutObject(ctx, input)
	return err
}

func (b *S3BlobStore) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	input := &awss3.GetObjectInput{Bucket: &b.bucket, Key: &key}
	output, err := b.client.GetObject(ctx, input)
	if err != nil {
		return nil, err
	}
	return output.Body, nil
}

func (b *S3BlobStore) Delete(ctx context.Context, key string) error {
	input := &awss3.DeleteObjectInput{Bucket: &b.bucket, Key: &key}
	_, err := b.client.DeleteObject(ctx, input)
	return err
}

func (b *S3BlobStore) PutChunk(ctx context.Context, uploadID string, partNumber int, r io.Reader, size int64) (string, error) {
	input := &awss3.UploadPartInput{
		Bucket:      &b.bucket,
		UploadId:   &uploadID,
		PartNumber: aws.Int32(int32(partNumber)),
		Body:        r,
		ContentLength: &size,
	}
	output, err := b.client.UploadPart(ctx, input)
	if err != nil {
		return "", err
	}
	etag := ""
	if output.ETag != nil {
		etag = *output.ETag
	}
	b.parts[uploadID] = append(b.parts[uploadID], BlobPart{PartNumber: partNumber, ETag: etag})
	return etag, nil
}

func (b *S3BlobStore) CompleteUpload(ctx context.Context, uploadID string, parts []BlobPart) error {
	toComplete := parts
	if len(toComplete) == 0 {
		toComplete = b.parts[uploadID]
		b.parts[uploadID] = nil
	}
	completeParts := make([]s3types.CompletedPart, 0, len(toComplete))
	for _, part := range toComplete {
		pn := int32(part.PartNumber)
		etag := part.ETag
		completeParts = append(completeParts, s3types.CompletedPart{
			PartNumber: &pn,
			ETag:       &etag,
		})
	}
	input := &awss3.CompleteMultipartUploadInput{
		Bucket:   &b.bucket,
		UploadId: &uploadID,
		MultipartUpload: &s3types.CompletedMultipartUpload{
			Parts: completeParts,
		},
	}
	_, err := b.client.CompleteMultipartUpload(ctx, input)
	return err
}

func (b *S3BlobStore) AbortUpload(ctx context.Context, uploadID string) error {
	input := &awss3.AbortMultipartUploadInput{Bucket: &b.bucket, UploadId: &uploadID}
	_, err := b.client.AbortMultipartUpload(ctx, input)
	return err
}

// CleanupExpiredBlobs lists objects under a key prefix and deletes the ones
// whose modified time is older than the given cutoff. It backs the file janitor
// for object stores that cannot express per-object TTLs.
func (b *S3BlobStore) CleanupExpiredBlobs(ctx context.Context, prefix string, cutoff time.Time) error {
	paginator := awss3.NewListObjectsV2Paginator(b.client, &awss3.ListObjectsV2Input{
		Bucket: &b.bucket,
		Prefix: &prefix,
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return err
		}
		for _, obj := range page.Contents {
			if obj.Key == nil || obj.LastModified == nil {
				continue
			}
			if obj.LastModified.Before(cutoff) {
				if err := b.Delete(ctx, *obj.Key); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
