# Architecture Decision Records

**Status:** Decisions for review — implementation in progress (see `docs/mvp-plan.md`)
**Scope:** Zero-knowledge one-time secrets with pluggable auth (`none` | `oidc`) and storage (`sqlite` | `postgres`, `local` | `s3`)

This file records decisions that should be accepted, amended or rejected before implementation. A proposed decision is not an implemented fact.

---

## ADR-001: Replace Redis with embedded SQLite

**Status:** Accepted — decided 2026-11-28 (see ADR-001 decision); feeds Phase 2+ implementation
**Decision owners:** Application owner / platform owner

### Context

The deployment should not require Redis or another separately operated database. Secret metadata must survive pod restarts, and one-time consumption must be safe under concurrent requests.

### Decision

Use SQLite embedded in the Go application for metadata and lifecycle state. Keep encrypted file payloads on the PVC filesystem initially.

### Rationale

- No separate database service.
- Transactional state changes and atomic consumption.
- Persistence across process and pod restarts.
- Small operational footprint.
- Better fit than inventing a custom filesystem metadata database.

### Consequences

- One writable application replica.
- SQLite driver and journal mode must be selected and tested.
- PVC filesystem locking and durability must be validated.
- Database busy, disk-full and corruption behavior must be handled.
- SQLite does not provide distributed HA.

### Alternatives

- In-memory map: loses data on restart.
- Filesystem-only metadata: requires custom locking, atomic updates, indexing and crash recovery.
- Redis: violates the no-Redis requirement.
- PostgreSQL: introduces an external database.

### Revisit when

Multiple concurrent application replicas, high write concurrency, or an explicit HA requirement becomes necessary.

---

## ADR-002: Retain client-side encryption and the existing link protocol

**Status:** Accepted — decided 2026-11-28 (see ADR-002 decision); feeds Phase 2+ implementation

### Context

The upstream protocol encrypts data in the client. The backend stores ciphertext and a read-token proof/hash. The decryption key is carried in the URL fragment and is not sent in the HTTP request.

### Decision

Preserve the existing cryptographic protocol and API/link format. Storage and authentication changes must not require a new encryption scheme unless a security review identifies a concrete defect.

### Rationale

- Avoid unnecessary cryptographic changes.
- Preserve frontend, CLI and third-party client compatibility.
- Keep plaintext and decryption keys outside the backend.
- Make the migration focused and testable.

### Consequences

- Existing protocol tests and test vectors become regression gates.
- Server-side metadata remains visible.
- Client-side encryption does not protect against compromised frontend code or compromised endpoints.
- Validate the exact current source implementation before relying on README-level descriptions.

### Alternatives

- Server-side encryption: changes the trust model and requires server-held keys.
- New link protocol: increases migration and compatibility risk.

### Revisit when

A protocol vulnerability, interoperability requirement or independently reviewed cryptographic improvement justifies a versioned protocol change.

---

## ADR-003: Keep encrypted file payloads on the filesystem

**Status:** Accepted — decided 2026-11-28 (see ADR-003 decision); feeds Phase 2+ implementation

### Context

The project already stores encrypted file blobs on disk. Moving all payloads into SQLite would increase database size and complicate large/chunked file handling.

### Decision

Keep encrypted file bytes in files on the PVC. Store metadata, expiry and download/view state in SQLite.

### Rationale

- Preserves the existing file-storage direction.
- Avoids large BLOB transactions and database growth.
- Keeps large-file streaming filesystem-based.
- Uses one PVC and one application, with no object store.

### Consequences

- SQLite and filesystem updates cannot be committed in one atomic transaction.
- Upload/download state machines must handle crashes between DB and filesystem operations.
- Add idempotent reconciliation for orphaned files, incomplete uploads and missing files.
- Use server-generated storage keys and safe path handling.

### Alternatives

- Store all encrypted blobs in SQLite: simpler consistency boundary for small payloads, but potentially undesirable for large files.
- Object storage: adds another service and is not required initially.

### Revisit when

Measurements show filesystem lifecycle complexity or performance is worse than storing payloads in SQLite, or file sizes/workload change materially.

---

## ADR-004: Choose the OIDC integration boundary

**Status:** Open — choose one before implementation

### Context

The service requires Microsoft Entra ID login. OIDC can be implemented inside the Go application or delegated to an authentication proxy.

### Option A — Native OIDC in the Go application

**Benefits**
- Application has an explicit, typed identity context.
- Authorization can be enforced at API handlers and service boundaries.
- Browser and API policy are visible in one application.
- No extra proxy component.

**Costs**
- Application owns OIDC callback, state/nonce validation, sessions, cookie security and CSRF.
- Requires careful library selection and security tests.

### Option B — OIDC authentication proxy

**Benefits**
- Delegates browser login/session handling to a dedicated component.
- Can centralize authentication for multiple internal web applications.

**Costs**
- Adds another component to operate.
- Backend must trust identity headers only from the proxy.
- Direct backend access or header spoofing becomes a serious risk if the boundary is wrong.
- Browser proxy auth does not automatically solve CLI authentication.

### Proposed direction

Prefer **native OIDC** if this is a standalone application and the project is willing to own secure session handling. Prefer an auth proxy only if it is already a standard, managed platform service and its trust boundary is enforced.

Do not run both as overlapping authentication systems.

### Required validation

- Supported Entra tenant and issuer.
- Client ID and audience.
- Authorization Code + PKCE.
- Required app role or group claim.
- Group overage behavior if groups are selected.
- Session lifetime and logout.
- CSRF protection.
- CLI authentication flow.

---

## ADR-005: Define whether recipients must authenticate

**Status:** Accepted (policy selectable); amended by ADR-009 (OIDC opt-in, vanilla default)

### Context

A one-time link is a bearer capability. Requiring Entra authentication at retrieval changes the usability and trust model.

### Options

**A — Sender-only authentication**
- Sender must log in to create a secret.
- Recipient retrieves using the link and its secret capability.
- Supports external recipients and simple CLI usage.
- Anyone who obtains the link can attempt retrieval.

**B — Entra authentication on both sides**
- Sender and recipient must authenticate.
- Restricts retrieval to authorized employees/tenant users.
- Breaks anonymous/external recipient workflows.
- CLI must obtain and present an identity token.

**C — Per-secret policy**
- Sender chooses link-only or Entra-protected retrieval.
- Most flexible.
- Adds UI, protocol/API metadata, policy enforcement and test complexity.
- Must avoid downgrade or policy-confusion vulnerabilities.

### Proposed direction

Start with **A** unless the explicit requirement is that secrets must never be retrievable by users outside the Entra tenant. If internal-only sharing is mandatory, choose B. Choose C only when there is a real requirement for both workflows.

### Required validation

Create an access matrix for browser and CLI create/retrieve/status/file operations. Decide whether identity is checked at creation only or also at consumption.

---

## ADR-006: Use a single writable application replica

**Status:** Accepted — decided 2026-11-28 (see ADR-006 decision); feeds Phase 2+ implementation

### Context

SQLite is embedded and the application stores file payloads on a PVC. Sharing one SQLite database between multiple application replicas is not the intended initial topology.

### Decision

Deploy one writable application replica. Do not claim HA through a `ReadWriteOnce` PVC.

### Rationale

- Simple operational model.
- Avoids multi-writer database access.
- Keeps storage and application lifecycle aligned.
- Satisfies the initial no-external-database constraint.

### Consequences

- Pod restart/rescheduling may cause temporary unavailability.
- PVC availability is critical.
- Scaling is vertical within defined limits, not horizontal.
- ReadWriteOnce is not a substitute for database clustering.

### Revisit when

Availability objectives or load require multiple replicas. Re-evaluate the storage architecture rather than mounting the same SQLite database read-write into multiple pods.

---

## ADR-007: Treat backups as a security policy, not just an operations feature

**Status:** Open

### Context

A PVC snapshot or database backup can retain ciphertext after application-level deletion. Restoring an old backup may resurrect consumed or expired links. Client-side encryption limits payload confidentiality but does not remove the risk of restoring valid bearer capabilities and metadata.

### Options

- No backup: simplest lifecycle semantics, but PVC loss destroys all outstanding secrets.
- Encrypted, short-retention backups: improves disaster recovery but can resurrect old records.
- Back up metadata and files with a recovery policy that invalidates all pre-restore links: safer against resurrection, but requires a robust generation/epoch or key-rotation mechanism and careful implementation.

### Proposed direction

Do not enable routine backups by default until the recovery semantics are decided. If backups are required, document the resurrection risk and design a restore procedure that invalidates old links where feasible.

### Required validation

- Snapshot retention and access controls.
- Whether backups include SQLite WAL/journal state consistently.
- Restore consistency between database and file blobs.
- How to invalidate previously issued links after restore.
- Secure deletion expectations and limitations of the underlying storage.

---

---

## ADR-009: Make the authentication policy configurable (OIDC opt-in, vanilla default)

**Status:** Accepted — decided 2026-11-28; feeds Phase 2+ implementation
**Context:** The internal deployment wants identity-bound secrets (OIDC via Microsoft Entra ID + recipient allow-list), while the general self-hosted audience expects the pre-Authentication behaviour (vanilla link-only sharing).

**Decision:**

- Deployments default to `auth.mode: none` (vanilla, no OIDC → link-only sharing).
- Deployments may opt in to `auth.mode: oidc` (identity-bound secrets via the configured OIDC provider, recipient allow-list enforced).
- The sys-admin owns the choice through configuration; no code fork required.

**Consequences:**

- One binary serves both modes; behaviour differences are isolated behind the auth policy.
- `none` mode reproduces pre-Authentication semantics (link capability + views consumption).
- `oidc` mode enforces: login required, recipient allow-list, MFA via the IdP policy.
- Tests must cover both modes.

## ADR-010: Use a simple YAML configuration file with env overrides

**Status:** Accepted — decided 2026-11-28; feeds Phase 2+ implementation
**Decision:**

- Canonical config: YAML file (default path `/etc/sifr/sifr.yaml`; override via `SIFR_CONFIG`).
- Environment variables override file values (required for Kubernetes ConfigMap/Secret).
- Flat, simple schema; no external config service required for the simple Linux daemon.

**Consequences:** keep schema minimal; document keys.

## ADR-008: Use Entra app roles as the default authorization contract

**Status:** Proposed

### Context

Entra group claims can be omitted or replaced with an overage indication when group membership is large. The application needs a stable, narrow authorization signal.

### Decision

Prefer a dedicated Entra application role assigned to the intended user/group population. Validate the role claim server-side. Use group claims only if there is a concrete requirement and group-overage handling is implemented.

### Consequences

- Entra app registration and assignment become part of deployment documentation.
- Authorization is based on an explicit application permission rather than arbitrary group-name parsing.
- Role removal and session/token lifetime behavior must be understood; a previously issued session may remain valid until expiry unless the application revalidates or revokes it.

### Revisit when

The organization has a standard group-based authorization integration that provides reliable overage handling and revocation semantics.

---

## ADR-011: Ship a single binary with the embedded frontend

**Status:** Accepted — decided 2026-11-29; implementation in progress

### Context

The current deployment shape splits the Go API, a separately built frontend tarball/static directory, and nginx serving static files while proxying `/api/*`. This makes VM upgrades fiddly (frontend sync, `_astro` retention, nginx reload) and requires Node/nginx as deployment dependencies even for simple self-hosting.

Sifr's target audience includes self-hosters who want a simple VM install: drop a binary, write a config, start a service. A reverse proxy is optional and a sysadmin choice.

### Decision

- Build the Astro frontend and embed it into the Go binary (`go:embed`) at build time.
- The Go binary serves both `/api/*` and the frontend (static assets, SPA/folder routing, 404).
- The binary provides safe in-app security defaults (security headers, cache headers, no-referrer on `/v/` and `/f/`).
- Rate limiting, TLS, trusted-proxy/real-IP handling, edge body limits, WAF/DDoS controls, and HSTS remain reverse-proxy responsibilities; document them in `docs/security-reverse-proxy.md`.
- For VM releases, publish platform binaries and checksums plus a sample `sifr.yaml` and systemd unit. For containers, publish a single-process image.

### Rationale

- One artifact for VM installs: binary + config + data dir.
- Boring upgrades: replace binary, restart service. Rollback is the previous binary.
- Nginx becomes optional, not load-bearing for basic operation.
- Single container/process is simpler for compose/k8s.
- `modernc.org/sqlite` keeps `CGO_ENABLED=0` viable.

### Consequences

- `go build` requires frontend assets to be present at embed time (Makefile/Dockerfile handle this; a minimal placeholder keeps plain `go build` working).
- The Go server must maintain parity for security headers and cache behavior that nginx previously provided.
- In-app rate limiting is not implemented; production deployments must use a reverse proxy or edge rate limiting.
- The old split nginx+frontend+backend deploy path should be deprecated once the single-binary path is validated.

### Revisit when

The frontend becomes too large to embed comfortably, or an independent frontend CDN/deploy cadence is needed.
