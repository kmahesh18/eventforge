# EventForge — Technology Cheatsheet

| Technology | Role in EventForge | Key File(s) | Quick Command |
| :--- | :--- | :--- | :--- |
| **Go + Chi** | REST/SSE API, Outbox Publisher, Go Workers, CLI | `backend/internal/httpapi/server.go` | `cd backend && go test -race ./...` |
| **PostgreSQL 17** | Authoritative state, leases, outbox, workflows, schedules | `backend/db/migrations/` | `make migrate` |
| **RabbitMQ 4** | Primary work broker (12 priority+runtime lanes, DLX) | `backend/internal/queue/rabbitmq.go` | `http://127.0.0.1:15672` |
| **Rust (Tokio + Rayon)** | Polyglot CPU-intensive worker (images, BLAKE3, datasets) | `workers/rust/src/runtime/mod.rs` | `make rust-test && make rust-build` |
| **React 19 + Vite + React Flow** | Editorial UI, DAG Builder, Interactive Learning Centre | `apps/web/src/pages/` | `cd apps/web && pnpm test && pnpm build` |
| **Valkey 8** | Optional cache-aside + atomic Lua distributed rate limit | `backend/internal/cache/` | `make cache-up` |
| **Apache Kafka 3.9 (KRaft)** | Optional replayable analytics streaming (2 consumer groups) | `backend/internal/streaming/kafka.go` | `make kafka-up` |
| **OTEL + Prometheus + Grafana** | W3C traces, low-cardinality `/metrics`, 5 dashboards, Loki, Tempo | `infra/observability/` | `make monitoring-up tracing-up` |
| **k3d + Helm** | Isolated local Kubernetes + versioned chart packaging | `infra/helm/eventforge/` | `make k8s-create && make k8s-deploy` |
| **OpenTofu + LocalStack** | Declarative IaC + local S3 & SQS emulation (dummy creds) | `infra/opentofu/environments/local/` | `make aws-local-up && make tofu-plan` |
| **k6** | Reproducible local HTTP load testing | `benchmarks/k6/` | `.bin/k6 run benchmarks/k6/health.js` |
