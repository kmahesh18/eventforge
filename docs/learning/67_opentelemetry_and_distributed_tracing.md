# 67 — OpenTelemetry and Distributed Tracing Across Go & Rust

## What Problem It Solves
HTTP requests end in milliseconds when `POST /api/v1/jobs` returns `202 Accepted`, but the real work happens asynchronously in RabbitMQ and a Rust worker. Without context propagation, the two halves are disconnected.

## How It Works Internally
- **W3C `traceparent`**: `00-<32-hex-trace-id>-<16-hex-span-id>-<flags>`.
- `observability.HTTPTracingMiddleware` starts a root span in Go API, echoes `X-Trace-ID`, and persists `jobs.trace_id`.
- `queue.JobMessage` carries optional `traceparent`, decoded in Rust by `JobMessage::trace_id()` (`workers/rust/src/contracts/mod.rs`).
- When `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318` is set, spans batch-export over OTLP/HTTP to the OpenTelemetry Collector -> Grafana Tempo. When unset, EventForge still generates trace IDs with zero network overhead.

## Where It Lives
- Go OTEL: `backend/internal/observability/tracing.go`
- Rust contract: `workers/rust/src/contracts/mod.rs` (`traceparent`, `trace_id()`)
- Collector & Tempo: `infra/observability/otel-collector.yaml`, `infra/observability/tempo.yaml`

## Interview Question
How does W3C `TraceContext` propagate across asynchronous message queues like RabbitMQ?
