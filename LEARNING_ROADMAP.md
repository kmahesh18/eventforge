# EventForge — 15-Day Structured Learning Roadmap

Use this 15-day plan alongside the Interactive Learning Centre (`http://127.0.0.1:5173/learn`) and the 83 codebase-linked modules (`docs/learning/00`–`82`).

| Day | Focus & Modules | Interactive Activity & Hands-On Command |
| :---: | :--- | :--- |
| **Day 1** | Architecture & End-to-End Flow (`00`–`03`) | Open `/learn/architecture` & `/learn/job-lifecycle`; run `make doctor && make dev-mixed && make demo`. |
| **Day 2** | Go HTTP, Chi, Context & Validation (`04`–`08`) | Inspect `backend/internal/httpapi/server.go`; run `cd backend && go test -race ./internal/handlers/...`. |
| **Day 3** | PostgreSQL Schema, Indexes & Locking (`09`–`12`) | Open `/learn/database`; inspect `00001_initial_schema.sql` & `EXPLAIN ANALYZE` in `psql`. |
| **Day 4** | RabbitMQ Queues, Confirms & Prefetch (`13`–`17`) | Open RabbitMQ UI (`:15672`); inspect 12 priority+runtime queues and `backend/internal/queue/rabbitmq.go`. |
| **Day 5** | Transactional Outbox, Leases & Retries (`18`–`25`) | Open `/learn/algorithms` (Backoff + Jitter + Priority); read `backend/internal/worker/publisher.go`. |
| **Day 6** | Rust Fundamentals & Ownership (`26`–`31`) | Follow `RUST_HANDS_ON_LABS.md` Labs 1–5; run `make rust-test`. |
| **Day 7** | Async Tokio, Rayon, Lapin & SQLx (`32`–`36`) | Study `workers/rust/src/runtime/mod.rs` and `handlers/image_ops.rs`. |
| **Day 8** | Polyglot Contracts & Go vs Rust Profiling (`37`–`40`) | Run `make test-contracts && make test-mixed && make benchmark-compare`; read `PERFORMANCE_REPORT.md`. |
| **Day 9** | Auth, Argon2id, CSRF, Multi-Tenancy & RBAC (`41`–`45`) | Read `backend/internal/auth/`; run `go test -v ./internal/auth/...`. |
| **Day 10** | Durable Cron Scheduling & DAG Workflows (`46`–`51`) | Open `/workflows` & `/schedules`; test Kahn cycle detection in `/learn/algorithms`. |
| **Day 11** | Go CLI, Python/TS SDKs & Signed Webhooks (`52`–`58`) | Run `make test-phase4 && make sdk-test`; read `backend/internal/webhooks/service.go`. |
| **Day 12** | Valkey Caching & Distributed Lua Rate Limiting (`59`–`61`) | Run `make cache-up` + `PHASE5_HANDS_ON_LABS.md` Labs 1–6; `make cache-down`. |
| **Day 13** | Apache Kafka KRaft, Consumers & Replay (`62`–`65`) | Run `make kafka-up` + Labs 7–11; `make kafka-down`. |
| **Day 14** | OpenTelemetry, Prometheus, Grafana & Loki (`66`–`70`) | Run `make monitoring-up tracing-up` + Labs 12–17; open Grafana (`:3005`); shut down cleanly. |
| **Day 15** | Kubernetes (`k3d`), Helm, OpenTofu & Local AWS (`71`–`82`) | Review `KUBERNETES_LABS.md` & `AWS_LOCAL_LABS.md`; complete `/learn/quizzes` (100 Qs) & `/learn/interview`. |
