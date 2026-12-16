# ADR-002: Phase 2 Reliability & Architecture Decisions

**Status**: Accepted  
**Date**: 2026-12-14

This record documents the core engineering trade-offs behind EventForge's Phase 1 & Phase 2 architecture.

1. **Why Go?** — Fast compilation, tiny static binaries (`CGO_ENABLED=0`), native M:N goroutine concurrency for I/O + CPU worker pools, built-in `-race` detector, and zero runtime VM overhead. *Trade-off*: GC pauses under heavy image allocation (addressed in Phase 3 Rust workers).
2. **Why PostgreSQL?** — ACID transactions, `FOR UPDATE SKIP LOCKED`, partial indexes, `JSONB`, `LISTEN/NOTIFY`, and mature MVCC. *Trade-off*: Single primary write throughput ceiling at extreme scale (>50k writes/sec).
3. **Why RabbitMQ?** — Low-latency push delivery, durable queues, publisher confirms, manual acks, prefetch QoS, and DLX routing. *Trade-off*: Not a queryable ledger (hence paired with PostgreSQL).
4. **Why a Transactional Outbox?** — Eliminates dual-write inconsistency between PostgreSQL and RabbitMQ atomically. *Trade-off*: Adds polling latency (~150ms default) and requires idempotent consumers.
5. **Why Manual Acknowledgements?** — Prevents losing in-flight jobs if a worker crashes before committing to PostgreSQL. *Trade-off*: Guarantees at-least-once (not exactly-once) delivery.
6. **Why Leases & Fencing Tokens (`lease_token`, `attempt_generation`)?** — Prevents hung/zombie workers or delayed broker messages from overwriting newer attempts or cancelled jobs. *Trade-off*: Requires periodic lease renewal and a reaper loop.
7. **Why Exponential Backoff?** — Gives struggling downstream dependencies (storage, APIs) progressively more recovery time instead of hammering them at fixed intervals.
8. **Why Full Jitter?** — Spreads simultaneous retries uniformly across `[0, cap]`, eliminating synchronized "thundering herd" retry storms.
9. **Why SSE Instead of WebSockets?** — Job updates are strictly server-to-client; SSE uses standard HTTP, automatic reconnect, and `Last-Event-ID` replay with a seen-seq lookback window for out-of-order commits.
10. **Why Both PostgreSQL `dead_letters` AND RabbitMQ DLX?** — Broker DLQs are transient and hard to filter/search; PostgreSQL `dead_letters` is the authoritative searchable failure ledger with replay lineage (`replayed_from_job_id`).
11. **Why PostgreSQL-Backed Delayed Retries (`retry_wait` + `next_retry_at`)?** — Keeping worker goroutines asleep during 60s retry delays wastes concurrency slots and loses retries on restart. Durable timestamps survive API, worker, scheduler, and broker restarts.
12. **When Would Kafka Be Appropriate?** — When you need high-throughput (>100k msg/s) immutable event replay across multiple independent consumer groups (e.g., analytics + audit + billing). Overkill for Phase 1–2 task queues.
13. **When Would Valkey/Redis Be Appropriate?** — When scaling to multiple API instances needing distributed rate limiting, shared session caches, or cross-node SSE fan-out beyond PostgreSQL `LISTEN/NOTIFY` limits (Phase 7).
14. **Why Introduce Rust Later (Phase 3)?** — Go excels at orchestration, HTTP, and database glue; Rust (`tokio` + `rayon`) eliminates GC pauses and unlocks SIMD-accelerated CPU-bound image/media processing using the exact same JSON wire contract (`schema_version: 2`).
15. **What Would Change in a Real AWS Deployment?** — Replace `storage.LocalStore` with S3 (implementing `storage.Store`), PostgreSQL container with RDS/Aurora, RabbitMQ with Amazon MQ or SQS (implementing `queue.Publisher`/`Consumer`), local token bucket with Valkey/API Gateway, and add IAM + KMS + OpenTelemetry (Phases 8–10).
