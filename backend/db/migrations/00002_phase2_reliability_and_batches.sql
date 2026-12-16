-- +goose Up
-- +goose StatementBegin

-- 1. Batches table for multi-file bulk processing
CREATE TABLE batches (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT        NOT NULL DEFAULT '',
    type            TEXT        NOT NULL,
    priority        INT         NOT NULL DEFAULT 1 CHECK (priority BETWEEN 0 AND 3),
    payload         JSONB       NOT NULL DEFAULT '{}'::jsonb,
    status          TEXT        NOT NULL DEFAULT 'running'
                                CHECK (status IN ('pending', 'running', 'completed', 'partial_failure', 'failed', 'cancelled')),
    total_jobs      INT         NOT NULL DEFAULT 0 CHECK (total_jobs >= 0),
    idempotency_key TEXT        UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at    TIMESTAMPTZ,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_batches_created_at
    ON batches (created_at DESC);

-- 2. Extend jobs table with Phase 2 reliability, retry, priority, timeout, and batch columns
ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_status_check;
ALTER TABLE jobs
    ADD CONSTRAINT jobs_status_check
    CHECK (status IN ('pending', 'queued', 'running', 'retry_wait', 'succeeded', 'failed', 'cancelled', 'dead_lettered'));

ALTER TABLE jobs ALTER COLUMN priority SET DEFAULT 1;
ALTER TABLE jobs ALTER COLUMN max_attempts SET DEFAULT 5;

ALTER TABLE jobs
    ADD COLUMN IF NOT EXISTS batch_id            UUID        REFERENCES batches(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS next_retry_at       TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS retry_policy        JSONB       NOT NULL DEFAULT '{"max_attempts":5,"initial_delay_ms":2000,"max_delay_ms":60000,"backoff_multiplier":2.0}'::jsonb,
    ADD COLUMN IF NOT EXISTS failure_class       TEXT        CHECK (failure_class IS NULL OR failure_class IN ('transient', 'permanent', 'validation', 'timeout', 'cancelled', 'worker_loss')),
    ADD COLUMN IF NOT EXISTS dead_lettered_at    TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS replayed_from_job_id UUID       REFERENCES jobs(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS timeout_seconds     INT         NOT NULL DEFAULT 120 CHECK (timeout_seconds > 0),
    ADD COLUMN IF NOT EXISTS attempt_generation  INT         NOT NULL DEFAULT 1 CHECK (attempt_generation > 0);

CREATE INDEX idx_jobs_retry_wait_due
    ON jobs (next_retry_at ASC)
    WHERE status = 'retry_wait';

CREATE INDEX idx_jobs_batch_id
    ON jobs (batch_id, created_at ASC)
    WHERE batch_id IS NOT NULL;

CREATE INDEX idx_jobs_priority_active
    ON jobs (priority DESC, created_at ASC)
    WHERE status IN ('pending', 'queued');

-- 3. Authoritative PostgreSQL Dead-Letter Queue ledger
CREATE TABLE dead_letters (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id            UUID        NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    job_type          TEXT        NOT NULL,
    failure_class     TEXT        NOT NULL,
    error_code        TEXT,
    error_message     TEXT,
    attempt_count     INT         NOT NULL CHECK (attempt_count >= 0),
    payload           JSONB       NOT NULL DEFAULT '{}'::jsonb,
    input_artifact_id UUID        REFERENCES artifacts(id) ON DELETE SET NULL,
    replayed_job_id   UUID        REFERENCES jobs(id) ON DELETE SET NULL,
    replayed_at       TIMESTAMPTZ,
    dead_lettered_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_dead_letters_dead_lettered_at
    ON dead_letters (dead_lettered_at DESC);

CREATE INDEX idx_dead_letters_job_type
    ON dead_letters (job_type, dead_lettered_at DESC);

CREATE INDEX idx_dead_letters_failure_class
    ON dead_letters (failure_class, dead_lettered_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS dead_letters;
DROP INDEX IF EXISTS idx_jobs_priority_active;
DROP INDEX IF EXISTS idx_jobs_batch_id;
DROP INDEX IF EXISTS idx_jobs_retry_wait_due;
ALTER TABLE jobs
    DROP COLUMN IF EXISTS attempt_generation,
    DROP COLUMN IF EXISTS timeout_seconds,
    DROP COLUMN IF EXISTS replayed_from_job_id,
    DROP COLUMN IF EXISTS dead_lettered_at,
    DROP COLUMN IF EXISTS failure_class,
    DROP COLUMN IF EXISTS retry_policy,
    DROP COLUMN IF EXISTS next_retry_at,
    DROP COLUMN IF EXISTS batch_id;
ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_status_check;
ALTER TABLE jobs
    ADD CONSTRAINT jobs_status_check
    CHECK (status IN ('pending', 'queued', 'running', 'succeeded', 'failed', 'cancelled'));
DROP TABLE IF EXISTS batches;
-- +goose StatementEnd
