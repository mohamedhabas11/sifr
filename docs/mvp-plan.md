# MVP Plan — Sifr

**Status:** Draft — implementation in progress
**Goal:** Smallest end-to-end demonstrable Sifr MVP — OIDC (Keycloak) + PostgreSQL + MinIO + app in a kind cluster, e2e green; vanilla mode (`auth.mode: none`) available.

## Scope

- `auth.mode: oidc` deployment path with Keycloak as OIDC provider.
- Storage: PostgreSQL metadata + S3 blob store (MinIO in dev).
- End-to-end: sender creates → recipient retrieves (allow-list) → consume; file upload/download.
- **Deployment shape (ADR-011):** single Go binary with embedded frontend; reverse proxy optional (recommended for production). See `docs/security-reverse-proxy.md`.

## Phases

### M1 — Storage abstraction
- Add narrow `MetadataStore` interface + PostgreSQL implementation; `BlobStore` interface + S3 implementation.
- **Status:** In Progress — dev subagent attempt failed (provider usage limit); implementation resumed in-session. Local `go build` blocked by toolchain (`go1.15.6` vs module `go 1.25.0`); use `golang:1.25-alpine` (Docker) or newer local toolchain to verify.
- MVP path frozen: SQLite metadata + local filesystem blob store (S3/MinIO deferred).

### M1.5 — Single-binary packaging & security defaults
- Embed frontend build into Go binary; serve API + frontend from one process.
- Add safe in-app security defaults (headers, cache, no-referrer on `/v/`,`/f/`).
- Document reverse-proxy responsibilities (rate limiting, TLS, trusted proxies, edge limits).
- **Status:** Done (initial implementation) — ADR-011, `docs/security-reverse-proxy.md`.

### M2 — OIDC integration
- OIDC client (Dex), sessions, `auth.mode: oidc` wiring.
- **Status:** Pending

### M3 — MVP wiring (handlers, recipient allow-list)
- **Status:** Pending

### M4 — kind dev stack + e2e suite (Keycloak, PostgreSQL, MinIO, app).
- **Status:** Pending

### M5 — MVP checkpoint & release.
- **Status:** Pending

## Exit criteria (MVP)

- kind cluster runs Keycloak + PostgreSQL + MinIO + app.
- E2E green: create → retrieve → consume; upload/download via MinIO.
- Vanilla mode (`auth.mode: none`) still selectable.
- Single-binary VM install path documented (binary + config + data dir; reverse proxy optional).

## Desired TODOs (post-MVP / backlog)

- **Go CLI (`cmd/sifr`)** — ship a single static-binary CLI from this repo (no npm/runtime deps). Reimplement the protocol in Go with interop test vectors, support `send/read/send-file/read-file`, and wire into release builds. Keep npm CLI until parity is confirmed, then deprecate.
