# Development Log — Sifr

**Status:** Active

## 2026-11-28 — Foundation session

- New project bootstrapped as public repo `github.com/mohamedhabas11/sifr` (branch `main`).
- Baseline imported from the 1time.io fork; design docs adopted into `docs/`.
- Fork noise removed (SEO research, setup scripts, analytics/ops scripts, Redis config, dev compose, blog cluster).
- MkDocs docs site + release-versioned GitHub Pages workflow added.
- Docker compose replaced with profiled storage topology (sqlite | postgres | s3; local blobs).
- Architecture flows added (auth, secret lifecycle, file sharing) + AI implementation spec.
- Phase 0 baseline audit added (Redis usage inventory → SQLite mapping).

## 2026-11-29 — Autopilot MVP session

- Design review subagent run; fixes applied (auth.mode vocabulary, statuses, spec/plan/index updates) — commit `8709630`.
- Kind dev stack added (app, dex, postgres, minio, minio) + e2e/kind scripts — commits `5180e40`, `13534fd`, `36e7441`.
- Configurable auth policy finalized: `auth.mode: none` (default, vanilla) | `auth.mode: oidc` (OIDC opt-in) — ADR-009/010; YAML config + env overrides; sample `sifr.yaml`.
- S3/MinIO frozen for later; MVP uses local filesystem blob backend + Postgres metadata.

## 2026-11-29 — Implementation constraints

- Local Go toolchain is `go1.15.6`; module requires `go 1.25.0` → local `go build`/`go test` blocked. Verification must go through the Docker build (`golang:1.25-alpine`) or a newer toolchain.
- Dev subagent (Phase M1) failed on provider usage limit; implementation continued in-session.

## 2026-11-29 — MVP plan status

- M1 — Storage abstraction: in progress.
- M2 — OIDC integration (Dex): pending.
- M3 — MVP wiring (handlers, recipient allow-list): pending.
- M4 — kind dev stack + e2e suite (Dex, Postgres, local FS): pending execution.
- M5 — MVP checkpoint: pending.
