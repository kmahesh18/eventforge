# ADR-001: Phase 1 Technology & Architecture Decisions

**Status**: Accepted  
**Date**: 2026-12-14

## Decisions

1. **PostgreSQL as Authoritative State + RabbitMQ as Transport**
   - *Context*: Message brokers excel at low-latency work distribution and backpressure, but are poor databases for rich querying, pagination, idempotency, and audit timelines.
   - *Decision*: Store all authoritative job, attempt, event, worker, and artifact state in PostgreSQL 17; use RabbitMQ 4 exclusively as the durable delivery queue.
   - *Consequence*: Requires a Transactional Outbox (`outbox_events`) to eliminate dual-write inconsistencies, which we implement cleanly with `FOR UPDATE SKIP LOCKED`.

2. **`pgx/v5` + `sqlc` + Embedded `goose/v3` (No Heavy ORM)**
   - *Decision*: Write explicit SQL queries compiled into type-safe Go via `sqlc`, using `pgxpool` directly and Goose SQL migrations embedded in the binary.
   - *Consequence*: Full visibility into SQL query plans, partial indexes, and transaction boundaries — ideal for both performance and learning PostgreSQL internals.

3. **Server-Sent Events (SSE) over PostgreSQL `LISTEN/NOTIFY`**
   - *Decision*: Use unidirectional SSE (`/api/v1/events/stream`) instead of WebSockets. A PostgreSQL trigger on `job_events` executes `pg_notify`, waking the API's SSE hub across independent OS processes without needing Redis/Valkey in Phase 1.
   - *Consequence*: Standard HTTP/1.1 & HTTP/2 compatibility, automatic browser reconnection, and exact missed-event replay via monotonic `job_events.seq` (`Last-Event-ID`).

4. **Language-Neutral JSON Queue Wire Contract (`schema_version: 1`)**
   - *Decision*: Publish compact JSON payloads (`schema_version`, `job_id`, `job_type`, `outbox_id`, `enqueued_at`) to RabbitMQ rather than Go-specific `gob` encoding.
   - *Consequence*: Phase 3 Rust workers (`tokio` + `rayon` + `lapin`) can consume the exact same queue with zero protocol changes.

5. **Self-Hosted Editorial Typography & Custom CSS Tokens**
   - *Decision*: Bundle `@fontsource/instrument-serif`, `@fontsource-variable/geist`, and `@fontsource-variable/geist-mono` locally with custom warm-paper CSS variables (`#F7F5EF`, `#EA572C`, `#455B42`).
   - *Consequence*: Works 100% offline with zero external CDN requests and establishes an original visual identity.
