# Flows: Authentication (Entra ID)

**Status:** Draft for review — feeds the AI implementation spec
**Scope:** Browser (OIDC Authorization Code + PKCE) and CLI (device code)

## Overview

When the `oidc` auth mode is enabled, Sifr requires the configured OIDC provider (Microsoft Entra ID in production, Dex in the e2e stack) for both secret creation and secret retrieval (security policy decision: identity-bound secrets, mandatory recipient allow-list). A bare one-time link alone is never sufficient to burn or reveal anything.

## Flow 0 — Vanilla mode (`auth.mode: none`)

No OIDC. Behaviour reproduces the pre-Authentication self-hosted option:

1. Create endpoints accept unauthenticated senders (link-only sharing).
2. Retrieve endpoints accept the one-time link capability without identity checks.
3. Consumption accounting unchanged (views / recipient slot semantics per mode).
4. All OIDC-specific checks and issuer/audience validations are skipped.

`auth.mode: oidc` enables the OIDC-bound flows above; it is opt-in per deployment.

## Flow 1 — OIDC mode: browser login (Authorization Code + PKCE)

1. Unauthenticated client requests a protected resource (create, retrieve, file ops).
2. App redirects to Entra authorize endpoint:
   - `response_type=code`
   - `client_id=<configured>`
   - `redirect_uri=<configured>`
   - `scope=openid profile email`
   - `state=<random>`
   - PKCE `code_challenge` (S256) + `code_challenge_method=S256`
3. Entra authenticates the user (MFA per tenant policy) and redirects back with `code`.
4. App exchanges the code at the Entra token endpoint using the PKCE verifier.
5. App validates: signature, issuer, audience, expiry, `state`, `nonce`.
6. App creates a session (secure + HttpOnly + SameSite=Lax cookie), stores identity claims.
7. Protected operations proceed with the authenticated principal.

## Flow 2 — Recipient authorization on retrieval

1. Recipient authenticates (Flow 1) and presents the session.
2. App resolves the principal identifier (UPN preferred, oid accepted).
3. App checks `secret_recipients` for the presented secret: `principal` must match.
4. No match → deny. No consumption. No ciphertext.
5. Match → continue to expiry/consumption checks (see [secret lifecycle](secret-lifecycle.md)).

## Flow 3 — CLI device authorization

1. CLI requests a device code (`/api/auth/device`-style endpoint) with scope.
2. App shows user code + verification URL; user completes consent in Entra.
3. CLI polls token endpoint; app validates and issues tokens for the requested scopes.
4. CLI calls create/retrieve APIs with the bearer token.

## Security requirements (non-negotiable)

- PKCE mandatory for browser flow; `state` and `nonce` validated.
- Cookies: Secure, HttpOnly, SameSite=Lax; CSRF protection on state-changing calls.
- Tokens, codes, cookies never logged; metrics never include identity identifiers.
- Disabled users / revoked app-role → deny immediately.
- Entra unavailability → deny protected operations (fail closed).

## Open decisions

- Native OIDC in Go (preferred) vs auth proxy. See ADR-004.
- App role vs group claim. See ADR-008.
