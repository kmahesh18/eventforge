# 21 — Distributed Leases, Fencing Tokens & Attempt Generations

## The Problem Being Solved
In distributed systems, a worker can freeze (GC pause, kernel swap, network partition) without crashing. When the reaper gives the job to Worker B, Worker A might wake up later and try to commit its stale result — or a delayed RabbitMQ packet from attempt 1 might arrive after attempt 2 started!

## EventForge's Two-Layer Fencing (`backend/db/queries/jobs.sql`, `worker.go`)
1. **`lease_token` (Write Fencing)**:
   - Every `ClaimJob` generates a fresh UUID `lease_token` and sets `lease_expires_at = NOW() + 60s`.
   - `renewLeaseLoop` refreshes `lease_expires_at` every 20s; if `0` rows are updated, it immediately calls `cancelExec()`!
   - `CompleteJobSuccess`, `ScheduleJobRetry`, and `DeadLetterJob` all require `WHERE id = $1 AND status = 'running' AND lease_token = $2`. If a stale worker is fenced out, `cleanupStaleArtifact` also immediately deletes any orphaned output file it wrote!
2. **`attempt_generation` (Delivery Fencing)**:
   - Every retry, manual retry, or lease reclaim increments `attempt_generation` in PostgreSQL and stamps that generation into `JobMessage.AttemptGeneration`.
   - `ClaimJob` enforces `($5::int = 0 OR attempt_generation = $5::int)`, so a delayed RabbitMQ message from generation 1 can never execute generation 2.

## Exercise
Trace what happens in `backend/internal/worker/worker.go` when a user clicks **Cancel job** 2 seconds into a 30-second job. How does `CancelJob` (setting `lease_token = NULL`) immediately stop the worker on its next lease renewal AND block `CompleteJobSuccess`?
