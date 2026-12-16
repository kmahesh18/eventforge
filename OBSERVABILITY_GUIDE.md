# EventForge — Observability Guide (Metrics, Logs & Traces)

## Three Pillars in EventForge

### 1. Prometheus Metrics (`/metrics`)
- **API**: `http://127.0.0.1:8080/metrics`
- **Publisher**: `http://127.0.0.1:9101/metrics`
- **Go Worker**: `http://127.0.0.1:9102/metrics`
- **Rust Worker**: `http://127.0.0.1:9103/metrics`
- **Cardinality Discipline**: Labels are strictly bounded (`method`, `status`, `job_type`, `runtime`, `priority`, `consumer_group`). High-cardinality IDs (`job_id`, `user_id`, `trace_id`, `api_key`) are NEVER placed on Prometheus labels.

### 2. Distributed Tracing (OpenTelemetry + Tempo)
- Go API creates or continues a W3C `TraceContext` span per HTTP request, echoes `X-Trace-ID`, and persists `jobs.trace_id`.
- `JobMessage` carries optional `traceparent` (`00-<trace_id>-<span_id>-<flags>`) so Rust workers (`JobMessage::trace_id()`) correlate execution logs and spans with the exact submission trace.
- Set `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318` and run `make tracing-up` to export spans to the OTEL Collector -> Grafana Tempo (`http://127.0.0.1:3200`).

### 3. Provisioned Grafana Dashboards (`http://127.0.0.1:3005`)
Auto-provisioned from `infra/observability/grafana/dashboards/`:
1. **Platform Overview** (`platform-overview.json`)
2. **Worker Performance — Go vs Rust** (`worker-performance.json`)
3. **Reliability & Recovery** (`reliability.json`)
4. **Infrastructure — PostgreSQL, Valkey, Kafka** (`infrastructure.json`)
5. **Workflow & DAG Execution** (`workflow-performance.json`)

Alert rules live in `infra/observability/alert_rules.yml` (worker outage, backlog > 500, failure rate > 15%, p95 latency > 30s, DB pool > 85%, elevated retries).
