# EventForge — Exercise Solutions

Reference answers for `docs/learning/EXERCISES.md`.

---

## Solution 1 — State Machine Reasoning
1. **`running -> queued` (FORBIDDEN)**: If the outbox publisher finishes `MarkJobQueued` *after* a fast worker already claimed the job, regressing to `queued` would allow a second worker to claim the same job simultaneously.
2. **`succeeded -> cancelled` (FORBIDDEN)**: `succeeded` is a final terminal state; cancelling an already-completed job would corrupt audit history.
3. **`failed -> pending` (ALLOWED)**: Manual retry transitions a failed job back to `pending` and writes a fresh outbox row.
4. **`pending -> running` (ALLOWED)**: Explicitly handles the fast-worker race where the worker consumes from RabbitMQ before the publisher commits `pending -> queued`.

---

## Solution 2 — `file.wordcount` Handler
- Implement `handlers.Handler` (`Spec()`, `Validate()`, `Execute()`).
- In `Execute`, stream the file with `bufio.NewScanner(rc)` (or `bufio.Reader` chunking to avoid `bufio.Scanner`'s 64 KB line limit), counting lines, `strings.Fields` words, and bytes in O(1) memory.
- Register `NewFileWordCountHandler()` inside `NewDefaultRegistry` in `backend/internal/handlers/registry.go`. Because `GET /api/v1/job-types` calls `s.registry.Specs()`, it becomes discoverable automatically.

---

## Solution 3 — Delayed Job Partial Index
```sql
CREATE INDEX idx_jobs_pending_scheduled
    ON jobs (scheduled_for ASC)
    WHERE status = 'pending' AND scheduled_for IS NOT NULL;
```
Only pending delayed jobs enter this B-tree; once claimed (`running`) or finished (`succeeded`), PostgreSQL automatically excludes them from the index.

---

## Solution 4 — Stale Worker Race
1. Worker A calls `CompleteJobSuccess` with `WHERE id = $1 AND status = 'running' AND lease_token = T1`.
2. In PostgreSQL, the row currently has `lease_token = T2` (or `status = 'succeeded'`, `lease_token = NULL`).
3. `0` rows match, so `QueryRow` returns `pgx.ErrNoRows`.
4. `finalizeJob` detects `errors.Is(err, pgx.ErrNoRows)`, logs `"fenced out while finalizing success; ignoring stale result"`, rolls back, and returns `nil` so Worker A acks its stale AMQP delivery without corrupting Worker B's work.

---

## Solution 5 — SSE Reconnection Gap
If you called `ReplayAfter(lastSeq)` *before* `hub.Subscribe()`, any event inserted into PostgreSQL during the few milliseconds between the `SELECT` finishing and `Subscribe()` registering would be **permanently missed** by that client! Subscribing first guarantees zero gaps, and checking `if ev.Seq <= highestSent { continue }` cleanly deduplicates any overlap.

---

## Solution 6 — Benchmark Analysis
`CreateJob` is decoupled by the Transactional Outbox: it only executes a fast single-transaction PostgreSQL write (taking ~2ms) and returns `202 Accepted` without waiting for image resizing. Completion throughput, however, is bounded by total CPU-bound worker slots (`workers × concurrency`), so scaling from 2 to 8 slots increased completed jobs/sec by 2.34x and cut p95 queue wait from 750ms to 236ms.
