-- +goose Up
-- +goose StatementBegin

-- ============================================================
-- 4A & 4B: Authentication, Organizations, Projects, RBAC, API Keys & Audit Logs
-- ============================================================

CREATE TABLE users (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email            TEXT NOT NULL UNIQUE,
    password_hash    TEXT NOT NULL,
    display_name     TEXT NOT NULL,
    avatar_url       TEXT,
    theme_preference TEXT NOT NULL DEFAULT 'light' CHECK (theme_preference IN ('light', 'dark')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   TEXT NOT NULL UNIQUE,
    csrf_token   TEXT NOT NULL,
    user_agent   TEXT NOT NULL DEFAULT '',
    ip_address   TEXT NOT NULL DEFAULT '',
    expires_at   TIMESTAMPTZ NOT NULL,
    revoked_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_sessions_user_id ON sessions (user_id, created_at DESC);
CREATE INDEX idx_sessions_expires_at ON sessions (expires_at) WHERE revoked_at IS NULL;

CREATE TABLE organizations (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL UNIQUE,
    is_personal BOOLEAN NOT NULL DEFAULT FALSE,
    created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE organization_members (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'developer', 'viewer')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (organization_id, user_id)
);

CREATE INDEX idx_org_members_user_id ON organization_members (user_id);

CREATE TABLE invitations (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email           TEXT NOT NULL,
    role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'developer', 'viewer')),
    token_hash      TEXT NOT NULL UNIQUE,
    invited_by      UUID REFERENCES users(id) ON DELETE SET NULL,
    accepted_at     TIMESTAMPTZ,
    expires_at      TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_invitations_org_id ON invitations (organization_id, created_at DESC);

CREATE TABLE projects (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    slug            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    settings        JSONB NOT NULL DEFAULT '{}'::jsonb,
    archived_at     TIMESTAMPTZ,
    created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, slug)
);

CREATE INDEX idx_projects_org_id ON projects (organization_id, created_at DESC);

CREATE TABLE project_members (
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'developer', 'viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, user_id)
);

CREATE INDEX idx_project_members_user_id ON project_members (user_id);

CREATE TABLE api_keys (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    key_prefix      TEXT NOT NULL,
    key_hash        TEXT NOT NULL UNIQUE,
    scopes          TEXT[] NOT NULL DEFAULT ARRAY['jobs:read', 'jobs:write', 'artifacts:read', 'artifacts:write']::TEXT[],
    created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
    expires_at      TIMESTAMPTZ,
    revoked_at      TIMESTAMPTZ,
    last_used_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_api_keys_project_id ON api_keys (project_id, created_at DESC);

CREATE TABLE audit_logs (
    id               BIGSERIAL PRIMARY KEY,
    organization_id  UUID REFERENCES organizations(id) ON DELETE SET NULL,
    project_id       UUID REFERENCES projects(id) ON DELETE SET NULL,
    actor_user_id    UUID REFERENCES users(id) ON DELETE SET NULL,
    actor_api_key_id UUID REFERENCES api_keys(id) ON DELETE SET NULL,
    action           TEXT NOT NULL,
    resource_type    TEXT NOT NULL,
    resource_id      TEXT NOT NULL DEFAULT '',
    metadata         JSONB NOT NULL DEFAULT '{}'::jsonb,
    ip_address       TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_org_created ON audit_logs (organization_id, created_at DESC);
CREATE INDEX idx_audit_logs_project_created ON audit_logs (project_id, created_at DESC);

-- Explicit tenant ownership on existing Phase 1-3 tables.
-- Existing historical rows keep project_id = NULL so they are preserved safely
-- and never leaked into newly registered users' projects.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS project_id UUID REFERENCES projects(id) ON DELETE SET NULL;
ALTER TABLE artifacts ADD COLUMN IF NOT EXISTS project_id UUID REFERENCES projects(id) ON DELETE SET NULL;
ALTER TABLE batches ADD COLUMN IF NOT EXISTS project_id UUID REFERENCES projects(id) ON DELETE SET NULL;
ALTER TABLE dead_letters ADD COLUMN IF NOT EXISTS project_id UUID REFERENCES projects(id) ON DELETE SET NULL;
ALTER TABLE benchmark_runs ADD COLUMN IF NOT EXISTS project_id UUID REFERENCES projects(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_jobs_project_created ON jobs (project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_artifacts_project_created ON artifacts (project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_batches_project_created ON batches (project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_dead_letters_project_created ON dead_letters (project_id, dead_lettered_at DESC);

-- ============================================================
-- 4C: Durable Job & Workflow Scheduler
-- ============================================================

CREATE TABLE schedules (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    description        TEXT NOT NULL DEFAULT '',
    schedule_kind      TEXT NOT NULL CHECK (schedule_kind IN ('cron', 'interval', 'once')),
    cron_expression    TEXT,
    interval_seconds   INTEGER CHECK (interval_seconds IS NULL OR interval_seconds >= 10),
    run_at             TIMESTAMPTZ,
    timezone           TEXT NOT NULL DEFAULT 'UTC',
    target_kind        TEXT NOT NULL CHECK (target_kind IN ('job', 'workflow')),
    job_type           TEXT,
    workflow_id        UUID,
    payload            JSONB NOT NULL DEFAULT '{}'::jsonb,
    input_artifact_id  UUID REFERENCES artifacts(id) ON DELETE SET NULL,
    priority           INTEGER NOT NULL DEFAULT 1,
    requested_runtime  TEXT NOT NULL DEFAULT 'auto',
    missed_run_policy  TEXT NOT NULL DEFAULT 'skip' CHECK (missed_run_policy IN ('skip', 'execute_once', 'catch_up')),
    overlap_policy     TEXT NOT NULL DEFAULT 'allow' CHECK (overlap_policy IN ('allow', 'skip')),
    paused             BOOLEAN NOT NULL DEFAULT FALSE,
    next_run_at        TIMESTAMPTZ,
    last_run_at        TIMESTAMPTZ,
    created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_schedules_project_id ON schedules (project_id, created_at DESC);
CREATE INDEX idx_schedules_due ON schedules (next_run_at ASC) WHERE paused = FALSE AND next_run_at IS NOT NULL;

CREATE TABLE schedule_runs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    schedule_id     UUID NOT NULL REFERENCES schedules(id) ON DELETE CASCADE,
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    scheduled_for   TIMESTAMPTZ NOT NULL,
    triggered_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    trigger_kind    TEXT NOT NULL DEFAULT 'scheduled' CHECK (trigger_kind IN ('scheduled', 'manual', 'catch_up')),
    status          TEXT NOT NULL DEFAULT 'submitted' CHECK (status IN ('submitted', 'skipped_overlap', 'failed')),
    job_id          UUID REFERENCES jobs(id) ON DELETE SET NULL,
    workflow_run_id UUID,
    error_message   TEXT,
    UNIQUE (schedule_id, scheduled_for)
);

CREATE INDEX idx_schedule_runs_schedule ON schedule_runs (schedule_id, triggered_at DESC);

-- ============================================================
-- 4D & 4E: Durable DAG Workflow Orchestration Engine
-- ============================================================

CREATE TABLE workflows (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    current_version  INTEGER NOT NULL DEFAULT 1,
    max_concurrency  INTEGER NOT NULL DEFAULT 4 CHECK (max_concurrency BETWEEN 1 AND 32),
    created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_workflows_project_id ON workflows (project_id, updated_at DESC);

CREATE TABLE workflow_versions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id UUID NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    definition  JSONB NOT NULL,
    created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workflow_id, version)
);

CREATE TABLE workflow_nodes (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_version_id UUID NOT NULL REFERENCES workflow_versions(id) ON DELETE CASCADE,
    node_key            TEXT NOT NULL,
    node_type           TEXT NOT NULL,
    label               TEXT NOT NULL DEFAULT '',
    config              JSONB NOT NULL DEFAULT '{}'::jsonb,
    position_x          DOUBLE PRECISION NOT NULL DEFAULT 0,
    position_y          DOUBLE PRECISION NOT NULL DEFAULT 0,
    UNIQUE (workflow_version_id, node_key)
);

CREATE TABLE workflow_edges (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_version_id UUID NOT NULL REFERENCES workflow_versions(id) ON DELETE CASCADE,
    source_node_key     TEXT NOT NULL,
    source_port         TEXT NOT NULL DEFAULT 'out',
    target_node_key     TEXT NOT NULL,
    target_port         TEXT NOT NULL DEFAULT 'in',
    condition_branch    TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_workflow_edges_version ON workflow_edges (workflow_version_id);

CREATE TABLE workflow_runs (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id         UUID NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    workflow_version_id UUID NOT NULL REFERENCES workflow_versions(id) ON DELETE RESTRICT,
    project_id          UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    status              TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'cancelled')),
    input_artifact_id   UUID REFERENCES artifacts(id) ON DELETE SET NULL,
    input_params        JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_summary      JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message       TEXT,
    triggered_by        TEXT NOT NULL DEFAULT 'user',
    started_at          TIMESTAMPTZ,
    completed_at        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_workflow_runs_project ON workflow_runs (project_id, created_at DESC);
CREATE INDEX idx_workflow_runs_active ON workflow_runs (status, updated_at ASC) WHERE status IN ('pending', 'running');

CREATE TABLE workflow_node_runs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_run_id    UUID NOT NULL REFERENCES workflow_runs(id) ON DELETE CASCADE,
    node_key           TEXT NOT NULL,
    node_type          TEXT NOT NULL,
    status             TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'ready', 'running', 'succeeded', 'failed', 'skipped', 'cancelled')),
    job_id             UUID REFERENCES jobs(id) ON DELETE SET NULL,
    output_artifact_id UUID REFERENCES artifacts(id) ON DELETE SET NULL,
    output_data        JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message      TEXT,
    delay_until        TIMESTAMPTZ,
    started_at         TIMESTAMPTZ,
    completed_at       TIMESTAMPTZ,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workflow_run_id, node_key)
);

CREATE INDEX idx_workflow_node_runs_run ON workflow_node_runs (workflow_run_id);

-- ============================================================
-- 4G: Signed Webhooks & Delivery History
-- ============================================================

CREATE TABLE webhooks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    url         TEXT NOT NULL,
    secret      TEXT NOT NULL,
    events      TEXT[] NOT NULL DEFAULT ARRAY['job.succeeded', 'job.failed']::TEXT[],
    active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_webhooks_project ON webhooks (project_id, created_at DESC);

CREATE TABLE webhook_deliveries (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    webhook_id      UUID NOT NULL REFERENCES webhooks(id) ON DELETE CASCADE,
    project_id      UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    event_type      TEXT NOT NULL,
    event_id        TEXT NOT NULL,
    payload         JSONB NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'delivered', 'failed', 'retrying')),
    attempt_count   INTEGER NOT NULL DEFAULT 0,
    max_attempts    INTEGER NOT NULL DEFAULT 5,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    response_status INTEGER,
    response_body   TEXT,
    error_message   TEXT,
    delivered_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_webhook_deliveries_due ON webhook_deliveries (next_attempt_at ASC) WHERE status IN ('pending', 'retrying');
CREATE INDEX idx_webhook_deliveries_webhook ON webhook_deliveries (webhook_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS webhook_deliveries;
DROP TABLE IF EXISTS webhooks;
DROP TABLE IF EXISTS workflow_node_runs;
DROP TABLE IF EXISTS workflow_runs;
DROP TABLE IF EXISTS workflow_edges;
DROP TABLE IF EXISTS workflow_nodes;
DROP TABLE IF EXISTS workflow_versions;
DROP TABLE IF EXISTS workflows;
DROP TABLE IF EXISTS schedule_runs;
DROP TABLE IF EXISTS schedules;
ALTER TABLE benchmark_runs DROP COLUMN IF EXISTS project_id;
ALTER TABLE dead_letters DROP COLUMN IF EXISTS project_id;
ALTER TABLE batches DROP COLUMN IF EXISTS project_id;
ALTER TABLE artifacts DROP COLUMN IF EXISTS project_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS project_id;
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS project_members;
DROP TABLE IF EXISTS projects;
DROP TABLE IF EXISTS invitations;
DROP TABLE IF EXISTS organization_members;
DROP TABLE IF EXISTS organizations;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS users;
-- +goose StatementEnd
