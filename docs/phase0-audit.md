# Phase 0 — Baseline Audit (Sifr)

**Status:** Complete (as of this writing) — remaining checklist items to be ticked during implementation
**Scope:** Inventory of the upstream 1time.io Redis usage and mapping onto the planned SQLite backend

## 1. Redis usage inventory

### 1.1 Text secret store
- Key shape: `messageKey<id>` (id = base64url(16 random bytes), 22 chars, stored as `StoredMessage` JSON).
- Write: `SET key <json> NX EX <duration>` (`saveToStorage`); generation loop with `maxStorageIDAttempts = 5`.
- Value: `{ hashedKey, version, views, ... }` — `hashedKey` is hex SHA-256 of the read token (v3) or raw token (v2).
- Consumption: `WATCH` + `TxPipeline` (`DEL`, or `SET` with preserved TTL via `PTTL` when `views > 1`).
- Retry: contention → status `"retry"` after bounded backoff (`consumeMessageRetryWindow/BaseDelay/MaxDelay`).

### 1.2 File secret store
- Key shape: `fileKey<id>`, same value semantics (`views` = remaining downloads).
- Existence check: pipelined `EXISTS messageKey<id> fileKey<id>` (read-only, batch, capped at `maxStatusIDs = 128`).

### 1.3 File upload state
- Keys per upload id: upload record (`SETNX`, TTL 1 h), chunk hash map (`HSETNX`, TTL 1 h), chunk hashes (`HSET`/list), finishing lock (`SETNX`, TTL 30 s).
- Chunk claiming: hash-based `HSETNX` on chunk key; TTL refresh on progress.

### 1.4 File download reservation
- `WATCH` + transaction on store key; reservation decrements downloads and preserves TTL; final reservation deletes record before streaming.

### 1.5 Expiry / cleanup
- Secrets: TTL via Redis `SET ... EX`; retrieval checks TTL; janitor deletes `*.enc` files older than 2 h (`fileJanitorInterval`).
- Uploads: TTL 1 h; lock TTL 30 s.

### 1.6 Stats / counters
- Stored: `stats:stored:text:total`, `stats:stored:text:day:<YYYYMMDD>`, `stats:stored:file:total`, `stats:stored:file:day:<YYYYMMDD>`.
- Views: `stats:views:total:<views>`, `stats:views:day:<YYYYMMDD>:<views>`, `stats:views:file:total:<downloads>`, `stats:views:file:day:<YYYYMMDD>:<downloads>`.
- Share: `stats:share:day:<...>` (sender cohort).
- History TTL 60 days; flush interval 10 s; best-effort stats.

## 2. Replacement mapping (Redis → SQLite)

| Concern | Redis today | Planned SQLite replacement |
|---|---|---|
| Secret record | `messageKey<id>` / `fileKey<id>` (JSON + TTL) | `secrets` row (ciphertext/hash, views, expires_at, state) |
| Recipient allow-list | — (new) | `secret_recipients` (secret_id, principal, consumed_at) |
| Atomic consumption | WATCH/TxPipeline | single transaction / statement |
| Existence batch | pipelined EXISTS | `SELECT … WHERE id IN …` |
| Counters/stats | key prefixes above | rows keyed by metric/day |
| File blobs | filesystem (`FILE_STORAGE_DIR/<id>.enc`) | same, via BlobStore (local \| S3) |
| Upload state | keys above | upload state row |

## 3. Phase 0 exit criteria status

- [x] Inventory of Redis keys/values/TTLs/atomic ops/Lua/counters/scans.
- [x] Mapping of each operation to business invariant.
- [ ] Trace text secret create/read/status flows (in progress).
- [ ] Trace file create/upload-slice/read flows (in progress).
- [ ] Record API contracts and test vectors.
- [ ] Establish baseline tests/build.

## 4. Open questions for implementation

- Exact SQLite driver choice (CGO vs pure-Go) and journal mode.
- Migration path from existing Redis data (none required for fresh deployments; legacy export if needed).
