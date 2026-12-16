# ADR-003: Polyglot Rust Worker Runtime & Capability-Aware Routing

- **Status**: Accepted (Implemented in Phase 3)
- **Date**: 2026-12-14
- **Author**: EventForge Engineering

## Context
Phase 1 and Phase 2 established EventForge as a reliable Go + PostgreSQL + RabbitMQ background job platform with transactional outbox delivery, fenced leases, exponential backoff retries, priority queues, dead-lettering, and batch execution.

In Phase 3, we want to:
1. Introduce a first-class **Rust worker runtime** alongside existing Go workers to accelerate CPU-intensive workloads (image resampling, compression, cryptographic hashing, dataset inspection) with predictable tail latency and lower memory footprint.
2. Keep the control plane (Chi REST API, SSE streaming, transactional outbox publisher, retry scheduler) in Go while making job execution **language-neutral**.
3. Prevent RabbitMQ requeue loops when a job can only run on one runtime (e.g., `dataset.inspect` on Rust, `csv.analyze` on Go).

## Architectural Decisions

### 1. Shared PostgreSQL State Machine (Single Authoritative Ledger)
Both Go and Rust workers execute the exact same atomic PostgreSQL state transitions:
- `ClaimJob`: `UPDATE jobs SET status='running', lease_token=$3, executed_runtime=$runtime ... WHERE id=$1 AND status IN ('pending','queued') AND attempt_generation=$expected`
- `RenewLease`: `UPDATE jobs SET lease_expires_at=$3 WHERE id=$1 AND status='running' AND lease_token=$2`
- `CompleteJobSuccess` / `ScheduleJobRetry` / `DeadLetterJob`: all fenced on `status='running' AND lease_token=$2`.

**Why not an internal HTTP/gRPC execution API between workers and Go API?**
Direct SQLx queries against PostgreSQL avoid an extra network hop, eliminate single-point-of-failure coupling to the API process during restarts, and let Rust workers participate in `FOR UPDATE SKIP LOCKED` lease reaping identically to Go workers. Trade-off: SQL schema migrations must be kept strictly backward-compatible across both runtimes, enforced by shared contract fixtures in `contracts/`.

### 2. 12-Queue Direct-Exchange Runtime-Aware Priority Topology
Instead of a single queue where incompatible workers Nack+Requeue in an infinite loop, `eventforge.exchange` (`direct`) routes to 12 bounded durable queues:
- **Shared Auto Lane** (4 priorities): `eventforge.jobs.{critical,high,normal,low}` ← consumed by **both Go and Rust** workers.
- **Go Dedicated Lane** (4 priorities): `eventforge.jobs.go.{critical,high,normal,low}` ← consumed **only by Go** workers.
- **Rust Dedicated Lane** (4 priorities): `eventforge.jobs.rust.{critical,high,normal,low}` ← consumed **only by Rust** workers.
- **Dead-Letter Queue**: `eventforge.jobs.dlq` via `eventforge.exchange.dlx`.

Routing resolution (`ResolveEffectiveRuntime`):
- Explicit `requested_runtime="go"` or `"rust"` is validated against the operation's `SupportedRuntimes` at API admission (HTTP 422 if unsupported) and routed to that runtime's dedicated lane.
- `requested_runtime="auto"` routes polyglot ops (`image.resize`, `image.convert`, `image.compress`, `file.checksum`) to the shared auto lane, Go-only ops (`csv.analyze`, `archive.zip`, `debug.chaos`) to the Go lane, and Rust-only ops (`image.thumbnail`, `image.transform`, `file.blake3`, `dataset.inspect`) to the Rust lane.

### 3. Tokio + Bounded Rayon Thread Pool Separation
In `workers/rust/src/runtime/mod.rs`, all I/O (Lapin AMQP consumption, SQLx PostgreSQL queries, heartbeats, lease renewal timers) runs on Tokio's async executor, while every CPU-bound job handler is offloaded onto a **bounded `rayon::ThreadPool`** (`RAYON_THREADS`, default `min(CPUs, 4)`) via `tokio::sync::oneshot`.
- **Benefit**: Image decoding/resizing never starves RabbitMQ heartbeats or PostgreSQL lease renewals, and CPU usage stays bounded on a 16 GB laptop.

### 4. Language-Neutral Contracts (`contracts/`)
JSON Schemas and golden fixtures in `contracts/` (`job_message_v2.json`, `execution_result_v1.json`, `failure-classes.json`) are validated in both `go test ./internal/queue` and `cargo test decodes_shared_`.

## Consequences & Trade-Offs
- **Pros**: Zero requeue storms, 2.23× higher `image.resize` throughput and ~3× lower RSS on Rust (`56.6 MB` vs `159.9 MB`), seamless SSE updates (PostgreSQL `job_events` trigger notifies Go API regardless of which runtime wrote the row).
- **Cons**: Slight schema maintenance surface across Go (`sqlc`) and Rust (`sqlx`), plus `lapin` AMQP URI trailing-slash normalization quirk (handled in `workers/rust/src/broker/mod.rs`).
