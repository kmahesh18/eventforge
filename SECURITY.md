# Security Policy & Defensive Practices

## Reporting a Vulnerability
Please report suspected security vulnerabilities privately to the maintainer (Mahesh Kumar Kolli / `@kmahesh18`) rather than opening a public issue. Include reproduction steps and affected files.

## Built-In Security Controls
- **Authentication**: Argon2id (`64 MiB` memory, `t=3`, `p=2`, per-user salt, constant-time verify).
- **Browser Sessions**: Opaque 32-byte random tokens stored as SHA-256 hashes in PostgreSQL; delivered exclusively via `HttpOnly`, `SameSite=Lax` cookies (`ef_session`).
- **CSRF Protection**: Random per-session `X-CSRF-Token` kept in React memory only (never `localStorage`) and verified on all mutating cookie-authenticated endpoints.
- **API Keys**: Project-scoped `ef_live_...` keys displayed once at creation, stored only as SHA-256 digests, and hashed before appearing in Valkey rate-limit keys.
- **Multi-Tenant Isolation**: Explicit `project_id` ownership checks (`verifyResourceProject`) across jobs, artifacts, downloads, batches, workflows, schedules, and webhooks; historical `project_id = NULL` rows are isolated from new tenant projects.
- **Webhook SSRF Defense**: Blocks loopback, RFC1918 private networks, `169.254.169.254` metadata endpoints, and HTTP redirects (`WEBHOOK_ALLOW_LOCAL_DEMO_URL` opt-in only for isolated local tests).
- **Safe Media Handling**: Server-generated UUID artifact keys (no path traversal), upload size & image pixel/dimension limits, and zero arbitrary shell execution or `eval()`.
- **Localhost-Only Bindings**: All development ports bind strictly to `127.0.0.1`.

## Honest Disclaimer
This project has undergone an internal defensive code and configuration review (`docs/testing/DEFENSIVE_REVIEW.md`), **not** an independent third-party penetration test or formal security certification. For internet-facing production deployments, terminate TLS with HTTPS, set `Secure` cookies, use managed secrets/KMS, and run behind a reverse proxy/WAF.
