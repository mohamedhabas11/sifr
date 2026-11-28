# Architecture: 1time with Entra ID and PVC-backed SQLite

**Status:** Proposed architecture  
**Deployment topology:** Single writable application replica

## 1. Context

The upstream 1time project is a Go API, static Astro frontend and CLI. Its documented deployment uses Redis for secret state and filesystem storage for encrypted file blobs. Its client protocol encrypts in the browser using Web Crypto (AES-GCM with HKDF-SHA256); the decryption key is carried in the URL fragment and is not sent in the HTTP request. The server stores ciphertext and a hash/proof used to authorize retrieval.

This proposal removes Redis while adding Entra ID authentication. It deliberately avoids changing the cryptographic protocol unless repository inspection identifies a requirement.

## 2. Proposed component view

```text
                    Microsoft Entra ID
                            |
                         OIDC
                            |
Browser -------------------+-------------------- CLI
   |                                               |
   | HTTPS                                         | HTTPS
   v                                               v
+-------------------------------------------------------+
|                 Ingress / reverse proxy               |
|             TLS, routing, request-size limits         |
+----------------------------+--------------------------+
                             |
                             v
+-------------------------------------------------------+
|                    1time application                   |
|                                                       |
|  +----------------+  +-----------------------------+ |
|  | Authentication |  | Existing HTTP/API handlers  | |
|  | OIDC/session   |  | secret + file endpoints     | |
|  +----------------+  +--------------+--------------+ |
|                                    |                  |
|                         +----------v-----------+      |
|                         | Storage/lifecycle API|      |
|                         +----------+-----------+      |
|                                    |                  |
|                    +---------------+-------------+    |
|                    |                             |    |
|             +------v------+               +------v---+|
|             | SQLite      |               | Filesystem||
|             | metadata,   |               | encrypted ||
|             | hashes, TTL,|               | file blobs||
|             | counters    |               |           ||
|             +------+------+               +------+---+|
+--------------------|-----------------------------|----+
                     |                             |
                     +-------------+---------------+
                                   |
                         PersistentVolumeClaim
```

The proxy is not automatically an authentication authority. If OIDC is implemented in a proxy, the backend must trust identity headers only from that proxy, and the backend must not be directly reachable by untrusted clients.

## 3. Responsibilities

### Ingress / reverse proxy

- Terminate TLS or forward to a trusted TLS terminator.
- Apply request and upload size limits.
- Route frontend and API traffic.
- If selected, enforce the authentication-proxy boundary.
- Prevent direct untrusted access to the backend when identity headers are used.

### Authentication

Two valid patterns are under consideration:

**A. Application-native OIDC**
- Go application owns OIDC callback, state/nonce validation, session creation and authorization.
- Fewer network components and clear API-level identity context.
- Requires implementing and maintaining secure session and CSRF handling.

**B. OIDC authentication proxy**
- Proxy handles browser OIDC login and forwards authenticated identity.
- Backend trusts only explicitly configured proxy headers and a private network boundary.
- Must define CLI authentication separately; proxy browser sessions do not automatically solve CLI auth.
- Misconfiguration or direct backend exposure can permit header spoofing.

Do not implement both patterns simultaneously without a concrete requirement.

### Go application

- Retain existing handlers and protocol behavior where possible.
- Enforce authorization before protected operations.
- Use a storage interface at the application boundary.
- Keep cryptographic operations client-side.
- Avoid logging secret data, bearer tokens, cookies, read tokens or full URLs.

### SQLite

- Stores metadata and lifecycle state.
- Provides transactions for atomic view/download accounting and consumption.
- Is embedded in the application process.
- Database file resides on the PVC.
- Use a single writer process and one application replica.
- Select driver, journal mode, synchronous setting and busy timeout based on tested filesystem behavior.

### Filesystem

- Stores encrypted file blobs.
- Uses server-generated storage names; never derive filesystem paths directly from untrusted user input.
- Shares the same PVC/data lifecycle as the SQLite database.
- Uses atomic temporary-file-to-final-file publication where appropriate.
- Has reconciliation for orphaned files, incomplete uploads and metadata pointing to missing files.

## 4. Persistence and transaction model

### Text secret

A text secret can be stored as a ciphertext BLOB in SQLite, or as a file if size/implementation considerations favor it. Prefer the simplest option consistent with upstream payload limits.

Creation:
1. Client encrypts plaintext.
2. Client sends ciphertext and the existing read-token proof/hash.
3. Application validates limits and request.
4. SQLite transaction inserts metadata and ciphertext.
5. Application returns the existing link/protocol response.

Consumption:
1. Begin a write transaction.
2. Load active record and validate expiry and read-token proof.
3. Atomically reserve/decrement the remaining view count.
4. If the final view is consumed, mark/delete the record in the same transaction.
5. Commit.
6. Return ciphertext.

The actual ordering must preserve the upstream protocol's intended response semantics. Recommended policy is at-most-once: consumption is committed before response delivery. A client disconnect after commit can therefore lose the secret. Exactly-once delivery over HTTP cannot be guaranteed.

### Encrypted file

Keep large encrypted blobs on the filesystem initially. SQLite records metadata and lifecycle state.

Upload:
1. Create or register an upload in a receiving state.
2. Write chunks to a controlled temporary location.
3. Validate expected size/completion.
4. Publish the completed file atomically.
5. Mark upload complete in SQLite.

Download:
1. Validate record, expiry, token and remaining-download count in a transaction.
2. Reserve/consume a download according to the selected at-most-once policy.
3. Stream the encrypted blob.
4. Reconcile missing file or interrupted transfer according to documented semantics.

Database transactions cannot atomically commit a filesystem operation. Design explicit intermediate states and a reconciliation process; do not claim cross-resource atomicity.

## 5. SQLite and PVC constraints

- One application replica is the supported topology.
- Do not mount one SQLite database read-write from multiple replicas.
- `ReadWriteOnce` is a volume attachment/access constraint, not a database HA mechanism.
- SQLite WAL mode relies on filesystem locking/shared-memory behavior. Validate it on the actual storage class and mount configuration.
- A local filesystem-backed block volume is preferable to an unverified network filesystem for SQLite.
- Use a graceful shutdown and allow SQLite to checkpoint/close cleanly.
- Disk-full and I/O errors must fail closed.
- PVC snapshots and backups can retain deleted ciphertext and can restore old active records. Backup policy is part of the security model.
- A volume-level encryption feature protects data at rest against some storage-layer threats; it does not replace client-side encryption.

## 6. Security boundaries

### Confidentiality

- Client-side encryption protects payload confidentiality from the application operator, assuming frontend integrity and endpoint security.
- The server still sees metadata such as timing, size, expiry, request IP and access patterns.
- The server stores a read-token hash/proof. Validate the exact upstream protocol behavior before changing it.
- Entra authentication does not itself encrypt the secret payload.

### Authorization

- Entra controls who may use protected application functions.
- The one-time link is a separate bearer capability.
- The selected policy must state whether possession of the link is sufficient for retrieval or Entra identity is additionally required.
- If group claims are used, handle overage correctly; prefer app roles for a small, stable application authorization model.

### Browser/session security

- Validate OIDC issuer, audience, signature, expiry, state and nonce.
- Use PKCE for browser Authorization Code flow.
- Use secure, HttpOnly and appropriately SameSite cookies.
- Protect cookie-authenticated state-changing requests against CSRF.
- Prevent secret-link fragments and tokens from entering logs, analytics, referrers or error reporting.
- Consider the frontend supply-chain boundary: a compromised frontend can exfiltrate plaintext before encryption or the decryption key.

## 7. Operations

- One Deployment replica.
- One PVC mounted at a fixed data directory.
- Non-root container and restrictive file permissions.
- Resource requests/limits and explicit upload/body limits.
- Readiness checks verify that the application can access its storage safely.
- Liveness checks do not depend on Entra availability.
- Metrics avoid secret identifiers and token values.
- Backups, if enabled, are encrypted, access-controlled, time-limited and tested.
- Restore procedure explicitly warns that old snapshots can resurrect consumed/expired secrets.

## 8. Alternatives considered

| Option | Benefits | Costs / risks | Position |
|---|---|---|---|
| In-memory map | Minimal implementation; no DB | Loses all secrets on restart; custom concurrency/cleanup | Not selected |
| Filesystem-only metadata | No DB dependency | Must implement atomic state transitions, locking, indexing and crash recovery | Possible, but unnecessary complexity |
| SQLite + filesystem blobs | Embedded, transactional, persistent, no service | Single writer; PVC/filesystem constraints; DB/file coordination | Preferred |
| Redis | Existing upstream implementation; atomic primitives | Separate service to operate | Explicitly excluded |
| PostgreSQL | Mature transactions and concurrency | External database dependency and operational overhead | Out of scope |
| Distributed database/object store | Scale/HA potential | More components and complexity | Not justified initially |

## 9. Deployment topology

```text
Namespace
  |
  +-- Deployment: 1time (replicas: 1)
  |      |
  |      +-- /data/1time.db
  |      +-- /data/files/
  |      |
  |      +-- PVC: 1time-data
  |
  +-- Service: 1time
  |
  +-- Ingress: HTTPS
         |
         +-- Entra OIDC path (native app or auth proxy)
```

No Redis StatefulSet, Redis PVC, PostgreSQL cluster or object-storage service is required.

## 10. Questions requiring validation against source

- Which Redis commands, keys and TTLs are used by each text/file API path?
- Are view counts implemented atomically today, and how?
- What are the exact file chunk state transitions and cleanup rules?
- Does the CLI call endpoints that must remain anonymous?
- Which endpoints expose status or metadata and what information do they reveal?
- What are the current maximum sizes, expiry values and view/download limits?
- Does the current API consume a secret before or after response construction?
- What filesystem operations and atomic rename assumptions does the existing file store make?
