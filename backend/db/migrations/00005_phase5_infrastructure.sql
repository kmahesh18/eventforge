-- +goose Up
-- +goose StatementBegin

-- Add trace_id to jobs so distributed traces from Go API -> Publisher -> RabbitMQ -> Rust/Go Worker
-- are persisted and inspectable in authorized job detail views.
ALTER TABLE jobs
    ADD COLUMN IF NOT EXISTS trace_id TEXT;

CREATE INDEX IF NOT EXISTS idx_jobs_trace_id ON jobs (trace_id) WHERE trace_id IS NOT NULL;

-- Independent durable outbox for Apache Kafka analytics streaming.
-- Keeping this separate from outbox_events ensures Kafka downtime NEVER blocks
-- ordinary RabbitMQ job execution.
CREATE TABLE IF NOT EXISTS kafka_outbox_events (
    id              BIGSERIAL PRIMARY KEY,
    event_id        UUID NOT NULL UNIQUE,
    topic           TEXT NOT NULL,
    partition_key   TEXT NOT NULL,
    event_type      TEXT NOT NULL,
    schema_version  INTEGER NOT NULL DEFAULT 1,
    project_id      UUID REFERENCES projects(id) ON DELETE SET NULL,
    resource_id     TEXT NOT NULL,
    payload         JSONB NOT NULL,
    trace_id        TEXT,
    published_at    TIMESTAMPTZ,
    attempt_count   INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_kafka_outbox_pending
    ON kafka_outbox_events (id ASC)
    WHERE published_at IS NULL;

-- Idempotent consumer ledger for Kafka consumer groups.
-- Prevents duplicate Kafka deliveries or replays from double-counting analytics.
CREATE TABLE IF NOT EXISTS kafka_processed_events (
    consumer_group  TEXT NOT NULL,
    event_id        UUID NOT NULL,
    topic           TEXT NOT NULL,
    partition_id    INTEGER NOT NULL DEFAULT 0,
    event_offset    BIGINT NOT NULL DEFAULT 0,
    processed_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (consumer_group, event_id)
);

-- Execution analytics table populated by the execution-analytics Kafka consumer group.
CREATE TABLE IF NOT EXISTS execution_analytics (
    id              BIGSERIAL PRIMARY KEY,
    event_id        UUID NOT NULL UNIQUE,
    project_id      UUID REFERENCES projects(id) ON DELETE SET NULL,
    job_id          TEXT NOT NULL,
    job_type        TEXT NOT NULL,
    event_type      TEXT NOT NULL,
    runtime         TEXT NOT NULL DEFAULT 'unknown',
    duration_ms     BIGINT NOT NULL DEFAULT 0,
    queue_wait_ms   BIGINT NOT NULL DEFAULT 0,
    trace_id        TEXT,
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_execution_analytics_project_time
    ON execution_analytics (project_id, occurred_at DESC);

-- Project daily usage aggregation populated by the project-usage-agg Kafka consumer group.
CREATE TABLE IF NOT EXISTS project_usage_daily (
    usage_date      DATE NOT NULL,
    project_scope   TEXT NOT NULL, -- project UUID or 'global'
    runtime         TEXT NOT NULL DEFAULT 'unknown',
    jobs_submitted  BIGINT NOT NULL DEFAULT 0,
    jobs_succeeded  BIGINT NOT NULL DEFAULT 0,
    jobs_failed     BIGINT NOT NULL DEFAULT 0,
    jobs_retried    BIGINT NOT NULL DEFAULT 0,
    total_exec_ms   BIGINT NOT NULL DEFAULT 0,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (usage_date, project_scope, runtime)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS project_usage_daily;
DROP TABLE IF EXISTS execution_analytics;
DROP TABLE IF EXISTS kafka_processed_events;
DROP TABLE IF EXISTS kafka_outbox_events;
DROP INDEX IF EXISTS idx_jobs_trace_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS trace_id;
-- +goose StatementEnd
