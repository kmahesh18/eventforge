# 05 — Database Transactions & `FOR UPDATE SKIP LOCKED`

## The Problem Being Solved
When multiple publishers or workers touch the same PostgreSQL tables simultaneously, naive `SELECT` followed by `UPDATE` causes lost updates, double-publishing, and race conditions.

## How EventForge Uses Transactions
1. **Atomic Multi-Table Writes (`backend/internal/jobs/service.go`)**:
   `CreateJob` opens one transaction (`pool.BeginTx`) with `defer tx.Rollback(ctx)`, writes to `jobs`, `job_events`, and `outbox_events`, and commits once. If any insert fails, all three roll back atomically — no orphaned jobs without outbox events.
2. **Row-Level Queue Locking (`FOR UPDATE SKIP LOCKED`)**:
   In `backend/db/queries/outbox.sql`:
   ```sql
   SELECT * FROM outbox_events
   WHERE status = 'pending'
   ORDER BY id ASC
   LIMIT $1
   FOR UPDATE SKIP LOCKED;
   ```
   If you run **two** `cmd/publisher` replicas at the same time:
   - Publisher A locks rows 1–50.
   - Publisher B immediately skips locked rows 1–50 and locks rows 51–100 with zero blocking!
   We use the exact same pattern in `FindExpiredRunningJobs` so multiple workers' lease reapers never fight over the same expired job.
3. **Compare-And-Swap (CAS) State Guards**:
   `ClaimJob` executes `UPDATE jobs SET status = 'running', lease_token = $3 ... WHERE id = $1 AND status IN ('pending', 'queued') RETURNING *`. PostgreSQL acquires a row lock on `id = $1`, so if two workers receive duplicate RabbitMQ deliveries at the exact same microsecond, **exactly one** gets the row back and the other gets `pgx.ErrNoRows`!

## Common Mistakes
- Holding a PostgreSQL transaction open while doing slow work (like resizing a 15 MB image). Notice EventForge commits `claimJob` *before* calling `handler.Execute`, and opens a fresh short transaction in `finalizeJob` *after* the image finishes!

## Practical Experiment
Open two `psql` sessions. In session 1 run `BEGIN; SELECT id FROM jobs LIMIT 1 FOR UPDATE;`. In session 2 run `SELECT id FROM jobs LIMIT 1 FOR UPDATE SKIP LOCKED;` — notice session 2 immediately returns the *second* row without waiting!

## Interview Question
**Q: Why shouldn't a worker keep a PostgreSQL transaction open for the entire duration of a background job?**  
**A:** Long-running transactions hold database connections out of the pool, block autovacuum from reclaiming dead MVCC tuples (causing table bloat), and hold row locks that stall concurrent queries. Instead, EventForge uses short claim/finalize transactions plus a `lease_token` and `lease_expires_at`.

## Exercise
Inspect `CompleteJobSuccess` in `backend/db/queries/jobs.sql` and explain how its `WHERE` clause prevents a slow worker from overwriting a `cancelled` job.
