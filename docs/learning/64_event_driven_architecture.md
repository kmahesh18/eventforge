# 64 — Event-Driven Architecture and Outbox Isolation

## What Problem It Solves
If your API directly calls Kafka during `POST /api/v1/jobs`, a Kafka outage turns an analytics issue into a total job-submission outage (tight temporal coupling).

## How It Works Internally
EventForge writes versioned, secret-free `EventEnvelope` rows into PostgreSQL (`kafka_outbox_events`), completely separate from RabbitMQ's `outbox_events`. The `publisher` process relays pending Kafka rows asynchronously with `FOR UPDATE SKIP LOCKED`. If Kafka is offline, rows safely accumulate and drain automatically when Kafka returns.

## Where It Lives
- Envelope & Relay: `backend/internal/streaming/kafka.go` (`EnqueueEvent`, `RelayOnce`)
- Submission hook: `backend/internal/httpapi/server.go` (`handleCreateJob`)

## Inspect & Experiment
Stop Kafka (`make kafka-down`), submit a job, inspect `SELECT COUNT(*) FROM kafka_outbox_events WHERE published_at IS NULL`, then start Kafka (`make kafka-up`) and watch the backlog drain to 0.

## Interview Question
Why does EventForge keep separate outbox tables for RabbitMQ and Kafka rather than sharing one `published_at` column?
