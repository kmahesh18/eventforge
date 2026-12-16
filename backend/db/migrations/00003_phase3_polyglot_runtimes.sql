-- +goose Up
-- +goose StatementBegin

-- 1. Extend workers table with polyglot runtime metadata & resource telemetry
ALTER TABLE workers
    ADD COLUMN IF NOT EXISTS runtime          TEXT             NOT NULL DEFAULT 'go'
                                              CHECK (runtime IN ('go', 'rust')),
    ADD COLUMN IF NOT EXISTS version          TEXT             NOT NULL DEFAULT '0.3.0',
    ADD COLUMN IF NOT EXISTS memory_rss_bytes BIGINT           NOT NULL DEFAULT 0 CHECK (memory_rss_bytes >= 0),
    ADD COLUMN IF NOT EXISTS cpu_percent      DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (cpu_percent >= 0);

CREATE INDEX IF NOT EXISTS idx_workers_runtime_status
    ON workers (runtime, status, last_heartbeat_at DESC);

-- 2. Extend jobs table with requested & actual execution runtime
ALTER TABLE jobs
    ADD COLUMN IF NOT EXISTS requested_runtime TEXT NOT NULL DEFAULT 'auto'
                                               CHECK (requested_runtime IN ('auto', 'go', 'rust')),
    ADD COLUMN IF NOT EXISTS executed_runtime  TEXT
                                               CHECK (executed_runtime IS NULL OR executed_runtime IN ('go', 'rust'));

CREATE INDEX IF NOT EXISTS idx_jobs_requested_runtime
    ON jobs (requested_runtime, status);

-- 3. Extend batches table with requested runtime
ALTER TABLE batches
    ADD COLUMN IF NOT EXISTS requested_runtime TEXT NOT NULL DEFAULT 'auto'
                                               CHECK (requested_runtime IN ('auto', 'go', 'rust'));

-- 4. Persisted Performance Lab benchmark runs (real Go vs Rust measurements)
CREATE TABLE IF NOT EXISTS benchmark_runs (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    operation    TEXT        NOT NULL,
    runtime      TEXT        NOT NULL CHECK (runtime IN ('go', 'rust')),
    workers      INT         NOT NULL CHECK (workers > 0),
    concurrency  INT         NOT NULL CHECK (concurrency > 0),
    job_count    INT         NOT NULL CHECK (job_count > 0),
    warmup_count INT         NOT NULL DEFAULT 0 CHECK (warmup_count >= 0),
    metrics      JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_benchmark_runs_created
    ON benchmark_runs (created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS benchmark_runs;
ALTER TABLE batches DROP COLUMN IF EXISTS requested_runtime;
DROP INDEX IF EXISTS idx_jobs_requested_runtime;
ALTER TABLE jobs
    DROP COLUMN IF EXISTS executed_runtime,
    DROP COLUMN IF EXISTS requested_runtime;
DROP INDEX IF EXISTS idx_workers_runtime_status;
ALTER TABLE workers
    DROP COLUMN IF EXISTS cpu_percent,
    DROP COLUMN IF EXISTS memory_rss_bytes,
    DROP COLUMN IF EXISTS version,
    DROP COLUMN IF EXISTS runtime;
-- +goose StatementEnd
