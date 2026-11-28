# Sifr

**Zero-knowledge, one-time secrets for Microsoft Entra-authenticated teams.**

Sifr is a self-hosted one-time secret sharing tool for text and encrypted files. The
sender encrypts in the browser with AES-256-GCM + HKDF-SHA256; the server only ever holds
ciphertext and a hash of the read token. The decryption key never leaves the sender's
recipient's browser.

Retrieval is bound to a Microsoft Entra ID identity on an explicit recipient allow-list,
so a bare shared link is inert until an authorized identity completes authentication.

## Status

Foundation stage — design and repository bootstrap. Implementation phases are tracked in
the [implementation plan](plan.md).

## Quick links

- [Architecture](arch.md)
- [Blueprint](blueprint.md)
- [Advisories / decisions](adr.md)
- [Specification](spec.md)
- [Operations](vm-deployment.md)
