# 82 — Cloud Architecture and Distributed System Trade-Offs

## Core Design Principles Demonstrated Across EventForge Phases 1–5
1. **Single Authoritative Source of Truth**: PostgreSQL owns job state, leases, schedules, DAGs, and tenant boundaries; RabbitMQ, SQS, Valkey, and Kafka are replaceable delivery/acceleration layers.
2. **Graceful Degradation by Default**: Disabling Valkey falls back to PostgreSQL + local rate limiting; Kafka downtime buffers safely in `kafka_outbox_events`; OTEL downtime keeps generating W3C Trace IDs with zero failures.
3. **Polyglot Where It Counts**: Go handles HTTP, orchestration, outbox, and SDK/CLI ergonomics; Rust (Tokio + Rayon) handles CPU-intensive image/hash/dataset workloads with predictable peak RSS.
4. **Defense in Depth**: Argon2id + HttpOnly cookies + CSRF + RBAC + scoped API keys + SSRF egress blocking + low-cardinality Prometheus metrics.

## Interview Question
Walk through the complete lifecycle of a job from browser upload to Rust execution, S3 storage, Kafka analytics, and Grafana Tempo trace inspection — and explain what happens if any single component restarts mid-flight.
