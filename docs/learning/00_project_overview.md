# 00 — Project Overview: How EventForge Works End-to-End

## The Problem Being Solved
Web APIs are designed for fast request/response cycles (tens of milliseconds). Heavy tasks — resizing a 4K PNG, transcoding media, computing cryptographic digests, generating PDFs — block HTTP handlers, exhaust connection pools, and risk timeouts if the client disconnects.

**EventForge** decouples *accepting* work from *executing* work while preserving durability, observability, and crash recovery.

## The Concept in Simple English
Think of EventForge like a well-run restaurant kitchen:
- The **API (`cmd/api`)** is the front desk: it validates the order, writes a durable ticket into the ledger (**PostgreSQL**), and immediately hands the customer a ticket number (`HTTP 202 Accepted` + job UUID).
- The **Outbox Publisher (`cmd/publisher`)** is the expediter: it reads new tickets from the ledger and places them onto the conveyor belt (**RabbitMQ**).
- **Workers (`cmd/worker`)** are the chefs: they pick tickets off the conveyor belt, mark them as "in progress" in the ledger, cook the dish, store the finished plate (**Local Artifact Storage**), mark the ticket done, and notify the customer via **Server-Sent Events (SSE)**.

## Process Boundaries & Source Map
| Process | Entrypoint | Core Package | Responsibility |
|---|---|---|---|
| API | `backend/cmd/api/main.go` | `backend/internal/httpapi/server.go` | REST endpoints, multipart upload, SSE hub |
| Outbox Publisher | `backend/cmd/publisher/main.go` | `backend/internal/worker/publisher.go` | Relays `outbox_events` -> RabbitMQ |
| Worker | `backend/cmd/worker/main.go` | `backend/internal/worker/worker.go` | Claims leases, executes handlers, reaps expired leases |
| Migrator | `backend/cmd/migrate/main.go` | `backend/internal/database/database.go` | Runs embedded Goose SQL migrations |
| Web UI | `apps/web/src/main.tsx` | `apps/web/src/pages/*` | 7 editorial screens + SSE live updates |

## Node.js / Python Analogy
If you have used **Celery** (Python) or **BullMQ** (Node.js), EventForge plays the same architectural role — except instead of hiding job state inside Redis keys, PostgreSQL is the authoritative relational ledger and RabbitMQ is strictly the delivery transport.

## Common Mistakes
- **Coupling the queue to one workload**: Notice `internal/worker/worker.go` knows nothing about images or SHA-256 — it only calls `handlers.Handler`.
- **Storing 20 MB files as `BYTEA` in PostgreSQL**: Bloats WAL logs and slows backups. EventForge stores metadata in PostgreSQL and streams bytes to `internal/storage/storage.go`.

## Practical Experiment
Run `make demo` and watch all 3 backend processes log their exact stage:
1. `api` logs `POST /api/v1/demo` -> `202`
2. `publisher` relays the outbox row to `eventforge.jobs`
3. `worker` claims, resizes, saves the output PNG, and emits `job.succeeded`

## Interview Question
**Q: Why separate `api`, `publisher`, and `worker` into three binaries instead of one monolith?**  
**A:** Independent scaling and failure isolation. You can run 1 lightweight API process and 8 CPU-heavy worker processes, restart workers without dropping HTTP/SSE connections, or even swap Go workers for Rust workers in Phase 3 without touching the API.

## Exercise
Open `backend/internal/jobs/service.go` and trace `CreateJob` from start to `tx.Commit(ctx)`. List the exact three tables written inside that single transaction.
