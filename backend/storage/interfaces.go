package main

import (
	"context"
	"io"
	"time"
)

// MetadataStore persists secret + file metadata behind TTL and atomic
// at-most-once consumption semantics, plus the operational counters and the
// chunked file-upload state. It is the storage abstraction behind the
// /api/* handlers; the concrete adapters are the Redis-backed default, the
// embedded SQLite metadata store and the PostgreSQL metadata store.
type MetadataStore interface {
	// SaveMessage stores an encrypted secret value under a fresh unique key
	// and records its TTL + view accounting. It returns the new storage id.
	SaveMessage(ctx context.Context, value []byte, duration time.Duration, views int) (string, error)

	// ConsumeMessage reads, validates and consumes a single view of a text
	// secret. It returns the stored message, the views left after the read,
	// the remaining TTL in seconds and the status ("ok", "wrong key", "no
	// message", "error" or "retry" on contention).
	ConsumeMessage(ctx context.Context, id string, hashedKey string) (StoredMessage, int, int, string, error)

	// ReserveFileDownload atomically reserves one authorized download of an
	// encrypted file blob and opens the blob. It returns the reservation, the
	// status ("ok", "wrong key", "no message", "error" or "retry") and owns
	// closing the open descriptor on failure.
	ReserveFileDownload(ctx context.Context, id string, hashedKey string) (FileDownloadReservation, string, error)

	// SecretsExist reports which of the given ids still have a stored
	// secret. It is read-only and never consumes.
	SecretsExist(ctx context.Context, ids []string) (map[string]bool, error)

	// SaveFileRecord creates the file record unless the storage id already
	// exists (idempotent publish). It reports whether the record was created.
	SaveFileRecord(ctx context.Context, storeKey string, value []byte, ttl time.Duration) (bool, error)

	// File-upload (chunked send) state, keyed by the client-generated upload
	// id. Abandoned uploads expire (fileUploadTTL).
	LoadFileUpload(ctx context.Context, uploadID string) (FileUploadRecord, bool, error)
	StartFileUpload(ctx context.Context, uploadID string, candidate FileUpload) (FileUploadRecord, error)
	ClaimFileUploadChunk(ctx context.Context, uploadID string, index int, sum string) (bool, error)
	RecordFileUploadChunk(ctx context.Context, uploadID string, storeKey string, index int) (int64, error)
	LoadFileUploadHashes(ctx context.Context, uploadID string) (map[string]string, error)
	PublishFileUpload(ctx context.Context, uploadID string, upload FileUploadRecord, hashes map[string]string) error
	LockFileUploadFinish(ctx context.Context, uploadID string) (bool, error)
	UnlockFileUploadFinish(ctx context.Context, uploadID string) error

	// Counter bookkeeping for stored secrets / files and buffered flushes.
	IncrementStoredSecrets(ctx context.Context, views int, now time.Time) error
	IncrementStoredFiles(ctx context.Context, views int, now time.Time) error
	FlushCounters(ctx context.Context, pending pendingCounters, now time.Time) error
	GetOverallStoredCounter(ctx context.Context, kind storedCounterKind) (int64, error)
}

// BlobStore holds the encrypted file blobs (the `<id>.enc` ciphertext) that
// file secrets reference. The local adapter maps a storage id onto a file in
// the configured directory; the S3 adapter maps it onto an S3-compatible object.
// The final-view download deletes the blob through this interface, so the
// blob backend never leaks implementation details into the metadata store.
type BlobStore interface {
	// Put writes a complete blob under key (creating or overwriting it) and
	// stamps its expiry.
	Put(ctx context.Context, key string, r io.Reader, ttl time.Duration) error
	// Open returns a reader for the blob under key. A missing blob surfaces
	// as an error so the reservation can retire the metadata record.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes the blob under key.
	Delete(ctx context.Context, key string) error
	// PutChunk writes one slice of an in-progress chunked upload and returns
	// its ETag (the local adapter returns a content hash).
	PutChunk(ctx context.Context, uploadID string, partNumber int, r io.Reader, size int64) (string, error)
	// CompleteUpload finalises a chunked upload with the parts written so far.
	CompleteUpload(ctx context.Context, uploadID string, parts []BlobPart) error
	// AbortUpload gives up on an in-progress chunked upload.
	AbortUpload(ctx context.Context, uploadID string) error
}

// BlobPart identifies one completed slice of a chunked upload.
type BlobPart struct {
	PartNumber int
	ETag       string
}

// Storage row kinds. A secret row is either a text secret (kind 0, ciphertext
// JSON in `message`) or a file secret (kind 1, blob key in `file_uri`).
const (
	secretKindText = 0
	secretKindFile = 1
)
