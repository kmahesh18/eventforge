# EventForge — System Design & Scaling Evolution

> **Clarity Note**: Section 1 describes what is **implemented and verified today**; Sections 2–4 describe **proposed production scaling designs** for higher scale.

## 1. Current Local Implementation (Single Machine, ~25–85 jobs/sec)
- Single PostgreSQL 17 node (`jobs`, `outbox_events` + `LISTEN/NOTIFY`, `job_events`, `workflows`, `schedules`, `kafka_outbox_events`).
- Single RabbitMQ 4 broker with 12 runtime+priority queues + DLX.
- Local Go API, Outbox Publisher, Go Workers, Rust (`Tokio` + `Rayon`) Workers, and pluggable local/S3 storage.

## 2. Scaling to 100 Jobs/Sec (Small Production Cluster — Proposed)
- **API**: 2–3 stateless replicas behind an HTTPS ALB/Nginx with Valkey distributed Lua rate limiting (`backend/internal/cache/ratelimit.go`).
- **Storage**: Switch `STORAGE_PROVIDER=s3` to Amazon S3 / MinIO with private buckets and lifecycle expiration rules.
- **Database**: Managed PostgreSQL (RDS Multi-AZ) + PgBouncer transaction pooling.
- **Workers**: 4–8 Kubernetes pods (`go-worker` + `rust-worker`) with HPA on queue depth / CPU.

## 3. Scaling to 1,000 Jobs/Sec (Growth SaaS — Proposed)
- **PostgreSQL Partitioning**: Range-partition `jobs`, `job_events`, and `execution_analytics` by `created_at` (monthly/weekly) so indexes stay hot in RAM and old partitions drop instantaneously.
- **Read/Write Split**: Route `GET /jobs`, `GET /statistics`, and analytics queries to PostgreSQL read replicas + Valkey cache-aside.
- **Broker HA**: 3-node RabbitMQ Quorum Queue cluster (or Amazon SQS + dedicated priority queues) + 3-node Kafka cluster (`replication-factor=3`, `min.insync.replicas=2`).
- **Pre-Signed Direct Uploads**: Issue short-lived S3 pre-signed PUT/GET URLs so multi-MB media bytes bypass API pods completely.

## 4. Scaling to 10,000 Jobs/Sec & Multi-Region (Enterprise — Proposed)
- **Tenant Sharding / Cellular Architecture**: Shard PostgreSQL + Broker cells by `organization_id` hash so noisy neighbors never affect other cells.
- **Dedicated Control Plane vs Data Plane**: Regional worker pools pull from regional S3/SQS/RabbitMQ while global control plane routes tenants to their home region.
- **Cost Optimization**: Run Rust workers on Spot/Preemptible ARM64 nodes—EventForge's fenced leases and at-least-once recovery handle sudden Spot preemption gracefully!
