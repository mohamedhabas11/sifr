# sifr CLI

`sifr` is a command-line client for [sifr](https://sifr), an end-to-end encrypted one-time secret sharing service.

Use it to share passwords, API keys, tokens, private notes, and other sensitive text as self-destructing links from your terminal.
It can also share encrypted files with one-time download links.

Prefer the browser? The [sifr Chrome extension](https://chromewebstore.google.com/detail/sifr-%E2%80%94-one-time-secret-l/oclenaeccacnolionlpiefekmmbppgkb) turns any selected text into a one-time link from the right-click menu.

## Why Use sifr CLI

- End-to-end encrypted: the secret is encrypted locally before it is sent to the server.
- One-time links: once the recipient opens the link, the stored payload is deleted.
- Simple terminal workflow: pipe a secret in, get a secure link out.
- Good for developer secrets: API keys, access tokens, SSH snippets, passwords, and incident-response notes.

## Quick Start

Install from npm:

```bash
npm install -g @sifr/cli
```

Create a one-time link from `stdin`:

```bash
printf 'my-api-key' | sifr send
```

Read a one-time link:

```bash
sifr read 'https://sifr/v/#...'
```

Create a one-time file link:

```bash
sifr send-file ./backup-codes.txt
```

Download a one-time file:

```bash
sifr read-file 'https://sifr/f/#...'
```

## How It Works

1. You send a secret from your terminal.
2. The CLI encrypts it locally using the same protocol as the web app.
3. The backend stores only ciphertext plus a SHA-256 hash of the read token — never the token itself, so the stored record cannot read or destroy the secret.
4. The recipient opens the one-time link and decrypts the payload with the key material stored in the URL fragment.

The server does not receive the plaintext secret.

## Install

From npm:

```bash
npm install -g @sifr/cli
```

From this repository:

```bash
cd cli
npm install -g .
```

Requires Node.js `20+`.

## Commands

### `sifr send`

Create an encrypted one-time link.

Input precedence:

1. piped `stdin`
2. `1TIME_SECRET`
3. positional secret argument

Examples:

```bash
printf 'postgres://user:pass@host/db' | sifr send
```

```bash
1TIME_SECRET='sk_live_123' sifr send
```

```bash
sifr send 'temporary-password-123'
```

Use a custom host:

```bash
printf 'hello' | sifr send --host sifr
printf 'hello' | sifr send --host https://sifr
printf 'hello' | sifr send --host http://127.0.0.1:8080
```

Set a custom expiry:

```bash
printf 'hello' | sifr send --expires-in 23h
printf 'hello' | sifr send --expires-in 2d
printf 'hello' | sifr send --expires-in 2d23h
```

Allow more than one view before the link self-destructs:

```bash
printf 'hello' | sifr send --views 3
```

### `sifr read <link>`

Fetch and decrypt a one-time link.

The secret goes to `stdout`. The number of views left on the link is reported on `stderr`, so piping stays clean.

Examples:

```bash
sifr read 'https://sifr/v/#...'
```

```bash
sifr read --host http://127.0.0.1:8080 'http://127.0.0.1:8080/v/#...'
```

### `sifr send-file <path>`

Create an encrypted one-time file link.

Examples:

```bash
sifr send-file ./secret.pdf
```

```bash
1TIME_PASSPHRASE='extra-passphrase' sifr send-file ./backup-codes.txt
```

```bash
sifr send-file --host http://127.0.0.1:8080 --passphrase 'extra-passphrase' ./report.zip
```

```bash
sifr send-file --expires-in 2d23h ./report.zip
```

```bash
sifr send-file --views 3 ./report.zip
```

### `sifr read-file <link>`

Fetch, decrypt, and save a one-time file link.

By default, the file is written to the current directory using the original filename. The number of downloads left on the link is reported on `stderr`.

Examples:

```bash
sifr read-file 'https://sifr/f/#...'
```

```bash
1TIME_PASSPHRASE='extra-passphrase' sifr read-file 'https://sifr/f/#...'
```

```bash
sifr read-file --out ./downloads/secret.pdf 'https://sifr/f/#...'
```

## Command Reference

- `--host <host-or-origin>`
- `--expires-in <duration>` for `send` and `send-file`; supports `h` and `d`, for example `23h`, `2d`, or `2d23h`; default is `1d`; maximum is `30d`
- `--views <N>` for `send` and `send-file`; how many times the link can be opened (downloads for files) before it self-destructs; default is `1`; maximum is `10`
- `--passphrase <passphrase>` for `send-file` and `read-file`
- `--out <path>` for `read-file`
- `-h`, `--help`

## Host Rules

- default host is `sifr`
- bare hosts like `sifr` are normalized to `https://sifr`
- `https://...` is accepted
- `http://...` is rejected except for loopback hosts such as `127.0.0.1`

## Security Notes

- Prefer `stdin` for `send`.
- `sifr send 'secret'` is supported for convenience, but it is insecure because command-line arguments can leak through shell history and process listings.
- `sifr read <link>` also places the full secret link in command history and process listings. In this protocol, the URL fragment contains the decryption material.
- `send-file` and `read-file` support optional passphrases via `--passphrase` or `1TIME_PASSPHRASE`.
- `--expires-in` and `--views` are validated locally before the CLI sends the secret or file.

## Current Limitations

- `read` currently accepts the link as a command argument only

## Local Development

Run directly from the repository root:

```bash
node cli/index.mjs --help
printf 'hello' | node cli/index.mjs send
node cli/index.mjs read 'https://sifr/v/#...'
```

Run tests:

```bash
cd cli
npm test
```

## Release

Publish from `cli/` so npm uses this README for the package page:

```bash
cd cli
npm login
npm pack --dry-run
npm publish --access public
```

The package syncs the shared protocol before `npm test`, `npm pack`, and `npm publish`, so the published CLI includes the current encryption logic.
