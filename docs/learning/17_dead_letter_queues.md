# 17 — Dead-Letter Queues & Authoritative Failure Ledgers

## The Problem Being Solved
When a job exhausts its retry budget or hits a permanent error, simply logging and forgetting loses customer work, while infinitely requeuing (`Nack(requeue=true)`) creates a CPU-burning poison-message storm.

## Broker DLQ vs. Application Dead-Letter Ledger
EventForge cleanly separates both layers:
1. **Broker-Level DLX (`backend/internal/queue/rabbitmq.go`)**:
   Every priority queue declares `x-dead-letter-exchange: eventforge.exchange.dlx` and `x-dead-letter-routing-key: jobs.dead_letter` routing into `eventforge.jobs.dlq`. Malformed JSON poison messages are immediately nacked with `requeue: false` so RabbitMQ routes them straight to the DLQ without looping.
2. **Authoritative PostgreSQL Ledger (`dead_letters` table, `backend/internal/jobs/batches.go`)**:
   Even if RabbitMQ is purged, PostgreSQL retains every dead-lettered job's `failure_class`, `error_code`, `error_message`, `attempt_count`, `payload`, `input_artifact_id`, and replay lineage (`replayed_job_id`, `replayed_at`).
3. **Safe Replay with Lineage (`ReplayDeadLetter`)**:
   Replaying a dead letter creates a **brand-new job** with `replayed_from_job_id` pointing to the original failed job — preserving full audit history — and first verifies that `input_artifact_id` has not expired (returning `410 Gone` if missing).

## Practical Experiment
Visit `http://127.0.0.1:5173/dead-letters` after running a `permanent_fail` chaos job, filter by `permanent`, and click **Replay as new job**.

## Exercise
Inspect `ReplayDeadLetter` in `backend/internal/jobs/batches.go`. Why does EventForge create a *new* job UUID on DLQ replay rather than mutating the original dead-lettered job row?
