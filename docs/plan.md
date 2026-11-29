# Implementation Plan: Entra ID + Redis-free sifr

**Status:** Proposal for review  
**Target:** A self-hosted deployment of [`mohamedhabas11/sifr`](https://github.com/mohamedhabas11/sifr)  
**Scope:** Add Entra ID authentication and replace Redis with persistent, embedded storage.

## 1. Goals

- Authenticate users through Microsoft Entra ID using OIDC.
- Remove Redis as a runtime dependency.
- Persist secret metadata and lifecycle state on a PVC.
- Preserve the existing browser-side encryption and link protocol unless code inspection proves a change is necessary.
- Preserve encrypted file sharing, CLI compatibility, and the existing frontend wherever practical.
- Keep the deployment small: one application instance and one PVC, with no database service to operate.
- Make secret consumption safe under concurrent requests.

## 2. Non-goals

- High availability across multiple application replicas.
- Distributed storage or multi-writer access to one database.
- Replacing the existing cryptographic protocol.
- Introducing Vault, PostgreSQL, Redis, S3, or a message broker.
- Rewriting the frontend or CLI.
- Building a general-purpose identity/RBAC platform.
- Promising recovery of already-consumed or expired secrets.

## 3. Proposed target

- Go API remains the application backend.
- SQLite stores secret metadata, read-token hashes, expiry, view/download limits, and lifecycle state.
- Existing encrypted file payloads remain files on persistent storage initially; SQLite stores their metadata and references.
- SQLite database and file data live under one configured data directory on a PVC.
- Entra OIDC is integrated either in the application or through a trusted authentication proxy. ADR-004 records the choice to make.
- Run exactly one writable application replica.
- Backups are optional and governed by an explicit policy; restoring old state can resurrect links and therefore has security implications.

## 4. Work phases

### Phase 0 — Baseline and repository audit

- [ ] Pin the exact upstream commit to be used as the fork baseline.
- [ ] Read `AGENTS.md`, `README.md`, `SECURITY.md`, backend package layout, API handlers, Redis access layer, file storage implementation, frontend protocol, CLI protocol, Dockerfiles and Compose files.
- [ ] Inventory every Redis key, value, TTL, atomic operation, Lua script, counter and scan.
- [ ] Map each Redis operation to its business invariant.
- [ ] Trace text secret create/read/status flows.
- [ ] Trace file create/upload-slice/read flows, including cleanup and partial uploads.
- [ ] Record current API contracts and test vectors.
- [ ] Establish baseline tests, build, lint and resource usage.

**Exit criteria:** A checked-in Redis usage inventory exists. No storage operation or lifecycle rule is assumed from README descriptions alone.

### Phase 1 — Define authentication policy

- [x] Decide whether Entra authentication is required only to create secrets, or also to retrieve them. — **Decided** via ADR-009: policy selectable; default `auth.mode: none`, opt-in `auth.mode: oidc`.
- [ ] Decide whether anonymous/public links are permitted.
- [ ] Decide whether CLI clients authenticate using an OAuth device-code flow, browser login, or another supported flow.
- [ ] Define allowed Entra tenant(s), issuer, audience/client ID, required app role or group, and claim mapping.
- [ ] Define behavior for disabled users, revoked app-role assignment, expired sessions and unavailable Entra endpoints.
- [ ] Define whether file and text endpoints have identical access policy.

**Exit criteria:** An explicit access matrix covers browser create, browser retrieve, CLI create, CLI retrieve, status, file upload and file download.

### Phase 2 — Storage abstraction and SQLite implementation

- [ ] Introduce a narrow storage interface around existing application operations, not a generic ORM abstraction.
- [ ] Implement SQLite schema and migrations.
- [ ] Select and document the Go SQLite driver, including CGO/build implications.
- [ ] Implement create, status, atomic consume/reserve, expiry and delete operations.
- [ ] Use transactions for view-count enforcement and one-time consumption.
- [ ] Ensure expired records are inaccessible even before background cleanup runs.
- [ ] Preserve existing API responses and error semantics.
- [ ] Add concurrency, restart and migration tests.
- [ ] Add an explicit database busy timeout and bounded request behavior.
- [ ] Configure and test SQLite journaling/synchronous settings on the intended PVC filesystem.

**Exit criteria:** Backend tests pass without Redis. Concurrent consumption never returns the same final view more than once. Restart preserves unexpired records.

### Phase 3 — File payload lifecycle

- [ ] Keep encrypted file payloads on disk initially; do not move large blobs into SQLite without measured justification.
- [ ] Store file metadata and lifecycle state in SQLite.
- [ ] Make upload completion atomic from the application's perspective.
- [ ] Define handling for incomplete multipart/chunked uploads.
- [ ] Define safe deletion ordering and reconciliation for orphaned files / missing files.
- [ ] Ensure a file cannot be downloaded after its permitted download count is exhausted.
- [ ] Ensure cleanup never deletes a file belonging to an active upload or valid secret.

**Exit criteria:** File upload/download tests pass across restart, expiry, partial upload, concurrent download and cleanup scenarios.

### Phase 4 — Entra OIDC

- [ ] Implement or configure OIDC Authorization Code flow with PKCE for browser sessions.
- [ ] Validate signature, issuer, audience, expiry, nonce and state.
- [ ] Validate tenant and required app role/group on the server.
- [ ] Use secure, HttpOnly, SameSite cookies if the application owns sessions.
- [ ] If using a proxy, accept identity headers only from the trusted proxy and prevent direct access to the backend.
- [ ] Add login, callback, logout and unauthenticated behavior.
- [ ] Add CSRF protection for cookie-authenticated state-changing requests.
- [ ] Define CLI authentication separately; do not assume browser cookies work for CLI.
- [ ] Do not log authorization codes, tokens, cookies or secret-link fragments.

**Exit criteria:** Negative tests prove that invalid issuer/audience/signature, missing role, wrong tenant, expired token and forged proxy headers are rejected.

### Phase 5 — Kubernetes packaging and operations

- [ ] Provide a Deployment with one replica and a PVC mounted at the data directory.
- [ ] Set an appropriate `ReadWriteOnce` access mode; do not imply that this enables multi-replica HA.
- [ ] Add startup/readiness/liveness probes that do not expose secret data.
- [ ] Run as non-root with restrictive filesystem permissions.
- [ ] Set CPU, memory, request-body and upload limits.
- [ ] Document backup, restore, retention and disaster-recovery consequences.
- [ ] Ensure logs and metrics do not contain secrets, tokens, full URLs or plaintext.
- [ ] Add a maintenance/cleanup strategy and observable cleanup metrics.

**Exit criteria:** A clean install, pod restart, node reschedule and PVC remount are tested. The application refuses unsafe multi-replica configuration or clearly documents it as unsupported.

### Phase 6 — Migration and release

- [ ] Decide whether existing Redis data must be migrated.
- [ ] If required, implement a one-time export/import tool with validation and a dry-run mode.
- [ ] Do not run Redis and SQLite as dual writable stores.
- [ ] Test rollback before enabling writes to the new store.
- [ ] Update Compose, Kubernetes manifests, environment examples and documentation.
- [ ] Remove Redis dependencies from production and development workflows after parity is demonstrated.
- [ ] Publish an upgrade and backup/restore procedure.

**Exit criteria:** A reproducible deployment works without Redis; all supported API, frontend, CLI and file workflows pass; rollback limitations are documented.

## 5. Test matrix

| Area | Required test |
|---|---|
| Storage | Create/read/delete; persistence after restart |
| One-time semantics | Many concurrent reads; exactly one successful final consumption |
| Multi-view | Concurrent requests never exceed configured view count |
| Expiry | Expired secret is rejected regardless of cleanup timing |
| File sharing | Chunked upload, interrupted upload, download limit, expiry |
| OIDC | Valid login; wrong tenant; wrong audience; missing role; expired session |
| CSRF/session | Cross-site state-changing request rejected |
| CLI | Supported authentication and existing protocol compatibility |
| PVC | Pod restart and reschedule preserve valid records |
| SQLite | Busy/locked behavior, disk full, read-only mount, corrupt DB handling |
| Recovery | Backup restore behavior and secret resurrection risk |
| Security | No plaintext, tokens or URL fragments in logs |

## 6. Release gates

Do not call the implementation production-ready until:

1. Redis is absent from the runtime dependency graph.
2. All Redis behavior has an identified replacement and regression test.
3. One-time consumption is transactionally enforced.
4. OIDC validation and authorization are tested negatively, not just successful login.
5. Data survives ordinary pod restarts and rescheduling.
6. Backup/restore behavior and its security implications are documented.
7. Single-replica and PVC limitations are explicit.
8. Secret contents and bearer capabilities do not appear in logs, metrics or traces.

## 7. Open decisions

See `adr.md`. The most consequential unresolved decision is whether recipients must authenticate with Entra ID. That is a product/security policy decision, not merely an implementation detail.
