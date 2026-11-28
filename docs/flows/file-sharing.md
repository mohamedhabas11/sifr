# Flows: File sharing (encrypted upload / download)

**Status:** Draft for review — feeds the AI implementation spec
**Scope:** Chunked encrypted file upload and download under the Sifr storage abstraction.

## Upload flow

1. Sender (in `oidc` mode: Entra-authenticated) initiates/chunks upload via
   `/api/saveFile?u=<uploadId>&i=<index>&n=<count>` (same endpoint as one-shot save).
2. Each request carries one 4 MiB slice of the encrypted blob; stored via `BlobStore`.
3. BlobStore implementations:
   - `local`: filesystem path under `FILE_STORAGE_DIR`.
   - `s3`: S3-compatible blob store; maps the slice protocol onto S3 multipart upload
     (create on first slice → upload parts → complete on final slice → abort on failure/expiry).
4. Only completing all `n` slices returns `newId`.
5. Unfinished uploads expire after 1 h.

## Download flow

1. Authorized client requests `/api/getFile` with secret id + hashed key + identity.
2. Recipient slot / download allowance consumed atomically (same transaction model as text).
3. Stream encrypted blob from BlobStore.
4. Final consumption deletes metadata before streaming and removes blob after stream attempt.

## State

- Upload: `receiving → complete | aborted`.
- Secret: `active → consumed | expired | deleted`.

## Error semantics

- Missing file / failed stream → `unavailable`; do not decrement limits incorrectly.
