# 15 — Technical Interview Preparation: Explaining EventForge

Use this sheet to walk an interviewer cleanly through EventForge in 5, 15, or 45 minutes.

## The 60-Second Elevator Pitch
> "I built **EventForge**, a distributed background job processing platform in Go, PostgreSQL, RabbitMQ, and React. PostgreSQL is the authoritative state ledger; RabbitMQ is the durable delivery transport. Job creation writes the job, initial event, and outbox row in one ACID transaction. An independent outbox relay publishes to RabbitMQ with publisher confirms using `FOR UPDATE SKIP LOCKED`. Workers consume with manual acks and bounded concurrency, claim jobs using fenced lease tokens, recover crashed workers via an abandoned-lease reaper, and stream real-time state transitions to the browser over SSE backed by PostgreSQL `LISTEN/NOTIFY` with `Last-Event-ID` replay."

## Top 8 Deep-Dive Interview Questions & Strong Answers

1. **Q: Why use BOTH PostgreSQL and RabbitMQ instead of just PostgreSQL or just RabbitMQ?**
   - *A*: PostgreSQL gives ACID transactions, rich filtering/pagination, idempotency constraints, and durable audit timelines. RabbitMQ gives low-latency push delivery, prefetch backpressure, and consumer disconnect detection without polling DB tables from dozens of workers.
2. **Q: How do you prevent losing a job if RabbitMQ is down when a user submits a job?**
   - *A*: The Transactional Outbox (`outbox_events`). `POST /api/v1/jobs` only needs PostgreSQL to commit. When RabbitMQ recovers, `cmd/publisher` automatically relays all pending outbox rows with publisher confirms.
3. **Q: What happens if a worker crashes mid-job?**
   - *A*: Two safety nets: (1) RabbitMQ detects the dropped TCP connection and redelivers the unacked message; (2) if the worker hangs without closing TCP, `lease_expires_at` expires and `ReapExpiredLeases` marks the attempt `abandoned`, moves the job back to `pending`, and re-enqueues it via the outbox.
4. **Q: What if the hung worker wakes up 2 minutes later and tries to mark the job `succeeded`?**
   - *A*: It is fenced out! `CompleteJobSuccess` requires `WHERE id = $1 AND status = 'running' AND lease_token = $2`. Because the job was reclaimed or cancelled, `lease_token` no longer matches (`0` rows updated), so the stale result is discarded safely.
5. **Q: What if a fast worker claims a job before the outbox publisher updates `status = 'queued'`?**
   - *A*: `MarkJobQueued` uses `WHERE id = $1 AND status = 'pending'`. It never overwrites `running`, `succeeded`, `failed`, or `cancelled`.
6. **Q: How does SSE work across separate API, Publisher, and Worker processes without Redis?**
   - *A*: An `AFTER INSERT` trigger on `job_events` fires `pg_notify('eventforge_job_events', NEW.seq::text)`. The API's `events.Hub` listens on that channel and fans out to browsers, while `Last-Event-ID` replays missed events from `job_events WHERE seq > $1`.
7. **Q: How do you handle duplicate API submissions from retrying clients?**
   - *A*: `Idempotency-Key` + canonical JSON SHA-256 `request_hash` + `UNIQUE` constraint. Same key + same hash replays `200 OK`; same key + different hash returns `409 Conflict`.
8. **Q: What were your real benchmark numbers and bottlenecks?**
   - *A*: On 1024x768 PNG Catmull-Rom resizes, API acceptance stayed at ~240–314 req/s while completion scaled from 32.74 jobs/s (1 worker) to 76.61 jobs/s (4 workers), cutting p95 e2e latency from 794ms to 300ms. CPU-bound image resampling and Go GC contention at higher concurrency motivate our Phase 3 Rust+Rayon worker experiment.
