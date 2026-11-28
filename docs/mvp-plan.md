# MVP Plan — Sifr

**Status:** Draft — implementation in progress
**Goal:** Smallest end-to-end demonstrable Sifr MVP — OIDC (Keycloak) + PostgreSQL + MinIO + app in a kind cluster, e2e green; vanilla mode (`auth.mode: none`) available.

## Scope

- `auth.mode: oidc` deployment path with Keycloak as OIDC provider.
- Storage: PostgreSQL metadata + S3 blob store (MinIO in dev).
- End-to-end: sender creates → recipient retrieves (allow-list) → consume; file upload/download.

## Phases

### M1 — Storage abstraction
- Add narrow `MetadataStore` interface + PostgreSQL implementation; `BlobStore` interface + S3 implementation.
- **Status:** In Progress

### M2 — OIDC integration
- OIDC client (Keycloak-compatible), sessions, `auth.mode: oidc` wiring.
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
