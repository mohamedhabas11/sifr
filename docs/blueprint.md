# Blueprint — Sifr (working title)

**Status:** Converged draft for review
**Audience:** Small-to-medium self-hosted teams — the core use case
**Related docs:** `adr.md`, `arch.md`, `spec.md`, `plan.md` (historical design iterations)

## 1. Positioning

A self-hosted, zero-knowledge one-time secret sharing tool (text + encrypted files)
for teams, authenticated through Microsoft Entra ID.

- Client-side AES-256-GCM + HKDF-SHA256; server stores ciphertext + token hash only.
- Retrieval is Entra-identity-bound (Policy B, mandatory recipient allow-list) — a bare
  one-time link is no longer sufficient on its own.
- Sender creates a secret for N recipients (typed/pasted UPNs); each recipient consumes
  one slot; sender sees consumption.
- Retention: short TTL; single-use per recipient; file blobs kept encrypted on storage.

## 2. Repository shape

New repository (clean name), monorepo layout — no frontend/backend split:

```text
.
├── backend/       # Go API + static file serving; storage adapters; OIDC/session
├── frontend/      # Astro static site (SELF_HOSTED edition)
├── cli/
├── zap/
├── extension/
├── docker/        # nginx, compose, default configs
├── configs/
├── docs/          # ADRs, architecture, spec, threat model, deployment, plan, gates
├── scripts/
├── .github/
├── Makefile
├── docker-compose.yml
└── root OSS files (README, SECURITY, CONTRIBUTING, LICENSE, …)
```

Principles:

- One writable application replica per deployment topology (ADR-006).
- Go stdlib server; no HTTP framework, no ORM; hand-written SQL via `database/sql` with two
  drivers: `modernc.org/sqlite` (pure Go) and `pgx` (pgx/v5 `database/sql` driver).
- Encryption protocol and API/link format preserved (ADR-002).

## 3. Documentation hosting — GitHub Pages

- Docs source: MkDocs (Material theme) reading from `docs/` in the repo.
- Versioned by release: GitHub Actions workflow triggered on `release: published` ->
  checkout release tag -> `mike deploy <tag> github-pages` -> `mike set-default
  github-pages`.
- Fallback if mike is unwanted: build-on-push-to-main workflow deploying to
  `gh-pages`; releases additionally build from the tag. Keep it to one mechanism.
- Content map: overview, `docs/adr/`, `docs/architecture.md`, `docs/spec.md`,
  `docs/plan.md`, `docs/threat-model.md`, `docs/deployment.md`, `docs/release-gates.md`,
  contributing, security policy, roadmap.

## 4. Storage backend strategy

- Go backend with narrow interfaces, no ORM, no plugin framework, no DI container.
- `MetadataStore` interface (secret records, recipient consumption, counters, TTL,
  atomic consume).
  - Adapters: embedded SQLite (`modernc.org/sqlite`), PostgreSQL (`pgx`).
- `BlobStore` interface (encrypted file blobs).
  - Adapters: local filesystem, S3 (S3-compatible: AWS S3 / MinIO / anything S3-ish).
- Backend matrix (all combos are first-class):

| Metadata | Blobs | Intended use |
|---|---|---|
| SQLite | local FS | Default; small self-hosted teams; single container, single replica |
| PostgreSQL | local FS | Sysadmin already runs Postgres |
| PostgreSQL | S3 | Org-level; shared blob store (MinIO / AWS S3) |

- Deliberately not offering SQLite + S3: SQLite is per-deployment state, so S3 only earns
  its keep when metadata is shared/centralized (Postgres). Keeps the matrix small.

- File sharing: encrypted blob stored via the BlobStore as `<id>.enc`. The S3 adapter
  maps the existing chunk protocol onto S3 multipart upload (create on first slice ->
  upload parts -> complete on final slice -> abort on failure/expiry) so the wire protocol
  and slice semantics stay unchanged (ADR-002/ADR-003).

- "SQLite too heavy for file sharing?" — No: blobs stay out of SQLite; SQLite is
  metadata-only; this is already the direction of ADR-003.

## 5. Deployment ergonomics — no forced tech debt

- `docker-compose.yml` uses profiles so sysadmins only run what they need:
  - default profile: app + nginx (SQLite + local blobs) — zero external deps.
  - `postgres` profile: app + postgres (+ nginx).
  - `s3` profile: app + postgres (+ nginx) + S3/MinIO.
- Selection via env on the app: `STORAGE_BACKEND`, `METADATA_DSN`, `BLOB_BACKEND`,
  S3 vars.
- Sysadmins keep whatever they already run; nobody is pushed to a new dependency.

## 6. Security and ops defaults

- Threat model + incident/disclosure flow; SECURITY.md; security headers (strict CSP
  already landed); cookie flags; PKCE; CSRF; constant-time compares; no tokens/fragments/
  ciphertext in logs or metrics.
- Backup policy (ADR-007): none by default; if enabled, restores must invalidate
  pre-restore links.

## 7. Release gates

Keep the plan.md release-gate list; add storage-backend parity gate (each backend has
create/read/delete/concurrency/expiry tests).

## 8. Configuration

- Canonical: simple YAML file (default `/etc/sifr/sifr.yaml`, override via `SIFR_CONFIG`).
- Env vars override file values (required for Kubernetes ConfigMap/Secret).
- Schema (working draft):

```yaml
auth:
  mode: none           # none | oidc
  # oidc: OIDC via the configured provider (Microsoft Entra ID) — identity-bound secrets.
  #       Entra-only settings used when mode is oidc:
  tenant: ""
  app_id: ""
  issuer: ""
  required_role: ""

secrets:
  default_duration: 86400        # seconds
  max_duration: 2592000          # 30 days
  max_views: 10

storage:
  backend: sqlite                 # sqlite | postgres
  database: /data/sifr.db
  blob_backend: local            # local | s3
  file_storage_dir: /data/files

server:
  listen_addr: 0.0.0.0:8080
  rate_limit: true
  rate_limit_write: 45r/m
  rate_limit_upload: 120r/m
  rate_limit_read: 60r/m
```

- Linux daemon: single binary reads the YAML; env overrides for k8s.
- `auth.mode: none` → vanilla behaviour (current self-hosted option); `auth.mode: oidc` → identity-bound via OIDC.

## 9. Open decisions

- Externals: Entra B2B guests vs passphrase-over-different-channel.
- CLI auth: device code (recommended) vs browser-only v1.
- Docs theme final choice (MkDocs Material recommended).
- OIDC: native in Go (recommended, ADR-004 lean).
