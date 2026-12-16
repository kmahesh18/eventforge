# EventForge — System Design & Backend Interview Preparation

Questions organized by seniority level, grounded directly in real EventForge code.

## Beginner Level
1. **Why does `POST /api/v1/jobs` return `202 Accepted` instead of `200 OK`?**  
   Because job execution is asynchronous — `202` tells the client the job is durably persisted and queued, and provides the `id` to track progress via polling or SSE.
2. **Why store uploaded files on disk/S3 instead of inside a PostgreSQL `BYTEA` column?**  
   Large binaries bloat PostgreSQL WAL logs, slow backups, and pressure shared buffers. EventForge uses the Claim-Check pattern (`artifacts` table holds metadata + UUID `storage_key`).
3. **What is the difference between `failed` and `dead_lettered`?**  
   `dead_lettered` records jobs whose retry budget is exhausted or whose failure is permanent/validation, storing an authoritative searchable record in `dead_letters` (plus broker DLQ) for safe manual replay with lineage.

## Intermediate Level
4. **How does the Transactional Outbox prevent dual-write bugs?**  
   `CreateJob` inserts `jobs`, `job_events`, and `outbox_events` in one ACID PostgreSQL transaction (`service.go`). Even if RabbitMQ is down, the outbox relay (`publisher.go`) publishes the message once the broker recovers.
5. **Why use `FOR UPDATE SKIP LOCKED` in the outbox publisher and retry scheduler?**  
   Multiple `cmd/publisher` replicas can run concurrently without blocking each other or locking the same rows.
6. **Why use Full Jitter with Exponential Backoff instead of plain Exponential Backoff?**  
   If 500 jobs fail together during a 10-second storage blip, plain exponential backoff makes all 500 retry at the exact same second (`2s`, `4s`, `8s`), causing repeated thundering herds. Full jitter spreads retries uniformly over `[0, cap]`.
7. **How does EventForge avoid double-counting batch progress under concurrent completions?**  
   Batch progress is never incremented by a mutable counter column — `GetBatchProgress` aggregates authoritative counts directly from `jobs WHERE batch_id = $1`.

## Advanced / Senior Level
8. **Explain the concurrent PostgreSQL `BIGSERIAL` out-of-order commit bug in SSE replay and how EventForge fixes it.**  
   Tx A allocates `seq=10` and holds open; Tx B allocates `seq=11` and commits first. A naive SSE server tracking `ev.Seq <= highestSent` drops `seq=10` when Tx A commits! EventForge tracks an explicit `seen` set on live streams and replays from `max(0, lastSeq - 64)` on reconnect (`server.go`, verified by `TestSSEConcurrentOutOfOrderCommitRegression`).
9. **How do `lease_token` and `attempt_generation` protect against zombie workers and delayed RabbitMQ messages?**  
   `lease_token` fences `CompleteJobSuccess`/`ScheduleJobRetry`/`DeadLetterJob` (`WHERE status='running' AND lease_token=$2`) so a paused worker cannot overwrite a reclaimed or cancelled job. `attempt_generation` increments on every retry/reclaim and is checked in `ClaimJob`, so a delayed broker delivery from attempt 1 cannot accidentally execute attempt 2.
10. **Why did EventForge choose 4 priority queues with weighted fair scheduling over a single classic priority queue?**  
    Strict priority queues can starve `low`-priority work indefinitely during sustained high-priority traffic, and classic `x-max-priority` doesn't align with RabbitMQ 4 quorum queue design. Four queues with weighted fair selection (`8:4:2:1`) give strong preference to `critical`/`high` while guaranteeing `low` makes steady progress.
