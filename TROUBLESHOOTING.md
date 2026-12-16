# EventForge — Troubleshooting Matrix

| Symptom | Root Cause | Verified Fix |
| :--- | :--- | :--- |
| `make dev-mixed` fails with `permission denied` or missing `.env` | Local `.env` not initialized | Run `make setup` first, then `make dev-mixed`. |
| `k8s-create` aborts with disk-space preflight error | Free disk < 15% (kubelet `DiskPressure` protection) | Reclaim safe build cache: `docker builder prune --filter "until=24h"` and `rm -rf workers/rust/target/debug`. See `docs/operations/STORAGE_AND_CLEANUP.md`. |
| Browser POST returns `403 CSRF token mismatch` | Stale cookie or missing `X-CSRF-Token` header | Refresh `/login` or pass `X-CSRF-Token` returned by `/api/v1/auth/me` (never required for `Authorization: Bearer ef_live_...`). |
| `cargo` or `rustc` not found | `~/.cargo/bin` not on shell `$PATH` | Run `export PATH="$HOME/.cargo/bin:$PATH"`. |
| RabbitMQ or Postgres port already in use | Another local container or service bound to 5432/5672 | Override `POSTGRES_PORT` / `RABBITMQ_PORT` in `.env` or run `docker ps`. |
| Optional services show `Disabled` / `Not configured` on `/infrastructure` | Optional Phase 5 profile not started | Expected behavior! Start any profile on demand (`make cache-up`, `make kafka-up`, `make monitoring-up`, `make tracing-up`, `make aws-local-up`). |
| `eventforge` CLI prints `401 Unauthorized` | Expired or revoked API key | Mint a new scoped key on `/developers` and run `./cli/bin/eventforge login` or set `EVENTFORGE_API_KEY`. |
