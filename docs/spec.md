# Product and Technical Specification: Entra-authenticated sifr

**Status:** Draft for review  
**System:** Fork/custom deployment of `mohamedhabas11/sifr`

## 1. Purpose

Provide an internally governed, self-hosted service for sharing sensitive text and encrypted files through expiring, limited-use links. Users authenticate with Microsoft Entra ID. The service has no Redis or externally operated database dependency.

The service retains the existing client-side, zero-knowledge encryption model: the backend stores encrypted payloads and must not receive plaintext or the decryption key.

## 2. Actors

- **Sender:** Authenticated employee or approved client creating a secret.
- **Recipient:** Person or client presenting a valid one-time link.
- **Administrator:** Operates the deployment and configures Entra, storage, limits and retention.
- **CLI client:** Uses the service API to create or retrieve secrets.
- **Identity provider:** Microsoft Entra ID.

## 3. Functional requirements

### FR-1 Authentication

- Browser users authenticate through Microsoft Entra ID using OIDC.
- The service validates issuer, audience, signature, expiry, nonce and state.
- The service accepts only configured tenant(s).
- Access is granted only when the configured authorization claim is present.
- The required claim may be an Entra app role or a configured group claim; the implementation must not assume that every user has a `groups` claim.
- Unauthenticated requests to protected operations are rejected.
- Session expiry and logout behavior are defined and enforced.

### FR-2 Authorization policy — decided (see ADR-005 / ADR-009)

The deployment must select one of these policies:

| Policy | Create | Retrieve link | Consequence |
|---|---|---|---|
| A — Sender-only login | Entra required | Link capability only | Supports external recipients; anyone holding the link can retrieve |
| B — Both sides login | Entra required | Entra required | Internal-only; recipient must be in authorized tenant/role |
| C — Per-secret policy | Entra required | Sender chooses link-only or Entra-protected | Flexible; more UI, API and testing complexity |

The selected policy must be consistent across text and file operations. A link's bearer capability must never silently override an Entra-required policy.

### FR-3 Secret creation

- Authorized senders can create encrypted text secrets using the existing client protocol.
- The backend accepts ciphertext and the existing read-token proof/hash, not plaintext or the decryption key.
- The backend enforces configured payload size, TTL and maximum view count.
- The backend stores creation time, expiry, remaining views and required protocol metadata.
- The backend does not store the URL fragment or decryption key.

### FR-4 Secret retrieval

- Retrieval validates the existing read-token proof using the current protocol.
- Expired, missing, exhausted or invalid secrets are not returned.
- Consumption is atomic with view-count enforcement.
- For a one-view secret, at most one concurrent request can successfully consume the final view.
- The API must define whether a view is consumed before response transmission. The recommended default is **at-most-once delivery**: reserve/consume before returning ciphertext, accepting that a network failure after consumption can lose the secret.
- The API never returns plaintext; the client decrypts locally.

### FR-5 File sharing

- Preserve the existing encrypted file protocol and chunked upload behavior unless a compatibility issue requires change.
- File bytes remain encrypted client-side.
- The backend stores encrypted file bytes on the PVC filesystem.
- SQLite stores metadata and lifecycle state, not necessarily the file bytes.
- Upload completion, download limits, expiry and cleanup must be coordinated with the metadata store.
- Incomplete uploads must be identifiable and eventually cleaned.
- Orphaned files and missing payloads must be detected and handled safely.

### FR-6 Persistence

- Secret metadata survives process and pod restarts.
- Encrypted file payloads survive process and pod restarts.
- Expired records are inaccessible even if background cleanup has not run.
- Cleanup is idempotent and safe to run repeatedly.
- A single application instance is the supported initial deployment topology.

### FR-7 Operations

- No Redis, PostgreSQL, or other external database is required.
- Persistent state is stored under one configured data directory mounted from a PVC.
- The application runs as non-root with least-privilege filesystem permissions.
- Configuration is provided through environment variables or mounted configuration, not hard-coded.
- Health endpoints reveal operational state only, not secret existence or contents.
- Metrics cover request counts, errors, storage usage, cleanup and authentication outcomes without exposing secret identifiers or capabilities.

## 4. Non-functional requirements

### Security and privacy

- TLS is required at the ingress/reverse-proxy boundary.
- Browser sessions use secure cookies if sessions are application-managed.
- Cookie-authenticated state-changing endpoints have CSRF protection.
- OIDC tokens, authorization codes, cookies, read tokens, URL fragments and secret contents are never logged.
- Secret identifiers should be unguessable; read-token proof is compared using constant-time comparison where applicable.
- Request size, upload size, TTL, view count, rate and total storage are bounded.
- The service does not claim that client-side encryption protects against a malicious frontend deployment or compromised sender/recipient device.
- The service does not claim that file deletion guarantees physical erasure from SSDs, filesystem snapshots, storage replicas or backups.

### Availability and consistency

- Initial design is single-writer and single-replica.
- SQLite database is not shared read-write between multiple replicas.
- PVC and filesystem must provide the locking and durability semantics required by the selected SQLite journal mode.
- Disk full, I/O errors, database corruption and locked-database conditions fail closed; they must not bypass view limits or authorization.
- No HA or zero-downtime failover guarantee is made.

### Performance

- Set measurable limits for text payload size, file size, concurrent requests and storage capacity before production.
- SQLite transactions should be short; do not hold write transactions while streaming large files.
- Large encrypted file payloads remain filesystem-backed unless measurements justify another design.

## 5. Data model — logical

`secrets` (illustrative; final schema follows repository behavior):

- `id` — opaque secret identifier, primary key
- `read_token_hash` — existing protocol proof/hash
- `payload` — ciphertext for text secrets, if stored inline
- `created_at`
- `expires_at`
- `remaining_views`
- `state` — active / consumed / expired / unavailable
- `protocol_version`
- optional policy metadata, only if per-secret access policy is selected

`files` (illustrative):

- `id`
- `secret_id` or equivalent protocol identifier
- `storage_key` — server-side path/key, never a client-controlled path
- `size_bytes`
- `created_at`
- `expires_at`
- `remaining_downloads`
- `upload_state` — receiving / complete / failed / consumed

`schema_migrations`:

- version and application timestamp.

Do not copy this model blindly. Phase 0 must map the actual Redis structures and current API semantics first.

## 6. API compatibility

- Preserve existing endpoint paths, request/response formats and protocol version wherever feasible.
- Authentication is an additional boundary, not a reason to change cryptographic derivation or link format.
- Browser and CLI behavior must be tested independently.
- If retrieval is Entra-protected, existing CLI and third-party clients need a defined token acquisition mechanism.
- Any breaking API change requires explicit protocol/API versioning and migration notes.

## 7. Failure behavior

| Failure | Required behavior |
|---|---|
| Entra unavailable during new login | Deny new login; do not bypass authentication |
| Existing session expires | Require re-authentication for protected operations |
| SQLite busy | Bounded retry or controlled service error; never skip transaction |
| Disk full | Reject new writes; preserve existing records where possible |
| Missing encrypted file | Return unavailable; do not decrement limits incorrectly |
| Expired secret before cleanup | Reject retrieval immediately |
| Pod restart | Preserve valid records and files |
| PVC unavailable/read-only | Fail closed; do not silently use ephemeral storage |
| Backup restore | Warn that previously consumed/expired secrets may be resurrected |

## 8. Acceptance criteria

- A user without the required Entra authorization cannot create a secret.
- The selected recipient-authentication policy is enforced for every retrieval path.
- The server never receives the decryption key or plaintext through normal application flows.
- A valid secret survives a pod restart before expiry.
- A one-time secret cannot be successfully consumed twice under concurrent requests.
- A secret is rejected after expiry even if cleanup is stopped.
- Encrypted files and metadata remain consistent through restart and cleanup.
- The service starts and operates without Redis or another external database.
- Existing supported frontend and CLI flows pass compatibility tests.
- Logs, metrics and traces contain no secret material or bearer capabilities.

## 9. Explicitly resolved

- Sender-only, both-sides, or per-secret recipient authentication — **decided** via ADR-009 (policy selectable; default `auth.mode: none`, opt-in `auth.mode: oidc`).
- Native OIDC in Go versus an authentication proxy.
- App-role versus group-based Entra authorization.
- CLI login mechanism.
- SQLite driver and journal mode.
- Backup policy and whether backups are permitted at all.
- Required file-size, TTL, view-count and total-storage limits.
