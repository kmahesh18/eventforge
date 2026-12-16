# EventForge — Resume Bullet Variants (100% Verified Facts Only)

## Variant 1 — Backend Software Development Engineer (SDE)
**EventForge — Polyglot Distributed Background Job & DAG Workflow Platform** *(Go, Rust, PostgreSQL, RabbitMQ, React, TypeScript)*
- Engineered an authoritative PostgreSQL-backed distributed job engine using the transactional outbox pattern (with `LISTEN/NOTIFY` wake-up + `FOR UPDATE SKIP LOCKED` fallback), RabbitMQ publisher confirms, fenced worker leases, exponential backoff with full jitter, and dead-letter replay lineage.
- Built a versioned DAG workflow orchestrator using Kahn's topological sort and cycle detection with parallel fan-out/fan-in (`control.join`), safe constrained branching, timezone-aware cron scheduling (`UNIQUE(schedule_id, scheduled_for)`), multi-tenant Argon2id/RBAC auth, scoped API keys, and HMAC-SHA256 SSRF-hardened webhooks.
- Authored a Go Cobra CLI and installable Python and TypeScript SDKs; verified `108.58 req/s` (`0.39 ms` median, `3.79 ms` p95, `0%` errors) under local `k6` load testing and 13 Go race-detected test packages.

## Variant 2 — Cloud & DevOps Engineer
**EventForge — Cloud-Native Distributed Execution & Observability Platform** *(Docker, Kubernetes/k3d, Helm, OpenTofu, Prometheus, Grafana, OpenTelemetry, Valkey, Kafka)*
- Designed modular, resource-bounded Docker Compose profiles (`core`, `cache`, `streaming`, `monitoring`, `tracing`, `aws`) and a lint-verified Helm chart deployed to isolated local `k3d` clusters with readiness/liveness probes, PVC storage, rolling upgrades, worker scaling, and pod self-healing.
- Implemented W3C `TraceContext` propagation across Go API, RabbitMQ, and Rust workers into OpenTelemetry Collector/Tempo, low-cardinality Prometheus `/metrics`, 5 auto-provisioned Grafana dashboards, Loki logging, and 6 reliability alert rules.
- Provisioned local AWS-compatible S3 and SQS resources declaratively via modular OpenTofu configurations with cloud-fallback safety guards, and built pluggable S3 storage (`STORAGE_PROVIDER=s3`) and SQS transport (`QUEUE_PROVIDER=sqs`) adapters tested against LocalStack.

## Variant 3 — Systems Engineering
**EventForge — Polyglot Go & Rust Distributed Worker Runtime** *(Rust, Tokio, Rayon, SQLx, Lapin, Go, PostgreSQL)*
- Built a release-optimized Rust worker runtime separating asynchronous I/O (`Tokio`, `Lapin`, `SQLx`) from a bounded `Rayon` CPU thread pool for image processing, streamed BLAKE3/SHA-256 hashing, and bounded-memory dataset inspection, sharing a versioned JSON wire contract (`contracts/`) validated by both Go and Rust test suites.
- Implemented identical PostgreSQL fenced-lease completion SQL (`status = 'running' AND lease_token = $2`), attempt-generation guards, and orphaned artifact cleanup across Go and Rust runtimes.
- Conducted apples-to-apples Linux `/proc/<pid>/status` (`VmRSS`/`VmHWM`) memory profiling, observing `57.3 MB` peak RSS on Rust release workers vs `148.3 MB` on Go workers under equivalent image workloads, while documenting underlying codec differences honestly.
