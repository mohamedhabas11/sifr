# VM deployment

Sifr's target VM install is simple: **one binary, one config file, one data directory**.

## Quick start (single binary)

1. Build or download the `sifr`/`sifr-api` binary for your platform.
2. Create a config file (see `sifr.yaml`) and a data directory.
3. Run the binary under systemd (or any process supervisor).

```bash
# Example
sudo mkdir -p /etc/sifr /var/lib/sifr/files
sudo cp sifr-api /usr/local/bin/sifr-api
sudo cp sifr.yaml /etc/sifr/sifr.yaml
sudo cp configs/systemd/sifr.service /etc/systemd/system/sifr.service
sudo systemctl daemon-reload
sudo systemctl enable --now sifr
```

The binary serves both the API and the embedded frontend. Put a reverse proxy in front for TLS, rate limiting, trusted-proxy handling and edge hardening — see [Security & Reverse Proxy](security-reverse-proxy.md).

## Configuration

- Config file: `/etc/sifr/sifr.yaml` (or path via `SIFR_CONFIG` / `--config`, as implemented).
- Environment variables override config values for container/k8s deployments.
- Minimal SQLite/local setup needs only a listen address and data paths.

## Reverse proxy

A reverse proxy is optional for local/internal use and recommended for production. Sifr enforces safe in-app defaults (security headers, cache headers, no-referrer on `/v/` and `/f/`), but does **not** enforce in-app rate limiting or TLS. See [Security & Reverse Proxy](security-reverse-proxy.md).

## Health check

```bash
curl -fsS http://127.0.0.1:8080/healthz
# ok <version>
```

## Legacy split deploy

The repo still contains legacy split-deploy artifacts (`scripts/update_vm.sh`, `scripts/sifr-deploy-update`, nginx static+proxy configs, systemd blue/green units). These are from the pre-embed deployment shape and should be treated as transitional until the single-binary release flow replaces them.
