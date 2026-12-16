# 66 — Observability Fundamentals (Metrics, Logs & Traces)

## What Problem It Solves
When a job takes 12 seconds instead of 80ms across Go API, PostgreSQL, RabbitMQ, and a Rust worker, guessing is slow. Observability gives you three complementary lenses:
- **Metrics** (Prometheus): Cheap, aggregated numbers over time ("p95 execution latency jumped at 14:20").
- **Traces** (OpenTelemetry + Tempo): Request-scoped timelines across services ("this specific job waited 11.8s in RabbitMQ before Rust claimed it").
- **Logs** (Structured JSON + Loki): Detailed discrete events correlated by `trace_id`.

## Where It Lives
- Metrics: `backend/internal/observability/metrics.go`, `workers/rust/src/telemetry.rs`
- Tracing: `backend/internal/observability/tracing.go`
- Stack config: `infra/observability/`

## Inspect & Experiment
```bash
make monitoring-up tracing-up
curl -sf http://127.0.0.1:8080/api/v1/infrastructure/status | jq .
```

## Interview Question
When should you use a Prometheus metric vs a distributed trace span vs a structured log line?
