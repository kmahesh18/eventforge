# AGENTS.md — EventForge Engineering Guidelines

This file documents repository conventions, architecture invariants, and safe operational rules for AI coding agents and contributors working on EventForge.

## Repository Layout
- `backend/cmd/api` — Chi REST API + SSE server (`127.0.0.1:8080`)
- `backend/cmd/publisher` — Transactional Outbox relay (`FOR UPDATE SKIP LOCKED` -> RabbitMQ)
- `backend/cmd/worker` — Worker pool, heartbeats, lease renewal, abandoned-lease reaper
- `backend/cmd/migrate` — Embedded Goose PostgreSQL migration runner
- `backend/cmd/bench` — Reproducible Phase 1 performance benchmark runner
- `backend/internal/` — Core packages (`config`, `database`, `events`, `handlers`, `httpapi`, `jobs`, `observability`, `queue`, `storage`, `worker`)
- `backend/db/migrations/` — Versioned Goose SQL migrations
- `backend/db/queries/` — `sqlc` query sources (regenerate via `.bin/sqlc generate` in `backend/`)
- `workers/rust/` — Polyglot Rust worker runtime (Tokio + Rayon + Lapin + SQLx; release binary in `workers/rust/target/release/eventforge-rust-worker`)
- `contracts/` — Shared language-neutral JSON Schemas & golden fixtures validated by both Go and Rust tests
- `apps/web/` — React 19 + TypeScript + Vite + Tailwind CSS v4 + Motion + TanStack Query + React Router
- `docs/` — Architecture, ADRs (`ADR_001`–`ADR_003`), OpenAPI spec, benchmarks, and 41-part learning curriculum (`00`–`40`)

## Architectural Invariants (Do Not Break)
1. **PostgreSQL is authoritative**: Never treat RabbitMQ as the source of truth for job state.
2. **Atomic outbox writes**: Every job creation or manual retry MUST insert the job update, `job_events` row, and `outbox_events` row inside one PostgreSQL transaction.
3. **Race-safe transitions**: Never transition a `running` or terminal (`succeeded`, `failed`, `cancelled`, `dead_lettered`) job back to `queued`.
4. **Fenced lease finalization**: Both Go and Rust workers MUST gate `CompleteJobSuccess`, `ScheduleJobRetry`, and `DeadLetterJob` on `status = 'running' AND lease_token = $2`, and delete orphaned disk artifacts if fenced out.
5. **Ack after durable commit**: RabbitMQ deliveries are acknowledged ONLY after PostgreSQL commits the final state (or confirms duplicate/already-claimed).
6. **Localhost-only bindings**: Never expose PostgreSQL, RabbitMQ, or API ports on `0.0.0.0` in host port mappings (`127.0.0.1` only).
7. **No destructive resets by default**: `make down` preserves Docker volumes and `.data/artifacts`.
8. **Release parity for benchmarks**: Never compare Rust debug builds against Go binaries; always benchmark `cargo build --release` vs `go build`.

## Verification Checklist Before Completing Changes
- `cd backend && go vet ./... && go test -race ./...`
- `export PATH="$HOME/.cargo/bin:$PATH" && cd workers/rust && cargo fmt --check && CARGO_BUILD_JOBS=4 cargo clippy --all-targets -- -D warnings && CARGO_BUILD_JOBS=4 cargo test`
- `cd apps/web && pnpm typecheck && pnpm lint && pnpm test && pnpm build`
- `make test-contracts && make test-mixed`
- Visually verify UI changes in a real browser across desktop, tablet, and mobile viewports (light & dark).
