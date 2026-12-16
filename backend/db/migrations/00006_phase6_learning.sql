-- +goose Up
-- +goose StatementBegin

-- Personal Interactive Learning Centre progress per authenticated user.
-- Stores completed module IDs, bookmarked modules, personal notes, quiz scores,
-- and incorrect-answer revision queue without collecting unnecessary PII.
CREATE TABLE IF NOT EXISTS learning_progress (
    user_id            UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    completed_modules  JSONB NOT NULL DEFAULT '[]'::jsonb,
    bookmarked_modules JSONB NOT NULL DEFAULT '[]'::jsonb,
    current_module     TEXT NOT NULL DEFAULT '00',
    notes              JSONB NOT NULL DEFAULT '{}'::jsonb,
    quiz_results       JSONB NOT NULL DEFAULT '{}'::jsonb,
    revision_queue     JSONB NOT NULL DEFAULT '[]'::jsonb,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Outbox wake-up trigger: notifies listeners immediately on new outbox_events inserts
-- while durable polling remains as a guaranteed fallback.
CREATE OR REPLACE FUNCTION notify_outbox_wakeup() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('eventforge_outbox_wakeup', NEW.id::text);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_outbox_wakeup ON outbox_events;
CREATE TRIGGER trg_outbox_wakeup
    AFTER INSERT ON outbox_events
    FOR EACH ROW EXECUTE FUNCTION notify_outbox_wakeup();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS trg_outbox_wakeup ON outbox_events;
DROP FUNCTION IF EXISTS notify_outbox_wakeup();
DROP TABLE IF EXISTS learning_progress;
-- +goose StatementEnd
