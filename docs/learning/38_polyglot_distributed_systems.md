# 38 — Polyglot Distributed Systems & Capability Routing

## Simple Explanation
When multiple worker runtimes (Go, Rust, or future Python/GPU workers) share one broker, the broker must route jobs **only to workers capable of executing them** without requeue loops.

## Why It Exists in EventForge
`dataset.inspect` and `file.blake3` only exist in Rust; `csv.analyze` and `archive.zip` only exist in Go; `image.resize` exists in both. EventForge solves this cleanly with a **12-queue Direct Exchange topology**:
- `jobs.dispatch.<priority>` → shared `auto` queues (both Go and Rust consume)
- `jobs.dispatch.go.<priority>` → Go-only queues
- `jobs.dispatch.rust.<priority>` → Rust-only queues

## Actual EventForge Files
- `contracts/job-message/v2.schema.json` — Language-neutral wire schema.
- `backend/internal/handlers/rust_specs.go` — `ResolveEffectiveRuntime(jobType, requestedRuntime)`.
- `backend/internal/queue/rabbitmq.go` & `workers/rust/src/broker/mod.rs` — Matching 12-queue bindings.

## Common Mistakes & Debugging
- Letting an incompatible worker consume a message and call `Nack(requeue=true)` — creates an infinite CPU-burning requeue storm!
- Silently drifting wire contracts between Go and Rust — prevented by `make test-contracts`.

## Interview Questions
1. **Why cap queue count to `3 runtimes × 4 priorities = 12` instead of 1 queue per job type?** Unbounded queues bloat RabbitMQ memory and management overhead; grouping by runtime capability lane keeps the topology fixed and predictable.

## Independent Exercise
Trace what happens if you submit `csv.analyze` with `requested_runtime: "rust"` via `curl` and verify why API admission rejects it with HTTP 422 before writing to PostgreSQL.
