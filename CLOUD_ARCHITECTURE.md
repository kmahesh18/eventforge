# EventForge — Cloud Architecture & Local-to-Production Mapping

## How Local Components Map to Cloud Production

| Layer | Local Development (Free) | Production Cloud Equivalent | EventForge Abstraction |
| :--- | :--- | :--- | :--- |
| **Authoritative DB** | PostgreSQL 17 (Docker) | Amazon RDS / Aurora PostgreSQL | `pgxpool` + Goose migrations |
| **Work Broker** | RabbitMQ 4 (default) or Local SQS | Amazon MQ (RabbitMQ) or Amazon SQS + DLQ | `queue.Publisher` / `queue.SQSTransport` |
| **Object Storage** | `.data/artifacts` or Local S3 Emulator | Amazon S3 (private bucket, SSE-KMS) | `storage.Store` (`LocalStore` / `S3Store`) |
| **Cache & Rate Limit** | Valkey 8 (`--profile cache`) | Amazon ElastiCache for Valkey | `cache.Store` + `cache.DistributedLimiter` |
| **Event Streaming** | Apache Kafka KRaft (`--profile streaming`) | Amazon MSK / Confluent Cloud | `streaming.Service` + `kafka_outbox_events` |
| **Observability** | Prometheus + Grafana + Loki + Tempo | Managed Prometheus/Grafana + X-Ray/Tempo | `/metrics` + OTLP W3C `TraceContext` |
| **Orchestration** | `k3d` + Helm (`infra/helm/eventforge`) | Amazon EKS / GKE | Helm chart + HPA + Probes |
| **IaC** | OpenTofu (`infra/opentofu/environments/local`) | OpenTofu with remote S3 state + locking | Modular `storage` + `messaging` modules |

## Key Distributed Systems Trade-Offs
- **RabbitMQ vs SQS**: RabbitMQ supports 12 priority+runtime routing queues and instant push delivery with prefetch; SQS uses pull-based long polling, visibility timeouts, and has no native multi-lane priority queue (priority must be emulated with separate queues or polling weights). Both preserve EventForge's PostgreSQL fencing tokens and at-least-once semantics.
- **Local Single-Broker Limitations**: Local Kafka (`replication-factor=1`), single-node `k3d`, and local Valkey do NOT provide multi-AZ fault tolerance or replicated high availability.
