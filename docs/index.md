# Sifr

**Zero-knowledge, one-time secrets — with optional OIDC identity binding.**

Sifr is a self-hosted one-time secret sharing tool for text and encrypted files. The
sender encrypts in the browser with AES-256-GCM + HKDF-SHA256; the server only ever holds
ciphertext and a hash of the read token. The decryption key never leaves the sender's
recipient's browser.

Retrieval is bound to an OIDC identity on an explicit recipient allow-list when the
`auth.mode: oidc` deployment option is enabled; with the default `auth.mode: none`, a bare
one-time link is sufficient (vanilla behaviour).

## Status

Foundation stage — design and repository bootstrap; implementation in progress (M1 started).
Implementation phases are tracked in the [implementation plan](mvp-plan.md).

## Quick links

- [Architecture](arch.md)
- [Blueprint](blueprint.md)
- [Advisories / decisions](adr.md)
- [Specification](spec.md)
- [Operations](vm-deployment.md)
