# 68 — Prometheus Metrics, Cardinality, and PromQL

## What Problem It Solves
You need real-time throughput, error rates, p95 latency, queue backlog, and worker health without overwhelming your monitoring storage.

## How It Works Internally
Prometheus scrapes `/metrics` every 10s from API (`8080`), Publisher (`9101`), Go Worker (`9102`), and Rust Worker (`9103`).
- **Counters**: Monotonically increasing (`eventforge_jobs_submitted_total`, `eventforge_http_requests_total`) — always query with `rate(...)`.
- **Gauges**: Point-in-time values (`eventforge_workers_online`, `eventforge_queue_backlog`, `process_resident_memory_bytes`).
- **Histograms**: Bucketed latencies (`eventforge_job_execution_duration_seconds`) — query with `histogram_quantile(0.95, sum(rate(..._bucket[5m])) by (le))`.
- **Cardinality Rule**: NEVER put `job_id`, `user_id`, `api_key`, or `trace_id` in Prometheus labels — unbounded series explode Prometheus RAM!

## Where It Lives
- Go metrics: `backend/internal/observability/metrics.go`
- Rust metrics: `workers/rust/src/telemetry.rs`
- Scrape & Alerts: `infra/observability/prometheus.yml`, `infra/observability/alert_rules.yml`

## Inspect & Experiment
```bash
curl -sf http://127.0.0.1:8080/metrics | grep '^eventforge_'
curl -sf http://127.0.0.1:9103/metrics
```

## Interview Question
Why does adding `user_id` as a Prometheus label cause memory exhaustion in Prometheus TSDB?
