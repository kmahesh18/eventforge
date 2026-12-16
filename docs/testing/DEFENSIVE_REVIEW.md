# EventForge — Defensive Security & Configuration Review (Phase 6D)

## Review Scope
Internal defensive review of EventForge's source code, SQL migrations, HTTP middleware, outbound webhook client, Docker Compose, Helm chart, OpenTofu configs, and `.gitignore`.

| Control Area | Verification Evidence | Status |
| :--- | :--- | :---: |
| **Password Hashing** | `backend/internal/auth/password.go` uses Argon2id + `subtle.ConstantTimeCompare`. | **PASS** |
| **Session & CSRF** | `ef_session` is `HttpOnly`, `SameSite=Lax`; CSRF rejected with HTTP `403` in `phase4_integration_test.go`. | **PASS** |
| **Multi-Tenant Isolation** | Two-organization integration test verifies cross-tenant job/artifact access returns HTTP `403`. | **PASS** |
| **Scoped API Keys** | SHA-256 digest stored; full secret returned once; read-only key blocked from `POST /jobs`. | **PASS** |
| **SQL Injection** | Parameterized `pgx` / `sqlc` queries throughout; zero string-interpolated user input in SQL. | **PASS** |
| **Webhook SSRF** | `webhooks/service.go` blocks loopback, RFC1918, `169.254.169.254`, and redirects (`TestValidateTargetURLBlocksSSRF`). | **PASS** |
| **XSS / Markdown Rendering** | Learning Centre `SafeMarkdown` renders pure React elements with zero `dangerouslySetInnerHTML`. | **PASS** |
| **Localhost Exposure** | `compose.yaml` binds every published port to `127.0.0.1`. | **PASS** |
| **Secret & State Hygiene** | `.gitignore` excludes `.env`, `.data/`, `*.tfstate*`, `.terraform/`, `infra/k8s/.kubeconfig`, `node_modules/`, `workers/rust/target/`. | **PASS** |
| **Failure Lab Isolation** | `debug.chaos` handler disabled by default (`ENABLE_FAILURE_LAB=false`). | **PASS** |

## Known Limitations & Production Hardening Checklist
See `docs/operations/KNOWN_LIMITATIONS.md` for honest local-vs-production boundaries (TLS/HTTPS cookies, KMS/external secrets, DNS rebinding custom `net.Dialer.Control`, multi-AZ HA).
