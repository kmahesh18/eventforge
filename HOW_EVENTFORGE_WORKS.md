# How EventForge Works — From Click to Download

This walkthrough traces a single job from the moment you click **Submit** in the browser all the way through PostgreSQL, the Transactional Outbox, RabbitMQ, a Worker goroutine, Local Artifact Storage, and back to your screen via Server-Sent Events (SSE).

---

## 1. Where Everything Runs & What Each Port Means

| Component | Runs Where (Dev Mode) | Port | Role |
|---|---|---|---|
| **PostgreSQL 17** | Docker (`eventforge-postgres-1`) | `127.0.0.1:5432` | Authoritative state ledger (`jobs`, `job_attempts`, `job_events`, `outbox_events`, `batches`, `dead_letters`, `workers`, `artifacts`) |
| **RabbitMQ 4** | Docker (`eventforge-rabbitmq-1`) | `127.0.0.1:5672` (AMQP), `15672` (UI) | Durable priority queues (`critical`, `high`, `normal`, `low`) & DLQ |
| **Go API (`cmd/api`)** | Native (`tmux:0`) or Docker | `127.0.0.1:8080` | REST endpoints, rate limiting, artifact streaming, SSE hub |
| **Outbox Publisher & Retry Scheduler (`cmd/publisher`)** | Native (`tmux:1`) or Docker | None (outbound only) | Polls `outbox_events` & `retry_wait` jobs, publishes to RabbitMQ |
| **Worker(s) (`cmd/worker`)** | Native (`tmux:2`) or Docker | None (outbound only) | Claims leases, executes handlers, renews leases, reaps crashed peers |
| **React Frontend (`apps/web`)** | Native Vite (`tmux:3`) or Nginx | `127.0.0.1:5173` (dev) / `3000` (Docker) | Editorial UI, drag-and-drop uploads, live SSE subscriber |

---

## 2. End-to-End Request & Execution Sequence

```mermaid
sequenceDiagram
    participant UI as Browser (React)
    participant API as Go API (cmd/api)
    participant PG as PostgreSQL 17
    participant PUB as Publisher (cmd/publisher)
    participant RMQ as RabbitMQ 4
    participant WRK as Worker (cmd/worker)
    participant FS as Local Storage (.data/artifacts)

    UI->>API: POST /api/v1/artifacts (multipart file)
    API->>FS: Stream bytes + compute SHA-256 -> UUID key
    API->>PG: INSERT INTO artifacts
    API-->>UI: 201 Created (artifact_id)

    UI->>API: POST /api/v1/jobs (type, priority, artifact_id, Idempotency-Key)
    API->>PG: BEGIN TX: INSERT jobs + job_events + outbox_events; COMMIT
    PG-->>API: pg_notify('eventforge_job_events', seq)
    API-->>UI: 202 Accepted (job_id) & SSE event: job.created

    PUB->>PG: SELECT ... FROM outbox_events WHERE status='pending' FOR UPDATE SKIP LOCKED
    PUB->>RMQ: Publish (mandatory=true, persistent) -> wait Confirm Ack
    PUB->>PG: UPDATE outbox_events='published', UPDATE jobs='queued' WHERE status='pending'

    RMQ-->>WRK: Deliver JobMessage (manual ack, weighted fair priority)
    WRK->>PG: ClaimJob (status IN pending/queued, attempt_generation match, new lease_token)
    WRK->>FS: Open input artifact (outside DB transaction!)
    WRK->>WRK: Execute handler (with context.WithTimeout + lease renewal loop)
    WRK->>FS: Save output artifact (atomic temp file + rename)
    WRK->>PG: CompleteJobSuccess (WHERE status='running' AND lease_token=$2) + job.succeeded
    WRK->>RMQ: basic.ack (ONLY after PostgreSQL commits!)
    PG-->>API: pg_notify('eventforge_job_events', seq)
    API-->>UI: SSE event: job.succeeded (UI unlocks Download button!)
```

---

## 3. Complete Job State Machine (Phase 2)

```mermaid
stateDiagram-v2
    [*] --> pending : POST /api/v1/jobs (atomic outbox)
    pending --> queued : Outbox publisher confirms RabbitMQ publish
    pending --> running : Fast worker claims before queued commit
    queued --> running : Worker claims with lease_token
    running --> succeeded : Fenced CompleteJobSuccess
    running --> retry_wait : Transient/timeout error (attempts < max)
    retry_wait --> pending : Durable retry scheduler (next_retry_at <= NOW)
    running --> dead_lettered : Permanent error OR attempts exhausted
    running --> pending : Abandoned lease reclaimed by reaper
    pending --> cancelled : User cancel
    queued --> cancelled : User cancel
    running --> cancelled : User cancel (fences out worker)
    retry_wait --> cancelled : User cancel
    failed --> pending : Manual retry
    cancelled --> pending : Manual retry
    dead_lettered --> pending : Manual retry / DLQ replay
```

---

## 4. Tracing the Real Source Files

1. **HTTP Reception & Protection**: [`backend/internal/httpapi/server.go`](backend/internal/httpapi/server.go) applies `TokenBucket` rate limiting ([`ratelimit.go`](backend/internal/httpapi/ratelimit.go)) and checks `CheckBacklogCapacity` before decoding JSON.
2. **Atomic Persistence**: [`Service.CreateJob`](backend/internal/jobs/service.go) validates the handler and input artifact, hashes the canonical request for idempotency, and writes `jobs`, `job_events`, and `outbox_events` in one `pgx` transaction using `sqlc`-generated queries ([`backend/internal/database/sqlcgen/`](backend/internal/database/sqlcgen/)).
3. **Outbox Relay & Retry Scheduler**: [`OutboxPublisher.ProcessBatch`](backend/internal/worker/publisher.go) locks pending outbox rows with `FOR UPDATE SKIP LOCKED`, publishes with RabbitMQ `mandatory=true` + publisher confirms, and `ProcessDueRetries` promotes expired `retry_wait` jobs back to `pending` with a bumped `attempt_generation`.
4. **Weighted Fair Priority Consumption**: [`RabbitConsumer.consumeOnce`](backend/internal/queue/rabbitmq.go) consumes from `critical`, `high`, `normal`, and `low` queues using a weighted schedule (`[crit, crit, high, crit, normal, crit, high, low]`) so critical jobs go first without starving low-priority work.
5. **Fenced Execution**: [`Worker.handleDelivery`](backend/internal/worker/worker.go) claims the job with a unique `lease_token`, enforces `context.WithTimeout` for the job deadline, renews the lease in a background goroutine, executes the handler completely **outside** any DB transaction, and finalizes via `WHERE id = $1 AND status = 'running' AND lease_token = $2`. If fenced out, it cleans up any stale output artifact immediately.
6. **Live Browser Updates**: `trg_job_events_notify` fires `pg_notify` on every `job_events` insert; [`events.Hub`](backend/internal/events/hub.go) fans out to SSE clients, and `handleEventStream` uses a `seen` sequence set + 64-seq lookback replay window so out-of-order concurrent PostgreSQL commits are never dropped.

---

## 5. Glossary of Key Terms
- **Transactional Outbox**: Writing an event row into the same database transaction as the state change so a relay process can publish it reliably without dual-write data loss.
- **Fencing Token (`lease_token`)**: A unique token issued per execution attempt and checked on final write so a paused/zombie worker cannot overwrite a newer worker's state.
- **Full Jitter**: Choosing a random retry delay uniformly in `[0, min(maxDelay, base * 2^(attempt-1))]` to prevent synchronized "thundering herd" retry spikes.
- **Backpressure**: Explicitly rejecting or slowing new admissions (`HTTP 429` + `Retry-After`) when queues saturate rather than crashing with Out-Of-Memory errors.
- **Claim-Check Pattern**: Storing large binary files in object/file storage and passing only a tiny UUID reference through the message broker.
