# 07 — Worker Pools, Leases & Abandoned Job Recovery

## The Problem Being Solved
Workers crash, get OOM-killed, lose network connectivity, or receive `SIGTERM` during deployments. Without bounded concurrency and lease ownership, crashed workers leave jobs stuck in `running` forever — or worse, a slow zombie worker wakes up later and overwrites a newer result!

## How EventForge's Worker Runtime Works (`backend/internal/worker/worker.go`)
1. **Registration & Heartbeats**: On boot, `UpsertWorker` records `id`, `hostname`, `concurrency`, and `supported_types`. `heartbeatLoop` updates `last_heartbeat_at` and `current_jobs` every 5 seconds. Workers silent for >30s are marked `offline`.
2. **Bounded Concurrency**: `sem := make(chan struct{}, w.cfg.Concurrency)` caps parallel handler executions to match `WORKER_CONCURRENCY`.
3. **Fenced Lease Ownership**:
   - `ClaimJob` generates a fresh `lease_token` (UUID) and sets `lease_expires_at = NOW() + 60s`.
   - While executing, `renewLeaseLoop` extends `lease_expires_at` every 20 seconds (`LeaseDuration / 3`).
   - If `RenewJobLease` affects `0` rows (meaning the job was cancelled or reclaimed by another worker), the worker immediately cancels the handler's `context.Context`!
   - When finishing, `CompleteJobSuccess` requires `WHERE id = $1 AND status = 'running' AND lease_token = $2`. A stale worker is **fenced out** cleanly.
4. **Abandoned-Lease Reaper**:
   Every 10 seconds, `ReapExpiredLeases` queries `WHERE status = 'running' AND lease_expires_at < NOW() FOR UPDATE SKIP LOCKED`.
   - If `attempt_count < max_attempts`: marks the old `job_attempts` row `abandoned`, transitions the job back to `pending`, and inserts a fresh `outbox_events` row so another worker picks it up!
   - If `attempt_count >= max_attempts`: transitions the job to `failed` with `LEASE_EXPIRED_MAX_ATTEMPTS`.

## Practical Experiment
Check `TestEndToEndLifecycleIdempotencyDuplicatesAndRecovery` in `backend/internal/integration/integration_test.go` (step 8) to see an automated test that simulates a dead worker with an expired lease and proves a healthy worker recovers and completes the job.

## Interview Question
**Q: Why do we need a `lease_token` in addition to `assigned_worker`?**  
**A:** Suppose Worker A claims Job 1, freezes due to a GC pause or network partition, its lease expires, and Worker A itself (or Worker B) reclaims Job 1 on attempt 2. `assigned_worker` alone couldn't distinguish attempt 1 from attempt 2 — a unique `lease_token` per attempt acts as a **fencing token** (Martin Kleppmann's classic distributed locking pattern).

## Exercise
Calculate the worst-case recovery time for a `kill -9`'d worker under default `.env` settings (`WORKER_LEASE_DURATION=60s`, `WORKER_REAPER_INTERVAL=10s`), and explain the trade-off of lowering `WORKER_LEASE_DURATION` to `5s`.
