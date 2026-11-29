# Security & reverse proxy recommendations

Sifr is designed to run as a single Go binary with the frontend embedded. It works standalone, but **a production deployment should put a reverse proxy in front of it** (nginx, Caddy, Apache, Traefik, Envoy/Istio, or any other sysadmin choice).

This page separates what Sifr enforces itself from what should be enforced at the edge.

## What Sifr enforces by itself

These are safe defaults built into the application so a bare deployment is not insecure out of the box:

- **No plaintext or decryption keys on the server.** Encryption/decryption happens in the browser. The URL fragment (`#...`) carrying the decryption key is never sent in HTTP requests.
- **Security headers** on frontend responses:
  - `X-Frame-Options: DENY`
  - `X-Content-Type-Options: nosniff`
  - `Referrer-Policy: strict-origin-when-cross-origin` (default)
  - `Referrer-Policy: no-referrer` on `/v/` and `/f/` (secret/file view pages carry the key in the fragment)
  - `Permissions-Policy` disabling camera/mic/geolocation/payment/usb etc.
  - `Content-Security-Policy` restricting sources to `'self'` (with `style-src 'unsafe-inline'` as required by the current frontend build)
- **Cache headers.** Hashed `/_astro/*` assets are served as immutable; HTML is `no-cache`.
- **Request body limits** on JSON and upload endpoints (enforced in Go handlers).
- **Single-use / limited-view consumption** semantics for secrets and file downloads.
- **Read-token verification** using constant-time comparison and v3 hashed-token storage.

## What the reverse proxy should enforce

When Sifr runs behind a reverse proxy, the proxy is the right place for deployment hardening:

| Concern | Recommendation |
|---|---|
| **TLS** | Terminate HTTPS at the proxy. Redirect HTTP to HTTPS. Add HSTS only at the TLS edge. |
| **Rate limiting** | Apply per-IP limits, especially on write/read/upload endpoints. Sifr does not currently enforce in-app rate limits. |
| **Trusted proxies / real client IP** | Configure the proxy to set `X-Forwarded-For`/`X-Forwarded-Proto` correctly, and only trust proxy hops you control. Without this, logs and any IP-based controls see the proxy IP. |
| **Request/body size at edge** | Enforce a max body size consistent with Sifr limits. Single-request file uploads are capped at 100 MiB; chunked uploads send 4 MiB slices. Text saves are much smaller (25 MiB body cap). |
| **Timeouts** | Allow long enough timeouts for large file uploads/downloads (the reference config uses 10 minutes on file routes). |
| **Access logs / WAF / DDoS** | Use your standard edge controls. Do not log URL fragments; browsers do not send them, but avoid custom tooling that captures full client-side URLs. |
| **Health checks** | Use `GET /healthz` (returns `200 ok <version>`). |

## Reference limits (current defaults)

These are the values used by the reference nginx config in this repo; adjust to your environment.

| Route | Limit | Notes |
|---|---:|---|
| `POST /api/saveSecret` | 45 req/min, burst 10 | Text secret creation |
| `POST /api/saveFile` | 120 req/min, burst 63 | Chunked upload: 250 MB file = 63 chunks |
| `POST /api/get`, `POST /api/getFile` | 60 req/min, burst 15 | Reads/downloads |
| `POST /api/secretStatus`, `POST /api/stat` | 240 req/min, burst 30 | Status/stats polling |
| Edge body size | 100 MiB | Must be >= Sifr single-request upload cap |
| File upload/download timeout | 10 minutes | Needed for large files on slow links |

## Minimal nginx example

```nginx
limit_req_zone $binary_remote_addr zone=sifr_write:10m rate=45r/m;
limit_req_zone $binary_remote_addr zone=sifr_upload:10m rate=120r/m;
limit_req_zone $binary_remote_addr zone=sifr_read:10m rate=60r/m;
limit_req_zone $binary_remote_addr zone=sifr_stats:10m rate=240r/m;
limit_req_status 429;

server {
    listen 443 ssl http2;
    server_name sifr.example.com;

    # tls config...
    client_max_body_size 100m;

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;

    location = /api/saveSecret {
        limit_req zone=sifr_write burst=10 nodelay;
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location = /api/saveFile {
        limit_req zone=sifr_upload burst=63 nodelay;
        client_body_timeout 10m;
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location = /api/getFile {
        limit_req zone=sifr_read burst=15 nodelay;
        proxy_read_timeout 10m;
        send_timeout 10m;
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location = /api/secretStatus {
        limit_req zone=sifr_stats burst=30 nodelay;
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

## Caddy example

```caddyfile
sifr.example.com {
    encode zstd gzip
    reverse_proxy 127.0.0.1:8080
}
```

Caddy handles TLS automatically. Add rate limiting/body-size/timeouts using your preferred Caddy modules or an edge policy layer as needed.

## Standalone mode

Running Sifr without a reverse proxy is supported for local/dev/simple internal use. In that mode:

- There is **no TLS** unless you add it externally.
- There is **no in-app rate limiting**.
- Client IP seen by the app is the direct peer address.
- You are responsible for network exposure, firewalling, and operational hardening.

For internet-facing production, use a reverse proxy.
