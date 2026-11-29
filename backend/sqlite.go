package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

// sqliteSchema is the MVP metadata schema, kept equivalent to the PostgreSQL
// one. SQLite is metadata-only; file blobs live in the BlobStore (local FS or
// S3).
const sqliteSchema = `
CREATE TABLE IF NOT EXISTS secrets (
    id TEXT PRIMARY KEY,
    kind INTEGER NOT NULL,
    encrypted INTEGER NOT NULL,
    message TEXT,
    file_uri TEXT,
    hashed_key TEXT NOT NULL,
    version INTEGER NOT NULL,
    views INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS file_uploads (
    upload_id TEXT PRIMARY KEY,
    store_key TEXT NOT NULL,
    chunks INTEGER NOT NULL,
    hashed_key TEXT NOT NULL,
    version INTEGER NOT NULL,
    duration INTEGER NOT NULL,
    views INTEGER NOT NULL,
    published INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS file_upload_hashes (
    upload_id TEXT NOT NULL,
    chunk_index INTEGER NOT NULL,
    sum TEXT NOT NULL,
    PRIMARY KEY (upload_id, chunk_index)
);
CREATE TABLE IF NOT EXISTS file_upload_chunks (
    upload_id TEXT NOT NULL,
    chunk_index INTEGER NOT NULL,
    received_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (upload_id, chunk_index)
);
CREATE TABLE IF NOT EXISTS file_upload_locks (
    upload_id TEXT PRIMARY KEY,
    locked_until INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS counters (
    key TEXT PRIMARY KEY,
    value INTEGER NOT NULL DEFAULT 0,
    expires_at TEXT
);
`

// SQLiteMetadataStore implements MetadataStore on an embedded SQLite database
// via database/sql. Consumption uses BEGIN IMMEDIATE transactions so reads are
// serialized and at-most-once.
type SQLiteMetadataStore struct {
	db *sql.DB
	blob BlobStore
}

// NewSQLiteMetadataStore opens the embedded SQLite metadata database and
// applies the MVP schema. The blob store holds the encrypted file blobs.
func NewSQLiteMetadataStore(db *sql.DB, blob BlobStore) *SQLiteMetadataStore {
	if _, err := db.ExecContext(context.Background(), "PRAGMA busy_timeout = 5000"); err != nil {
		log.Printf("storage: sqlite pragma error: %v", err)
		return nil
	}
	if _, err := db.ExecContext(context.Background(), sqliteSchema); err != nil {
		log.Printf("storage: sqlite schema error: %v", err)
		return nil
	}
	return &SQLiteMetadataStore{db: db, blob: blob}
}

func (s *SQLiteMetadataStore) SaveMessage(ctx context.Context, value []byte, duration time.Duration, views int) (string, error) {
	var stored StoredMessage
	if err := json.Unmarshal(value, &stored); err != nil {
		return "", err
	}
	for attempt := 0; attempt < maxStorageIDAttempts; attempt++ {
		newKey, err := generateStorageID()
		if err != nil {
			return "", err
		}
		result, err := s.db.ExecContext(ctx, `
			INSERT INTO secrets (id, kind, encrypted, message, file_uri, hashed_key, version, views, expires_at)
			VALUES (?, ?, 1, ?, NULL, ?, ?, ?, ?)
		`, newKey, secretKindText, string(value), stored.HashedKey, stored.Version, stored.Views, time.Now().Add(duration).Unix())
		if err == nil {
			affected, raErr := result.RowsAffected()
			if raErr != nil {
				return "", raErr
			}
			if affected == 1 {
				return newKey, nil
			}
		}
		if attempt == maxStorageIDAttempts-1 {
			return "", errStorageIDCollision
		}
	}
	return "", errStorageIDCollision
}

func (s *SQLiteMetadataStore) ConsumeMessage(ctx context.Context, id string, hashedKey string) (StoredMessage, int, int, string, error) {
	return s.consumeText(ctx, id, hashedKey)
}

func (s *SQLiteMetadataStore) consumeText(ctx context.Context, id string, hashedKey string) (StoredMessage, int, int, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return StoredMessage{}, 0, 0, "error", err
	}
	defer func() { _ = tx.Rollback() }()

	var encrypted int
	var message sql.NullString
	var fileUri sql.NullString
	var storedHash string
	var version int
	var views int
	var expiresAt int64
	if err := tx.QueryRowContext(ctx, `
		SELECT encrypted, message, file_uri, hashed_key, version, views, expires_at
		FROM secrets WHERE id = ? AND kind = ?
	`, id, secretKindText).Scan(&encrypted, &message, &fileUri, &storedHash, &version, &views, &expiresAt); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return StoredMessage{}, 0, 0, "no message", nil
		}
		return StoredMessage{}, 0, 0, "error", err
	}

	if !tokenMatchesStored(storedHash, version, hashedKey) {
		_ = tx.Rollback()
		return StoredMessage{}, 0, 0, "wrong key", nil
	}

	current := StoredMessage{
		Encrypted: true,
		HashedKey: storedHash,
		Version:   version,
		Views:     views,
	}
	if err := json.Unmarshal([]byte(message.String), &current); err != nil {
		// Backward compat: column may hold the raw ciphertext.
		current.Message = message.String
	}

	if views > 1 {
		expiresIn := time.Unix(expiresAt, 0).Sub(time.Now().UTC())
		if expiresIn > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE secrets SET views = views - 1 WHERE id = ? AND kind = ?`, id, secretKindText); err != nil {
				_ = tx.Rollback()
				return StoredMessage{}, 0, 0, "error", err
			}
			if err := tx.Commit(); err != nil {
				return StoredMessage{}, 0, 0, "error", err
			}
			return current, views - 1, int(expiresIn / time.Second), "ok", nil
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM secrets WHERE id = ? AND kind = ?`, id, secretKindText); err != nil {
		_ = tx.Rollback()
		return StoredMessage{}, 0, 0, "error", err
	}
	if err := tx.Commit(); err != nil {
		return StoredMessage{}, 0, 0, "error", err
	}
	return current, 0, 0, "ok", nil
}

func (s *SQLiteMetadataStore) ReserveFileDownload(ctx context.Context, id string, hashedKey string) (FileDownloadReservation, string, error) {
	if !isValidHashedKey(hashedKey) {
		return FileDownloadReservation{}, "wrong key", nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FileDownloadReservation{}, "error", err
	}
	defer func() { _ = tx.Rollback() }()

	var encrypted int
	var message sql.NullString
	var fileUri sql.NullString
	var storedHash string
	var version int
	var views int
	var expiresAt int64
	if err := tx.QueryRowContext(ctx, `
		SELECT encrypted, message, file_uri, hashed_key, version, views, expires_at
		FROM secrets WHERE id = ? AND kind = ?
	`, id, secretKindFile).Scan(&encrypted, &message, &fileUri, &storedHash, &version, &views, &expiresAt); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return FileDownloadReservation{}, "no message", nil
		}
		return FileDownloadReservation{}, "error", err
	}

	if !tokenMatchesStored(storedHash, version, hashedKey) {
		_ = tx.Rollback()
		return FileDownloadReservation{}, "wrong key", nil
	}

	current := StoredFile{
		Encrypted: true,
		FileUri:   fileUri.String,
		HashedKey: storedHash,
		Version:   version,
		Views:     views,
	}

	reader, err := s.blob.Open(ctx, id)
	if err != nil {
		if _, delErr := tx.ExecContext(ctx, `DELETE FROM secrets WHERE id = ? AND kind = ?`, id, secretKindFile); delErr != nil {
			_ = tx.Rollback()
			return FileDownloadReservation{}, "error", delErr
		}
		_ = tx.Commit()
		return FileDownloadReservation{}, "no message", nil
	}

	file, isFile := reader.(*os.File)
	if !isFile {
		_ = reader.Close()
		return FileDownloadReservation{}, "error", errors.New("blob backend open did not return a file handle")
	}

	if views > 1 {
		expiresIn := time.Unix(expiresAt, 0).Sub(time.Now().UTC())
		if expiresIn > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE secrets SET views = views - 1 WHERE id = ? AND kind = ?`, id, secretKindFile); err != nil {
				_ = file.Close()
				_ = tx.Rollback()
				return FileDownloadReservation{}, "error", err
			}
			if err := tx.Commit(); err != nil {
				_ = file.Close()
				return FileDownloadReservation{}, "error", err
			}
			return FileDownloadReservation{
				StoredFile:       current,
				File:             file,
				ViewsLeft:        views - 1,
				ExpiresInSeconds: int(expiresIn / time.Second),
			}, "ok", nil
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM secrets WHERE id = ? AND kind = ?`, id, secretKindFile); err != nil {
		_ = file.Close()
		_ = tx.Rollback()
		return FileDownloadReservation{}, "error", err
	}
	if err := tx.Commit(); err != nil {
		_ = file.Close()
		return FileDownloadReservation{}, "error", err
	}
	return FileDownloadReservation{
		StoredFile:       current,
		File:             file,
		ViewsLeft:        0,
		ExpiresInSeconds: 0,
	}, "ok", nil
}

func (s *SQLiteMetadataStore) SecretsExist(ctx context.Context, ids []string) (map[string]bool, error) {
	result := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	query := "SELECT id FROM secrets WHERE id IN (" + joinPlaceholders(placeholders) + ")"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		result[id] = true
	}
	return result, nil
}

func (s *SQLiteMetadataStore) SaveFileRecord(ctx context.Context, storeKey string, value []byte, ttl time.Duration) (bool, error) {
	var stored StoredFile
	if err := json.Unmarshal(value, &stored); err != nil {
		return false, err
	}
	if stored.Views <= 0 {
		stored.Views = 1
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO secrets (id, kind, encrypted, message, file_uri, hashed_key, version, views, expires_at)
		VALUES (?, ?, 1, NULL, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING
	`, storeKey, secretKindFile, stored.FileUri, stored.HashedKey, stored.Version, stored.Views, time.Now().Add(ttl).Unix())
	if err != nil {
		return false, err
	}
	affected, raErr := result.RowsAffected()
	if raErr != nil {
		return false, raErr
	}
	return affected == 1, nil
}

func (s *SQLiteMetadataStore) LoadFileUpload(ctx context.Context, uploadID string) (FileUploadRecord, bool, error) {
	var (
		storeKey   string
		chunks     int
		hashedKey  string
		version    int
		duration   int
		views      int
		published  int
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT store_key, chunks, hashed_key, version, duration, views, published
		FROM file_uploads WHERE upload_id = ?
	`, uploadID).Scan(&storeKey, &chunks, &hashedKey, &version, &duration, &views, &published)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return FileUploadRecord{}, false, nil
		}
		return FileUploadRecord{}, false, err
	}
	return FileUploadRecord{
		FileUpload: FileUpload{
			StoreKey:  storeKey,
			Chunks:    chunks,
			HashedKey: hashedKey,
			Version:   version,
			Duration:  duration,
			Views:     views,
		},
		Published: published == 1,
	}, true, nil
}

func (s *SQLiteMetadataStore) StartFileUpload(ctx context.Context, uploadID string, candidate FileUpload) (FileUploadRecord, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO file_uploads (upload_id, store_key, chunks, hashed_key, version, duration, views, published)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0)
		ON CONFLICT (upload_id) DO NOTHING
	`, uploadID, candidate.StoreKey, candidate.Chunks, candidate.HashedKey, candidate.Version, candidate.Duration, candidate.Views)
	if err != nil {
		return FileUploadRecord{}, err
	}
	affected, raErr := result.RowsAffected()
	if raErr != nil {
		return FileUploadRecord{}, raErr
	}
	if affected == 0 {
		upload, found, err := s.LoadFileUpload(ctx, uploadID)
		if err != nil || !found {
			return FileUploadRecord{}, fmt.Errorf("upload %s vanished while being claimed", uploadID)
		}
		return upload, nil
	}
	return FileUploadRecord{FileUpload: candidate, Published: false}, nil
}

func (s *SQLiteMetadataStore) ClaimFileUploadChunk(ctx context.Context, uploadID string, index int, sum string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO file_upload_hashes (upload_id, chunk_index, sum) VALUES (?, ?, ?)
		ON CONFLICT (upload_id, chunk_index) DO NOTHING
	`, uploadID, index, sum)
	if err != nil {
		return false, err
	}
	affected, raErr := result.RowsAffected()
	if raErr != nil {
		return false, raErr
	}
	if affected == 1 {
		return true, nil
	}
	var stored string
	if err := s.db.QueryRowContext(ctx, `SELECT sum FROM file_upload_hashes WHERE upload_id = ? AND chunk_index = ?`, uploadID, index).Scan(&stored); err != nil {
		return false, err
	}
	return stored == sum, nil
}

func (s *SQLiteMetadataStore) RecordFileUploadChunk(ctx context.Context, uploadID string, storeKey string, index int) (int64, error) {
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO file_upload_chunks (upload_id, chunk_index) VALUES (?, ?) ON CONFLICT (upload_id, chunk_index) DO NOTHING
	`, uploadID, index); err != nil {
		return 0, err
	}
	var count int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM file_upload_chunks WHERE upload_id = ?`, uploadID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *SQLiteMetadataStore) LoadFileUploadHashes(ctx context.Context, uploadID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT chunk_index, sum FROM file_upload_hashes WHERE upload_id = ?`, uploadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hashes := map[string]string{}
	for rows.Next() {
		var index int
		var sum string
		if err := rows.Scan(&index, &sum); err != nil {
			return nil, err
		}
		hashes[strconv.Itoa(index)] = sum
	}
	return hashes, nil
}

func (s *SQLiteMetadataStore) PublishFileUpload(ctx context.Context, uploadID string, upload FileUploadRecord, hashes map[string]string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE file_uploads SET published = 1 WHERE upload_id = ?`, uploadID); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM file_upload_hashes WHERE upload_id = ?`, uploadID); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM file_upload_chunks WHERE upload_id = ?`, uploadID); err != nil {
		return err
	}
	return nil
}

func (s *SQLiteMetadataStore) LockFileUploadFinish(ctx context.Context, uploadID string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO file_upload_locks (upload_id, locked_until) VALUES (?, ?) ON CONFLICT (upload_id) DO NOTHING
	`, uploadID, time.Now().Add(fileUploadFinishLockTTL).Unix())
	if err != nil {
		return false, err
	}
	affected, raErr := result.RowsAffected()
	if raErr != nil {
		return false, raErr
	}
	return affected == 1, nil
}

func (s *SQLiteMetadataStore) UnlockFileUploadFinish(ctx context.Context, uploadID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM file_upload_locks WHERE upload_id = ?`, uploadID)
	return err
}

func (s *SQLiteMetadataStore) IncrementStoredSecrets(ctx context.Context, views int, now time.Time) error {
	return s.incrementCounters(ctx, "stats:stored:text:total", "stats:stored:text:day:", views, now)
}

func (s *SQLiteMetadataStore) IncrementStoredFiles(ctx context.Context, views int, now time.Time) error {
	return s.incrementCounters(ctx, "stats:stored:file:total", "stats:stored:file:day:", views, now)
}

func (s *SQLiteMetadataStore) FlushCounters(ctx context.Context, pending pendingCounters, now time.Time) error {
	for key, delta := range pending {
		if delta == 0 {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO counters (key, value, expires_at) VALUES (?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET value = value + excluded.value, expires_at = excluded.expires_at
		`, key.counter.dayKey(now), delta, now.Add(statsHistoryTTL).Format("2006-01-02")); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteMetadataStore) GetOverallStoredCounter(ctx context.Context, kind storedCounterKind) (int64, error) {
	var key string
	switch kind {
	case storedCounterText:
		key = "stats:stored:text:total"
	case storedCounterFile:
		key = "stats:stored:file:total"
	}
	var value int64
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM counters WHERE key = ?`, key).Scan(&value); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return value, nil
}

func (s *SQLiteMetadataStore) incrementCounters(ctx context.Context, storedTotalKey, storedDayKeyPrefix string, views int, now time.Time) error {
	day := getStatsDay(now)
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO counters (key, value) VALUES (?, 1)
		ON CONFLICT (key) DO UPDATE SET value = value + excluded.value
	`, storedTotalKey); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO counters (key, value, expires_at) VALUES (?, 1, ?)
		ON CONFLICT (key) DO UPDATE SET value = value + excluded.value, expires_at = excluded.expires_at
	`, storedDayKeyPrefix+day, now.Add(statsHistoryTTL).Format("2006-01-02")); err != nil {
		return err
	}

	viewsTotalKey := getViewsTotalKey(views)
	viewsDayKey := getViewsDayKey(views, now)
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO counters (key, value) VALUES (?, 1)
		ON CONFLICT (key) DO UPDATE SET value = value + excluded.value
	`, viewsTotalKey); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO counters (key, value, expires_at) VALUES (?, 1, ?)
		ON CONFLICT (key) DO UPDATE SET value = value + excluded.value, expires_at = excluded.expires_at
	`, viewsDayKey, now.Add(statsHistoryTTL).Format("2006-01-02")); err != nil {
		return err
	}
	return nil
}
