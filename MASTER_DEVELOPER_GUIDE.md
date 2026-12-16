# EventForge — Master Developer Guide

This is the complete, practical guide to understanding, operating, debugging, and extending **EventForge** (Phases 1–3: Go Control Plane + PostgreSQL + RabbitMQ + Rust Worker Runtime + Editorial React Frontend).

---

## 1. System Architecture at a Glance

```mermaid
flowchart LR
    UI["React 19 + Vite UI<br/>127.0.0.1:5173"] -->|REST + Multipart| API["Go Chi API + SSE<br/>127.0.0.1:8080"]
    API -->|SSE stream.sync + job.*| UI
    API -->|Atomic Tx: jobs + job_events + outbox_events| PG[("PostgreSQL 17<br/>127.0.0.1:5432")]
    PG -->|LISTEN/NOTIFY job_events| API
    PUB["Go Outbox Publisher<br/>+ Retry Scheduler"] -->|FOR UPDATE SKIP LOCKED| PG
    PUB -->|Direct Exchange + Confirms| RMQ[("RabbitMQ 4<br/>127.0.0.1:5672")]
    RMQ -->|auto + go lanes| GW["Go Worker Pool<br/>goroutines"]
    RMQ -->|auto + rust lanes| RW["Rust Worker Pool<br/>Tokio + Rayon"]
    GW -->|Fenced Lease Claim & Commit| PG
    RW -->|Fenced Lease Claim & Commit| PG
    GW <-->|Shared Storage| FS[(".data/artifacts")]
    RW <-->|Shared Storage| FS
    API <-->|Upload / Download| FS
```

### Processes, Ports & Responsibilities
| Component | Language | Where It Runs | Port (Localhost Only) | Responsibility |
|---|---|---|---|---|
| **PostgreSQL 17** | C | Docker (`postgres:17-alpine`) | `127.0.0.1:5432` | Authoritative state for jobs, attempts, events, outbox, batches, dead letters, workers, artifacts, benchmarks. |
| **RabbitMQ 4** | Erlang | Docker (`rabbitmq:4-management-alpine`) | `127.0.0.1:5672` (AMQP), `15672` (UI) | Durable work delivery across 12 runtime/priority queues + DLQ. |
| **Go API (`cmd/api`)** | Go | Local binary / Docker | `127.0.0.1:8080` | REST endpoints, rate limiting, artifact upload/download, SSE event hub, Performance Lab runner. |
| **Outbox Publisher (`cmd/publisher`)** | Go | Local binary / Docker | — | Relays `outbox_events` to RabbitMQ with publisher confirms; promotes due `retry_wait` jobs. |
| **Go Worker (`cmd/worker`)** | Go | Local binary / Docker | — | Consumes `auto` + `go` queues; executes `image.resize/convert/compress`, `file.checksum`, `csv.analyze`, `archive.zip`. |
| **Rust Worker (`workers/rust`)** | Rust | Local release binary / Docker | — | Consumes `auto` + `rust` queues; Tokio async I/O + bounded Rayon CPU pool; executes `file.checksum/blake3`, `image.resize/convert/compress/thumbnail/transform`, `dataset.inspect`. |
| **Web UI (`apps/web`)** | TypeScript / React 19 | Vite (`5173`) / Nginx (`3000`) | `127.0.0.1:5173` / `3000` | Editorial UI: Workspace, Playground, Batches, Datasets, Performance Lab, Jobs, DLQ, Workers, Docs. |

---

## 2. Tracing One Image from Click to Rust Download

Suppose you upload `photo.png` in the Playground, pick **Image Resize (640px)**, select **Runtime: Rust**, and click **Submit Job**:

1. **Browser Upload (`apps/web/src/pages/PlaygroundPage.tsx`)**:
   - `uploadArtifact(file)` sends `POST /api/v1/artifacts` (multipart) to Go API (`backend/internal/httpapi/server.go`).
   - Go streams the file via `storage.LocalStore.Put()` into `.data/artifacts/<shard>/<uuid>.png` using a temp file + atomic rename, computes SHA-256, and inserts a row into `artifacts`.
2. **Atomic Job Creation (`POST /api/v1/jobs`)**:
   - `httpapi.Server.handleCreateJob` validates payload & runtime (`handlers.ResolveEffectiveRuntime("image.resize", "rust") -> "rust"`).
   - `jobs.Service.CreateJob` (`backend/internal/jobs/service.go`) opens **one PostgreSQL transaction** and inserts:
     1. `jobs` (`status='pending'`, `requested_runtime='rust'`, `attempt_generation=1`)
     2. `job_events` (`event_type='job.created'`) — fires PostgreSQL `NOTIFY job_events` trigger!
     3. `outbox_events` (`routing_key='jobs.dispatch.rust.normal'`, JSON `JobMessage` v2)
   - API immediately returns **HTTP 202 Accepted** with the job UUID.
3. **Outbox Relay (`backend/internal/worker/publisher.go`)**:
   - Polls `outbox_events` with `FOR UPDATE SKIP LOCKED`, publishes to `eventforge.exchange` with routing key `jobs.dispatch.rust.normal`, waits for RabbitMQ **publisher confirmation**, marks `outbox_events.published_at = NOW()`, and transitions `pending -> queued`.
4. **Rust Worker Delivery & Claim (`workers/rust/src/broker/mod.rs` + `runtime/mod.rs`)**:
   - `lapin` receives the delivery from `eventforge.jobs.rust.normal` (manual ack, bounded QoS prefetch).
   - `Database::claim_job` (`workers/rust/src/database/mod.rs`) atomically updates `jobs` (`status='running'`, `lease_token=<uuid>`, `executed_runtime='rust'`), creates a `job_attempts` row, and inserts a `job.claimed` event (immediately pushed to browser via SSE!).
5. **Tokio → Rayon Execution (`workers/rust/src/handlers/image_ops.rs`)**:
   - `execute_job_with_timeout` loads the artifact metadata on Tokio, then dispatches `run_resize` onto the **bounded Rayon thread pool** via `tokio::sync::oneshot`.
   - Meanwhile, a background Tokio task renews `lease_expires_at` every `lease_duration / 3`. If the user clicks Cancel, `renew_lease` sees `rows_affected == 0` and flips the `Arc<AtomicBool>` cancellation flag.
   - `run_resize` decodes PNG, resizes with Catmull-Rom, encodes PNG, and writes atomically via `LocalStore::save_bytes`.
6. **Fenced Finalization & Ack (`Database::complete_job_success`)**:
   - Inside one PostgreSQL transaction, Rust inserts the output artifact and runs `UPDATE jobs SET status='succeeded', output_artifact_id=$4 ... WHERE id=$1 AND status='running' AND lease_token=$2`.
   - If `rows_affected == 0` (stale worker fenced out), Rust rolls back and deletes the orphaned output file on disk.
   - Only **after** PostgreSQL commits does Rust call `delivery.ack()`.
7. **Live SSE Update & Download**:
   - PostgreSQL's `NOTIFY` wakes Go API's `events.Hub`, which streams `event: job.succeeded` to `useEventStream.ts`.
   - React invalidates `['job', id]`, renders the before/after preview, and clicking Download fetches `GET /api/v1/artifacts/{output_id}/download`.

---

## 3. Daily Development Commands

```bash
# First-time setup (generates .env credentials, downloads Go/Web deps)
make setup

# Start mixed polyglot stack in tmux (Go API + Publisher + Go Worker + Rust Release Worker + Vite)
make dev-mixed
tmux attach -t eventforge

# Run all verification suites
make lint
make test-contracts
make test-mixed
make test-race
make rust-test

# Run real alternating Go vs Rust release benchmarks
make benchmark-compare

# Full containerized stack (Postgres + RabbitMQ + Go + Rust + Nginx Web)
make up
make down   # Safe: preserves PostgreSQL volumes and artifacts
```

---

## 4. Source Code Map
- `contracts/` — Shared JSON Schemas & golden fixtures tested by both Go and Rust.
- `backend/cmd/{api,publisher,worker,migrate,bench}` — Go executable entrypoints.
- `backend/internal/{httpapi,jobs,queue,worker,handlers,storage,retry,events}` — Go core packages.
- `workers/rust/src/{main.rs,config.rs,error.rs,contracts,broker,database,runtime,handlers,storage}` — Rust worker runtime.
- `apps/web/src/pages/{PerfLabPage,DatasetInspectPage,PlaygroundPage,BatchesPage,WorkersPage,JobsPage,JobDetailPage,DeadLettersPage}.tsx` — React 19 UI.
- `docs/learning/00..40` — Full 41-part distributed systems, Go, and Rust curriculum.

## Phase 4 Platform Capabilities (Auth, Multi-Tenancy, Scheduling, Workflows, CLI, SDKs & Webhooks)

### New Subsystems & Background Loops
- **Authentication & Multi-Tenancy (`backend/internal/auth`)**: Local Argon2id password hashing, PostgreSQL-backed opaque `HttpOnly` `SameSite=Lax` sessions (`ef_session`), memory-only `X-CSRF-Token` validation, Organizations, Projects, 4-role RBAC (`owner`, `admin`, `developer`, `viewer`), project-scoped `ef_live_...` API keys (SHA-256 stored, one-time secret), and append-only `audit_logs`.
- **Durable Scheduler (`backend/internal/scheduler`)**: Cron (`robfig/cron/v3`), interval, and one-time schedules with IANA timezone support (`Asia/Kolkata`), missed-run policies (`skip`, `execute_once`, `catch_up`), overlap policies (`allow`, `skip`), and `UNIQUE (schedule_id, scheduled_for)` multi-instance deduplication.
- **DAG Workflow Engine (`backend/internal/workflows`)**: Versioned DAGs validated with Kahn's topological sort and cycle detection; supports parallel fan-out/fan-in (`control.parallel`, `control.join`), safe constrained `control.condition`, durable `control.delay`, and compiles ready nodes into ordinary Go/Rust EventForge jobs.
- **Signed Webhooks (`backend/internal/webhooks`)**: HMAC-SHA256 (`X-EventForge-Signature: t=...,v1=...`), SSRF egress blocking (loopback, RFC1918, `169.254.169.254`, redirects disabled), secret rotation, exponential retries, and delivery history.
- **Publisher Process (`backend/cmd/publisher`)**: Runs `OutboxPublisher`, `RetryScheduler`, `scheduler.ProcessDueSchedules`, `workflows.TickActiveRuns`, and `webhooks.ProcessDueDeliveries` together so restarts recover cleanly from PostgreSQL.

### Developer Ecosystem
- **Go CLI (`cli/`)**: Build with `make cli-build` -> `cli/bin/eventforge`. Supports `login`, `logout`, `whoami`, `projects`, `jobs`, `workflows`, `schedules`, `artifacts`, and one-shot `eventforge run <job_type> --file <path> --runtime rust --out <path>`.
- **Python SDK (`sdks/python/`)**: Zero-dependency installable package (`pip install -e sdks/python`) with typed exceptions and fluent `job.wait().download(...)`.
- **TypeScript SDK (`sdks/typescript/`)**: Server-side ESM + `.d.ts` package (`cd sdks/typescript && pnpm build && pnpm test`) with native `fetch` and `AbortSignal`.

### Consolidated Frontend Navigation
6 top-level activities in `apps/web/src/components/Layout.tsx` + Project Switcher + `Cmd+K` Command Palette:
- **Workspace** (`/workspace`, `/workers`, `/performance`, `/datasets`)
- **Jobs** (`/jobs`, `/playground`, `/batches`, `/dead-letters`)
- **Workflows** (`/workflows` — React Flow visual DAG builder + 5 templates)
- **Schedules** (`/schedules` — Frequency builder + Cron + Asia/Kolkata timezone)
- **Developers** (`/developers`, `/docs` — API keys, Webhooks, CLI/SDK quickstart)
- **Settings** (`/settings` — Profile, password, active sessions, organizations, projects, audit logs)

## Phase 5 Distributed Infrastructure, Observability, Kubernetes & Local Cloud
- **Optional Profiles**: Run `make cache-up`, `make kafka-up`, `make monitoring-up`, `make tracing-up`, or `make aws-local-up` independently on `127.0.0.1` without bloating laptop RAM (`docs/operations/RESOURCE_USAGE.md`).
- **Live Verification**: `make infra-test` runs `scripts/test-phase5-infra.sh` sequentially across Valkey, Kafka, Prometheus/Grafana/Loki/Tempo/OTEL, and Local AWS + OpenTofu.
- **Kubernetes**: `make k8s-create && make k8s-deploy && make k8s-status` deploys EventForge via `infra/helm/eventforge` into an isolated `k3d` cluster (`infra/k8s/.kubeconfig`).
- **UI**: Inspect live health, active providers (`local|s3`, `rabbitmq|sqs`), cache hit ratios, and Kafka analytics at `http://127.0.0.1:5173/infrastructure`.
- **Guides & Labs**: `INFRASTRUCTURE_GUIDE.md`, `OBSERVABILITY_GUIDE.md`, `CLOUD_ARCHITECTURE.md`, `KUBERNETES_LABS.md`, `AWS_LOCAL_LABS.md`, `PHASE5_HANDS_ON_LABS.md`, and `docs/learning/59`–`82`.
