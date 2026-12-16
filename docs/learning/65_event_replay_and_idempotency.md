# 65 — Event Replay and Consumer Idempotency

## What Problem It Solves
Kafka guarantees **at-least-once** delivery: if a consumer crashes after updating `project_usage_daily` but before committing its Kafka offset, the same event arrives again. Replaying a topic from offset 0 would double-count every metric unless consumers are idempotent.

## How It Works Internally
Both EventForge Kafka consumers wrap their writes in a single PostgreSQL transaction:
1. `INSERT INTO kafka_processed_events (consumer_group, event_id, ...) ON CONFLICT DO NOTHING`.
2. If `RowsAffected() == 0`, the event was already processed — commit and skip immediately.
3. Otherwise, insert/upsert into `execution_analytics` or `project_usage_daily` and commit.
4. Commit the Kafka offset only after PostgreSQL commits.

## Where It Lives
- Idempotent ledger: `backend/db/migrations/00005_phase5_infrastructure.sql` (`kafka_processed_events`)
- Consumers: `backend/internal/streaming/kafka.go` (`ApplyExecutionAnalytics`, `ApplyProjectUsage`)
- Replay test: `backend/internal/streaming/kafka_test.go`

## Interview Question
Why must the `kafka_processed_events` insert and the `project_usage_daily` upsert occur in the same PostgreSQL transaction?
