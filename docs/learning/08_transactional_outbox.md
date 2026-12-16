# 08 — The Transactional Outbox Pattern

## The Problem Being Solved: The Dual-Write Problem
Suppose `POST /api/v1/jobs` does two separate network calls:
1. `INSERT INTO jobs ...` (PostgreSQL)
2. `channel.Publish(...)` (RabbitMQ)

What can go wrong?
- **Crash between 1 and 2**: The job is saved in PostgreSQL as `pending`, but RabbitMQ never receives a message. The job sits stuck forever.
- **Publish before DB commit, then DB rollback**: A worker receives the message for a job ID that doesn't exist in PostgreSQL!

Because PostgreSQL and RabbitMQ do not share a single ACID transaction, naive dual-writes are fundamentally unreliable.

## How EventForge Solves It
1. **Atomic Write (`backend/internal/jobs/service.go`)**:
   Inside **one PostgreSQL transaction**, `CreateJob` inserts into:
   - `jobs` (`status = 'pending'`)
   - `job_events` (`job.created`)
   - `outbox_events` (`status = 'pending'`, `payload = JobMessage JSON`)
2. **Relay Process (`backend/internal/worker/publisher.go`)**:
   `OutboxPublisher.ProcessBatch` loops every `150ms`:
   - Locks up to 50 pending rows with `FOR UPDATE SKIP LOCKED`.
   - Publishes each message to RabbitMQ and waits for **publisher confirm**.
   - Marks `outbox_events.status = 'published'`.
   - Runs race-safe `MarkJobQueued` (`UPDATE jobs SET status = 'queued' WHERE id = $1 AND status = 'pending'`).

## Handling the Fast-Worker Race Condition
What if a worker consumes the RabbitMQ message and transitions the job to `running` (or even `succeeded`!) *before* the publisher commits `MarkJobQueued`?
Because `MarkJobQueued` includes `AND status = 'pending'`, it returns `pgx.ErrNoRows` and **never** regresses a `running` or `succeeded` job back to `queued`!

## Alternative Approaches
- **Change Data Capture (Debezium + Kafka)**: Reads PostgreSQL WAL directly instead of polling. Great at 100k+ events/sec, but adds heavy operational complexity (Kafka Connect + Debezium) unjustified for Phase 1.

## Practical Experiment
Stop `cmd/publisher` (or stop RabbitMQ via `docker compose stop rabbitmq`), submit 3 jobs via the Playground, and query `SELECT id, job_id, status FROM outbox_events WHERE status = 'pending';`. Restart RabbitMQ/publisher and watch every single job drain cleanly with zero data loss!

## Interview Question
**Q: Can the Transactional Outbox still produce duplicate messages in RabbitMQ?**  
**A:** Yes! If the publisher receives a RabbitMQ publisher confirm, then crashes *before* committing `UPDATE outbox_events SET status = 'published'`, the next relay will publish the same row again. That is why the Transactional Outbox guarantees **at-least-once** delivery and must be paired with idempotent workers.

## Exercise
Open `backend/internal/worker/publisher.go` and find what happens when `processed >= int(p.batchSize)`. Why does the loop `continue` immediately instead of waiting for the 150ms ticker?
