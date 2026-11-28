# AI Implementation Spec — Sifr

**Status:** Draft for review — feeds AI code generation
**Audience:** AI coding agents implementing the Sifr backend/frontend/CLI
**Sources of truth (in order):**
1. `frontend/src/lib/protocol.mjs` — canonical crypto + link format (never fork).
2. Backend handlers + storage layer — current API semantics.
3. `docs/flows/*.md` — required behaviour for new/changed flows.
4. This document — consolidated implementation contract.

## 1. Purpose

This document is the contract an AI agent implements against. It must not invent
behaviour that contradicts the flows docs, the protocol, or the existing tests.

## 2. Scope

- Text secret create/retrieve/consume/expire.
- Encrypted file upload (chunked)/download.
- Entra ID authentication + recipient allow-list.
- Storage abstraction (SQLite | PostgreSQL metadata; local FS | S3 blobs).
- Ops/deployment defaults.

## 3. Non-goals

- HA/multi-replica, server-side encryption, ORM, frontend/backend split.

## 4. Functional contract

See `docs/flows/authentication.md`, `docs/flows/secret-lifecycle.md`,
`docs/flows/file-sharing.md`.

## 5. API contract (baseline + delta)

- Preserve existing paths/status semantics unless the flows require otherwise.
- When `auth.mode: oidc`, authenticated endpoints require a valid OIDC (Entra) session/device token; unauthenticated → deny. When `auth.mode: none`, endpoints follow the vanilla flows (Flow 0).
- Retrieval additionally requires the caller principal to be on the secret's recipient list.

## 6. State machines

- Secret: `active → consumed | expired | deleted`.
- File upload: `receiving → complete | aborted`.

## 7. Invariants

- Client-side encryption only; server stores ciphertext + token hash.
- Atomic consumption; at-most-once semantics.
- Expiry enforced at read time.
- No secrets/tokens/frags in logs/metrics.

## 8. Tests required before release

- Protocol interop vector (`TestInteropVectorFromProtocolMjs`).
- One-time consumption concurrency.
- Expiry.
- Auth negatives (issuer/audience/nonce/state/PKCE).
- Storage backends parity.

## 10. Configuration contract

- `auth.mode`: `none` (default) | `oidc`.
- `auth.*`: OIDC provider settings (Entra tenant/app id/issuer/audience/role) used when `mode: oidc`.
- `storage.*`: metadata backend + blob backend.
- `secrets.*`: duration/view limits.
- `server.*`: listen addr + rate limits.
- Env vars override YAML (k8s ConfigMap/Secret).

## 11. Open items feeding implementation

- Externals policy (B2B guests vs passphrase).
- CLI device flow shape.
- Backup policy.
