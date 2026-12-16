-- +goose Up
-- +goose StatementBegin

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. Artifacts: server-managed metadata for uploaded inputs and processed outputs
CREATE TABLE artifacts (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    original_filename TEXT        NOT NULL,
    content_type      TEXT        NOT NULL,
    byte_size         BIGINT      NOT NULL CHECK (byte_size >= 0),
    sha256            TEXT        NOT NULL,
    storage_key       TEXT        NOT NULL UNIQUE,
    kind              TEXT        NOT NULL CHECK (kind IN ('input', 'output')),
    metadata          JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at        TIMESTAMPTZ
);

CREATE INDEX idx_artifacts_expires_at
    ON artifacts (expires_at)
    WHERE expires_at IS NOT NULL;

CREATE INDEX idx_artifacts_created_at
    ON artifacts (created_at DESC);

-- 2. Workers: registered worker processes with heartbeats and metrics
CREATE TABLE workers (
    id                TEXT        PRIMARY KEY,
    hostname          TEXT        NOT NULL,
    concurrency       INT         NOT NULL CHECK (concurrency > 0),
    supported_types   TEXT[]      NOT NULL DEFAULT '{}',
    status            TEXT        NOT NULL DEFAULT 'online'
                                  CHECK (status IN ('online', 'draining', 'offline')),
    current_jobs      INT         NOT NULL DEFAULT 0 CHECK (current_jobs >= 0),
    jobs_completed    BIGINT      NOT NULL DEFAULT 0 CHECK (jobs_completed >= 0),
    jobs_failed       BIGINT      NOT NULL DEFAULT 0 CHECK (jobs_failed >= 0),
    started_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_workers_last_heartbeat
    ON workers (last_heartbeat_at DESC);

-- 3. Jobs: authoritative job state machine
CREATE TABLE jobs (
    id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    type               TEXT        NOT NULL,
    status             TEXT        NOT NULL DEFAULT 'pending'
                                   CHECK (status IN ('pending', 'queued', 'running', 'succeeded', 'failed', 'cancelled')),
    priority           INT         NOT NULL DEFAULT 0,
    payload            JSONB       NOT NULL DEFAULT '{}'::jsonb,
    result             JSONB,
    input_artifact_id  UUID        REFERENCES artifacts(id) ON DELETE SET NULL,
    output_artifact_id UUID        REFERENCES artifacts(id) ON DELETE SET NULL,
    attempt_count      INT         NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    max_attempts       INT         NOT NULL DEFAULT 3 CHECK (max_attempts > 0),
    assigned_worker    TEXT        REFERENCES workers(id) ON DELETE SET NULL,
    lease_token        UUID,
    lease_expires_at   TIMESTAMPTZ,
    error_code         TEXT,
    error_message      TEXT,
    idempotency_key    TEXT        UNIQUE,
    request_hash       TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    queued_at          TIMESTAMPTZ,
    started_at         TIMESTAMPTZ,
    completed_at       TIMESTAMPTZ,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_jobs_created_at_desc
    ON jobs (created_at DESC);

CREATE INDEX idx_jobs_status_created_at
    ON jobs (status, created_at DESC);

CREATE INDEX idx_jobs_type_created_at
    ON jobs (type, created_at DESC);

CREATE INDEX idx_jobs_running_lease_expires
    ON jobs (lease_expires_at)
    WHERE status = 'running';

CREATE INDEX idx_jobs_assigned_worker
    ON jobs (assigned_worker)
    WHERE status = 'running';

-- 4. Job Attempts: per-attempt execution history and lease fencing audit trail
CREATE TABLE job_attempts (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id         UUID        NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_number INT         NOT NULL CHECK (attempt_number > 0),
    worker_id      TEXT        REFERENCES workers(id) ON DELETE SET NULL,
    lease_token    UUID        NOT NULL,
    status         TEXT        NOT NULL DEFAULT 'running'
                               CHECK (status IN ('running', 'succeeded', 'failed', 'cancelled', 'abandoned')),
    error_code     TEXT,
    error_message  TEXT,
    started_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at    TIMESTAMPTZ,
    duration_ms    BIGINT,
    UNIQUE (job_id, attempt_number)
);

CREATE INDEX idx_job_attempts_job_id
    ON job_attempts (job_id, attempt_number DESC);

-- 5. Job Events: append-only timeline & SSE replay source
CREATE TABLE job_events (
    seq        BIGSERIAL   PRIMARY KEY,
    id         UUID        NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    job_id     UUID        NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    event_type TEXT        NOT NULL,
    status     TEXT        NOT NULL,
    worker_id  TEXT,
    message    TEXT        NOT NULL DEFAULT '',
    data       JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_job_events_job_id_seq
    ON job_events (job_id, seq ASC);

-- Notify SSE listeners whenever a new job event is persisted
CREATE OR REPLACE FUNCTION notify_job_event() RETURNS TRIGGER AS $$
BEGIN
    PERFORM pg_notify('eventforge_job_events', NEW.seq::text);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_job_events_notify
    AFTER INSERT ON job_events
    FOR EACH ROW
    EXECUTE FUNCTION notify_job_event();

-- 6. Outbox Events: transactional outbox for reliable RabbitMQ publishing
CREATE TABLE outbox_events (
    id           BIGSERIAL   PRIMARY KEY,
    job_id       UUID        NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    event_type   TEXT        NOT NULL,
    routing_key  TEXT        NOT NULL,
    payload      JSONB       NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'pending'
                             CHECK (status IN ('pending', 'published', 'failed')),
    attempts     INT         NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published_at TIMESTAMPTZ
);

CREATE INDEX idx_outbox_events_pending
    ON outbox_events (id ASC)
    WHERE status = 'pending';

CREATE INDEX idx_outbox_events_job_id
    ON outbox_events (job_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS trg_job_events_notify ON job_events;
DROP FUNCTION IF EXISTS notify_job_event();
DROP TABLE IF EXISTS outbox_events;
DROP TABLE IF EXISTS job_events;
DROP TABLE IF EXISTS job_attempts;
DROP TABLE IF EXISTS jobs;
DROP TABLE IF EXISTS workers;
DROP TABLE IF EXISTS artifacts;
-- +goose StatementEnd
