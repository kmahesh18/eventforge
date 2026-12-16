# 70 — Loki and Centralized Structured Logging

## What Problem It Solves
When you scale to 4 Go workers, 4 Rust workers, and 2 API replicas, SSHing into each container to `grep` stdout logs doesn't scale.

## How It Works Internally
Unlike Elasticsearch (which indexes full log text and requires gigabytes of RAM), **Grafana Loki** indexes only low-cardinality metadata labels (`service`, `level`, `env`) and compresses raw JSON log chunks on disk — making it ideal for a 16 GB laptop!
EventForge emits structured JSON logs via Go `log/slog` (`LOG_FORMAT=json`) and Rust `tracing-subscriber` `.json()`, including `trace_id`, `worker_id`, and `job_id`.

## Where It Lives
- Loki config: `infra/observability/loki.yaml`
- Go logger: `backend/internal/observability/logger.go`
- Rust logger: `workers/rust/src/telemetry.rs`

## Inspect & Experiment
```bash
make monitoring-up
curl -sf http://127.0.0.1:3100/ready
```

## Interview Question
Why does Loki consume dramatically less RAM and disk than full-text log search engines?
