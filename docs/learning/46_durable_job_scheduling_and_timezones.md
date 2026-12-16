# 46 — Durable Job Scheduling, Cron, and Timezones

## Why It Matters
In-memory `time.Sleep` or `cron` goroutines lose their state on process restart and fire duplicates when you run two scheduler replicas.

## Core Concept
EventForge persists every schedule in PostgreSQL (`schedules`) with `next_run_at`, `timezone` (e.g. `Asia/Kolkata`), `missed_run_policy` (`skip`, `execute_once`, `catch_up`), and `overlap_policy` (`allow`, `skip`).
- **Multi-instance safety**: Schedulers claim due rows with `FOR UPDATE SKIP LOCKED`.
- **Exact deduplication**: Every firing inserts into `schedule_runs` with `UNIQUE (schedule_id, scheduled_for)`. Even if two schedulers race, PostgreSQL guarantees at most one run per scheduled timestamp.
- **Outbox integration**: Creating the job/workflow run and advancing `next_run_at` happen transactionally.
- **Deterministic testing**: The scheduler takes an injectable `Clock` (`func() time.Time`), letting unit tests fast-forward across DST and midnight boundaries in milliseconds.

## Where It Lives in EventForge
- Engine: `backend/internal/scheduler/scheduler.go` (`ComputeNextRun`, `ProcessDueSchedules`, `TriggerNow`)
- Unit Tests: `backend/internal/scheduler/scheduler_test.go`
- Background Loop: `backend/cmd/publisher/main.go`
- UI: `apps/web/src/pages/SchedulesPage.tsx`

## Common Mistakes
- Computing cron in local server timezone instead of explicit IANA `time.LoadLocation(tz)`.
- Allowing catch-up loops to be unbounded after a long outage (causing a thundering herd).

## Hands-On Experiment
Run `cd backend && go test -v ./internal/scheduler/...` to watch injectable-clock tests verify `Asia/Kolkata` cron advancement, overlap skipping, and missed-run policies.

## Interview Check
- How does `UNIQUE (schedule_id, scheduled_for)` prevent duplicate scheduled jobs across multiple active scheduler instances?
