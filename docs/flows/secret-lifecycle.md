# Flows: Secret lifecycle (create → share → retrieve → consume → expire)

**Status:** Draft for review — feeds the AI implementation spec
**Scope:** Text secrets and encrypted files share the lifecycle; files add upload/download states.

## Invariants

- The server never sees plaintext or the decryption key; it stores ciphertext + read-token proof/hash.
- Consumption is at-most-once and atomic (single statement / transaction).
- Expiry is checked before any consumption; expired ⇒ deny, no consumption.
- Retrieval requires an authenticated principal present on the secret's recipient allow-list (in `oidc` mode; in `none` mode the link capability is the credential).

## Flow A — Create secret

1. Sender (in `oidc` mode: OIDC-authenticated) submits:
   `{ ciphertext, readTokenHash, v, duration, recipients: [UPN…], views? }`
2. Server validates: payload size, TTL bounds, recipient list shape/count, rate limits.
3. Server transaction: insert secret row + recipient allow-list rows.
4. Server returns link material (`/v/#<randomKey><id>` or `/f/#…`).

## Flow B — Retrieve secret (text / file)

1. Recipient (in `oidc` mode: OIDC-authenticated via session/device token) opens the link.
2. App resolves principal → allow-list check (`secret_recipients`).
3. Load secret; check expiry; check not-consumed.
4. **Atomic consumption:** single-statement update on recipient slot
   (`UPDATE secret_recipients SET consumed_at = ? WHERE secret_id = ? AND principal = ? AND consumed_at IS NULL AND EXISTS (…expires…)`).
5. If row affected ⇒ return ciphertext; else deny (already consumed / expired / unknown).
6. Client decrypts locally.

## Flow C — Expiry

- Retrieval re-checks `expires_at` inside the same transaction; expired ⇒ deny, no consumption.
- Background janitor deletes expired records + blobs (best effort; retrieval denies regardless).

## Flow D — File upload / download

- Upload: chunked slices via `/api/saveFile?u=&i=&n=`; BlobStore (local or S3) holds encrypted blob; metadata in MetadataStore.
- Download: reserve recipient slot (or view) atomically; stream blob; final consumption deletes metadata + blob.

## Error semantics

- Malformed id/key shapes → same responses storage would give (`no message` / `wrong key`) — no new shapes.
- Retryable read conflict → `503 {"status":"retry"}` (only proof a read was rejected pre-consume).
