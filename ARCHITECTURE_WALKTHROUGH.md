# EventForge — Architecture Walkthrough

A concise tour of every subsystem in the repository and how they fit together.

## 1. Monorepo Process Topology
- **`backend/cmd/api`**: HTTP + SSE gateway (`internal/httpapi`, `internal/events`, `internal/jobs`).
- **`backend/cmd/publisher`**: Transactional Outbox Relay + Durable Retry Scheduler (`internal/worker/publisher.go`).
- **`backend/cmd/worker`**: Priority Queue Consumer + Bounded Worker Pool + Lease Reaper (`internal/worker/worker.go`).
- **`backend/cmd/migrate`**: Embedded Goose SQL migrator (`backend/db/migrations/`).
- **`backend/cmd/bench`**: Controlled benchmark harness (`1/2/4` workers, warm-up, p50/p95/p99).
- **`apps/web`**: React 19 + TypeScript + Vite + Tailwind CSS v4 + TanStack Query + Motion.

## 2. Database Layer (`backend/db/` + `backend/internal/database/`)
- **8 normalized tables**: `artifacts`, `workers`, `batches`, `jobs`, `job_attempts`, `job_events`, `outbox_events`, `dead_letters`.
- **SQL-first**: All queries live in `backend/db/queries/*.sql` and compile to type-safe Go via `sqlc` (`internal/database/sqlcgen/`).
- **Partial Indexes**: `idx_outbox_events_pending`, `idx_jobs_retry_wait_due`, and `idx_jobs_running_lease_expires` keep hot polling queries tiny regardless of historical table size.

## 3. Messaging & Priority Layer (`backend/internal/queue/`)
- Direct exchange `eventforge.exchange` routes to 4 durable priority queues (`critical`, `high`, `normal`, `low`), each wired to `eventforge.exchange.dlx` → `eventforge.jobs.dlq`.
- `RabbitPublisher` enables `mandatory: true` + `NotifyReturn` + `Confirm(false)` so neither unroutable messages nor broker crashes silently drop work.
- `RabbitConsumer` uses channel-level QoS prefetch and a weighted fair schedule (`[crit, crit, high, crit, normal, crit, high, low]`) so high-priority jobs run first without starving low-priority jobs.

## 4. Extensible Workload Registry (`backend/internal/handlers/`)
Six production handlers (`image.resize`, `image.convert`, `image.compress`, `file.checksum`, `csv.analyze`, `archive.zip`) plus a dev-only `debug.chaos` handler (`ENABLE_FAILURE_LAB=true` only). Workers can restrict capabilities via `WORKER_SUPPORTED_TYPES`.
