# EventForge — Independent Practice Exercises

Try solving these yourself without looking at `SOLUTIONS.md` first!

## Exercise 1 — State Machine Reasoning
Which of the following transitions are **forbidden** in `backend/internal/jobs/state.go`, and why?
1. `running -> queued`
2. `succeeded -> cancelled`
3. `failed -> pending`
4. `pending -> running`

## Exercise 2 — Adding a New Job Handler (`file.wordcount`)
Design and implement a new handler `file.wordcount` in `backend/internal/handlers/` that streams any UTF-8 text file and returns `{"lines": N, "words": M, "bytes": B}` without loading the entire file into memory.
- What method must you implement to make it discoverable at `GET /api/v1/job-types`?
- Where do you register it?

## Exercise 3 — SQL Partial Index Design
Suppose EventForge adds a `scheduled_for TIMESTAMPTZ` column in Phase 4 so jobs can be delayed into the future. Write the PostgreSQL partial index that lets a scheduler efficiently find due jobs (`status = 'pending' AND scheduled_for <= NOW()`) without indexing already-completed jobs.

## Exercise 4 — Debugging a Stale Worker Race
Suppose Worker A claims Job X (`lease_token = T1`), pauses for 90 seconds, and meanwhile the reaper reclaims Job X and Worker B claims it (`lease_token = T2`).
Trace step-by-step what happens when Worker A wakes up and calls `CompleteJobSuccess(jobID, T1, result)`.

## Exercise 5 — SSE Reconnection Gap
In `backend/internal/httpapi/server.go`, `handleEventStream` calls `s.hub.Subscribe()` **before** `s.hub.ReplayAfter(...)`.
What subtle bug would occur if you reversed those two lines?

## Exercise 6 — Benchmark Analysis
In `docs/testing/PHASE1_BENCHMARK.md`, why did `accept_throughput_ps` stay near ~300 req/s regardless of worker count while `complete_jobs_per_s` jumped from `32.74` to `76.61`?
