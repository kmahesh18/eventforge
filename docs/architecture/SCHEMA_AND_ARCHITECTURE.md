# EventForge — Schema & System Architecture

## Entity-Relationship Diagram

```mermaid
erDiagram
    artifacts ||--o{ jobs : "input_artifact_id"
    artifacts ||--o{ jobs : "output_artifact_id"
    workers ||--o{ jobs : "assigned_worker"
    workers ||--o{ job_attempts : "worker_id"
    jobs ||--o{ job_attempts : "job_id"
    jobs ||--o{ job_events : "job_id"
    jobs ||--o{ outbox_events : "job_id"

    artifacts {
        uuid id PK
        text original_filename
        text content_type
        bigint byte_size
        text sha256
        text storage_key UK
        text kind
        jsonb metadata
        timestamptz created_at
        timestamptz expires_at
    }

    workers {
        text id PK
        text hostname
        int concurrency
        text_array supported_types
        text status
        int current_jobs
        bigint jobs_completed
        bigint jobs_failed
        timestamptz started_at
        timestamptz last_heartbeat_at
        timestamptz updated_at
    }

    jobs {
        uuid id PK
        text type
        text status
        int priority
        jsonb payload
        jsonb result
        uuid input_artifact_id FK
        uuid output_artifact_id FK
        int attempt_count
        int max_attempts
        text assigned_worker FK
        uuid lease_token
        timestamptz lease_expires_at
        text error_code
        text error_message
        text idempotency_key UK
        text request_hash
        timestamptz created_at
        timestamptz queued_at
        timestamptz started_at
        timestamptz completed_at
        timestamptz updated_at
    }

    job_attempts {
        uuid id PK
        uuid job_id FK
        int attempt_number
        text worker_id FK
        uuid lease_token
        text status
        text error_code
        text error_message
        timestamptz started_at
        timestamptz finished_at
        bigint duration_ms
    }

    job_events {
        bigserial seq PK
        uuid id UK
        uuid job_id FK
        text event_type
        text status
        text worker_id
        text message
        jsonb data
        timestamptz created_at
    }

    outbox_events {
        bigserial id PK
        uuid job_id FK
        text event_type
        text routing_key
        jsonb payload
        text status
        int attempts
        text last_error
        timestamptz created_at
        timestamptz published_at
    }
```

## Index Rationale

| Index | Table | Why It Exists |
|---|---|---|
| `idx_jobs_created_at_desc` | `jobs` | Default newest-first pagination on `GET /api/v1/jobs`. |
| `idx_jobs_status_created_at` | `jobs` | Composite index for filtered job history (`WHERE status = $1 ORDER BY created_at DESC`). |
| `idx_jobs_type_created_at` | `jobs` | Filtered queries by job operation (`image.resize`, `image.convert`, `file.checksum`). |
| `idx_jobs_running_lease_expires` | `jobs` (partial `WHERE status = 'running'`) | Tiny partial index allowing the abandoned-lease reaper to find expired leases in O(log N) without scanning historical succeeded jobs. |
| `idx_job_events_job_id_seq` | `job_events` | Ordered timeline fetch for `GET /api/v1/jobs/{id}/events`. Primary key `seq` handles `WHERE seq > $1` SSE `Last-Event-ID` replay. |
| `idx_outbox_events_pending` | `outbox_events` (partial `WHERE status = 'pending'`) | Keeps `FetchPendingOutboxEvents ... FOR UPDATE SKIP LOCKED` fast even after millions of published outbox rows accumulate. |
| `idx_workers_last_heartbeat` | `workers` | Fast listing of active workers ordered by recency. |
| `idx_artifacts_expires_at` | `artifacts` (partial `WHERE expires_at IS NOT NULL`) | Efficient retention cleanup sweeps. |

## Inspecting Query Plans with `EXPLAIN`

Run these directly against your local PostgreSQL container:

```bash
source .env
psql "$DATABASE_URL" -c "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM outbox_events WHERE status = 'pending' ORDER BY id ASC LIMIT 50 FOR UPDATE SKIP LOCKED;"
psql "$DATABASE_URL" -c "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM jobs WHERE status = 'running' AND lease_expires_at < NOW() ORDER BY lease_expires_at ASC LIMIT 20 FOR UPDATE SKIP LOCKED;"
psql "$DATABASE_URL" -c "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM job_events WHERE job_id = (SELECT id FROM jobs LIMIT 1) ORDER BY seq ASC;"
```
