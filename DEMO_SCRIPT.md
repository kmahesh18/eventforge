# EventForge — Live Demo Scripts (2-Min, 5-Min & 10-Min)

## 2-Minute Demo (Product & Polyglot Speed)
1. Open `http://127.0.0.1:5173` (Landing Page) → click **Run Demo Job** and watch live SSE progression.
2. Open **Jobs → Playground** (`/playground`), drag a PNG image, select **Rust** runtime, submit `image.resize`, and download the resized result.
3. Open **Developers → Infrastructure** (`/infrastructure`) to show live PostgreSQL, RabbitMQ, Go worker, and Rust worker health + Architecture Map.

## 5-Minute Demo (Workflows, CLI & Learning Centre)
1. Complete the 2-minute demo above.
2. Open **Workflows** (`/workflows`), load the **Asset Generation Pipeline** template (Upload → Parallel Rust Resize + Thumbnail → Join → Go ZIP), save version, and click **Run**.
3. Run `make test-phase4` in terminal to show Go CLI, Python SDK, TypeScript SDK, and Parallel Polyglot DAG executing end-to-end.
4. Open **Developers → Learning Centre** (`/learn`) and step through `/learn/job-lifecycle` and `/learn/algorithms`.

## 10-Minute Technical Deep-Dive (Reliability & Cloud-Native)
1. Complete the 5-minute demo.
2. Show `backend/internal/worker/publisher.go` (`LISTEN/NOTIFY` + `FOR UPDATE SKIP LOCKED`) and `workers/rust/src/database/mod.rs` (fenced lease SQL).
3. Run `make infra-test` to demonstrate Valkey 2-replica Lua rate limiting, Kafka KRaft idempotent replay, Prometheus/Grafana/Loki/Tempo health, and OpenTofu + Local S3/SQS.
4. Highlight `PERFORMANCE_REPORT.md` (honest Linux `/proc/<pid>/status` RSS comparison + k6 `108.58 req/s`, `3.79 ms` p95).
