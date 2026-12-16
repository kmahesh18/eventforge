# EventForge Roadmap (Consolidated 6-Phase Plan)

## Phase 1 — Core Distributed Background Job Platform (Complete)
- Go modular monorepo (`api`, `publisher`, `worker`, `migrate`, `bench`)
- PostgreSQL 17 schema with Goose migrations & `sqlc`
- Transactional Outbox (`FOR UPDATE SKIP LOCKED`) + RabbitMQ publisher confirms
- Fenced lease claiming, duplicate delivery handling, cancellation, retry, abandoned-lease recovery
- Handlers: `image.resize`, `image.convert`, `file.checksum`
- Real-time SSE (`LISTEN/NOTIFY`), editorial React 19 UI, curriculum `00`–`15`

## Phase 2 — Reliability Engineering, Priority Queues & Batch Execution (Complete)
- Exponential backoff with full jitter, durable PostgreSQL retry scheduling
- Dead-letter ledger & replay lineage, 4-lane priority queues, token-bucket rate limiting
- Execution timeouts, batch processing with streamed ZIP downloads
- Handlers: `image.compress`, `csv.analyze`, `archive.zip`, curriculum `16`–`25`

## Phase 3 — Rust Workers & Polyglot Performance Engineering (Complete)
- Rust worker runtime (`tokio` + bounded `rayon` + `lapin` + `sqlx`)
- Shared language-neutral contracts (`contracts/`), 12-queue runtime-aware routing (`auto`, `go`, `rust`)
- Handlers: `file.blake3`, `image.thumbnail`, `image.transform`, `dataset.inspect`
- Performance Lab (`/perf-lab`), Dataset Inspection (`/datasets`), Go vs Rust release benchmarks, curriculum `26`–`40`

## Phase 4 — Developer Platform: Auth, Multi-Tenancy, Scheduling, Workflows, CLI, SDKs & Webhooks (In Progress)
- **4A**: Local authentication (Argon2id, HTTP-only session cookies, CSRF, session management), organizations & multi-tenant projects
- **4B**: Role-based access control (`owner`, `admin`, `developer`, `viewer`), scoped API keys, append-only audit logs
- **4C**: Durable cron, interval & one-time scheduling with timezone (`Asia/Kolkata`), missed-run & overlap policies
- **4D**: Durable DAG workflow execution engine (cycle detection, topological sort, fan-out/fan-in, conditional branching, versioning, restart recovery)
- **4E**: Visual React Flow workflow builder with live execution states & 5 working templates
- **4F**: Go CLI (`cli/`), Python SDK (`sdks/python/`), TypeScript SDK (`sdks/typescript/`)
- **4G**: Signed HMAC-SHA256 webhooks with SSRF protection, delivery history & retries
- **4H**: Consolidated navigation, developer quickstart, full Docker & browser verification, curriculum `41`–`58`

## Phase 5 — Distributed Infrastructure, Observability & Cloud-Native Deployment (Planned)
- Valkey caching & distributed rate limiting, Kafka event streaming
- OpenTelemetry distributed tracing, Prometheus metrics & Grafana dashboards
- Kubernetes (`k3d`), Helm charts, OpenTofu IaC, and local AWS-compatible S3/SQS adapters

## Phase 6 — Performance Engineering, Security Review, CI/CD & Open-Source Release (Planned)
- Sustained load testing, chaos engineering, pprof/flamegraph profiling
- Comprehensive security audit, GitHub Actions CI/CD, packaging & final release documentation
