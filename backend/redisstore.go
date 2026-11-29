package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/go-redis/redis"
)

// RedisMetadataStore adapts the existing Redis-backed implementation onto the
// MetadataStore interface. It is the default metadata backend and remains
// selectable while the PostgreSQL / SQLite adapters take over the MVP
// topologies.
type RedisMetadataStore struct {
	client *redis.Client
	blob   BlobStore
}

// NewRedisMetadataStore wraps the existing Redis-backed storage operations.
func NewRedisMetadataStore(client *redis.Client, blob BlobStore) *RedisMetadataStore {
	return &RedisMetadataStore{client: client, blob: blob}
}

func (s *RedisMetadataStore) SaveMessage(ctx context.Context, value []byte, duration time.Duration, views int) (string, error) {
	return saveToStorage(value, duration, views)
}

func (s *RedisMetadataStore) ConsumeMessage(ctx context.Context, id string, hashedKey string) (StoredMessage, int, int, string, error) {
	return consumeMessageFromStorage(id, hashedKey)
}

func (s *RedisMetadataStore) ReserveFileDownload(ctx context.Context, id string, hashedKey string) (FileDownloadReservation, string, error) {
	return reserveFileDownload(id, hashedKey)
}

func (s *RedisMetadataStore) SecretsExist(ctx context.Context, ids []string) (map[string]bool, error) {
	return secretsExist(ids)
}

func (s *RedisMetadataStore) SaveFileRecord(ctx context.Context, storeKey string, value []byte, ttl time.Duration) (bool, error) {
	return s.client.SetNX(getFileStoreKey(storeKey), value, ttl).Result()
}

func (s *RedisMetadataStore) LoadFileUpload(ctx context.Context, uploadID string) (FileUploadRecord, bool, error) {
	return loadFileUpload(s.client, uploadID)
}

func (s *RedisMetadataStore) StartFileUpload(ctx context.Context, uploadID string, candidate FileUpload) (FileUploadRecord, error) {
	if err := os.MkdirAll(fileStorageDir, 0750); err != nil {
		return FileUploadRecord{}, err
	}
	for attempt := 0; attempt < maxStorageIDAttempts; attempt++ {
		storeKey, err := generateStorageID()
		if err != nil {
			return FileUploadRecord{}, err
		}
		filePath := filepath.Join(fileStorageDir, storeKey+".enc")
		reserved, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return FileUploadRecord{}, err
		}
		_ = reserved.Close()
		now := time.Now().UTC()
		if err := os.Chtimes(filePath, now, now.Add(fileUploadTTL)); err != nil {
			_ = os.Remove(filePath)
			return FileUploadRecord{}, err
		}
		candidate.StoreKey = storeKey
		upload, err := claimFileUpload(s.client, uploadID, candidate)
		if err != nil || upload.StoreKey != storeKey {
			_ = os.Remove(filePath)
		}
		return upload, err
	}
	return FileUploadRecord{}, errStorageIDCollision
}

func (s *RedisMetadataStore) ClaimFileUploadChunk(ctx context.Context, uploadID string, index int, sum string) (bool, error) {
	return claimFileUploadChunk(s.client, uploadID, index, sum)
}

func (s *RedisMetadataStore) RecordFileUploadChunk(ctx context.Context, uploadID string, storeKey string, index int) (int64, error) {
	return recordFileUploadChunk(s.client, uploadID, storeKey, index)
}

func (s *RedisMetadataStore) LoadFileUploadHashes(ctx context.Context, uploadID string) (map[string]string, error) {
	return loadFileUploadHashes(s.client, uploadID)
}

func (s *RedisMetadataStore) PublishFileUpload(ctx context.Context, uploadID string, upload FileUploadRecord, hashes map[string]string) error {
	return publishFileUpload(s.client, uploadID, upload)
}

func (s *RedisMetadataStore) LockFileUploadFinish(ctx context.Context, uploadID string) (bool, error) {
	return lockFileUploadFinish(s.client, uploadID)
}

func (s *RedisMetadataStore) UnlockFileUploadFinish(ctx context.Context, uploadID string) error {
	return unlockFileUploadFinish(s.client, uploadID)
}

func (s *RedisMetadataStore) IncrementStoredSecrets(ctx context.Context, views int, now time.Time) error {
	return incrementStoredSecretCountersWithClient(s.client, views, now)
}

func (s *RedisMetadataStore) IncrementStoredFiles(ctx context.Context, views int, now time.Time) error {
	return incrementStoredFileCountersWithClient(s.client, views, now)
}

func (s *RedisMetadataStore) FlushCounters(ctx context.Context, pending pendingCounters, now time.Time) error {
	return flushCountersWithClient(s.client, pending, now)
}

func (s *RedisMetadataStore) GetOverallStoredCounter(ctx context.Context, kind storedCounterKind) (int64, error) {
	return getOverallStoredCounterFromRedis(kind)
}

// compile-time interface assertion.
var _ MetadataStore = (*RedisMetadataStore)(nil)
