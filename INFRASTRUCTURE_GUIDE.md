# EventForge — Infrastructure Guide

## Modular Docker Compose Profiles
EventForge separates **required core services** from **optional Phase 5 profiles** so a 16 GB laptop never runs out of memory:

| Profile | Services | Localhost Ports | Start / Stop |
| :--- | :--- | :--- | :--- |
| **core** (default) | PostgreSQL 17, RabbitMQ 4 | `5432`, `5672`, `15672` | `make infra-up` / `make infra-down` |
| **cache** | Valkey 8 | `6379` | `make cache-up` / `make cache-down` |
| **streaming** | Apache Kafka 3.9 (KRaft) | `9092` | `make kafka-up` / `make kafka-down` |
| **monitoring** | Prometheus, Loki, Grafana | `9090`, `3100`, `3005` | `make monitoring-up` / `make monitoring-down` |
| **tracing** | Tempo, OTEL Collector | `3200`, `4317`, `4318` | `make tracing-up` / `make tracing-down` |
| **aws** | Local AWS Emulator (S3 + SQS) | `4566` | `make aws-local-up` / `make aws-local-down` |
| **kubernetes** | Isolated `k3d` (`eventforge-local`) | ClusterIP + port-forward | `make k8s-create` / `make k8s-delete` |

## Safety Invariants
1. **Localhost-only bindings**: Every port binds exclusively to `127.0.0.1`.
2. **Non-destructive shutdown**: Profile `*-down` targets use `docker compose stop <service>` so unrelated services and Docker volumes are preserved.
3. **Graceful degradation**: When Valkey, Kafka, OTEL, or AWS Emulator are stopped, EventForge continues running against PostgreSQL, RabbitMQ, and local disk storage.

## Quick Verification
Run the full sequential verification suite (starts each profile one by one, tests, measures RAM, and stops it cleanly):
```bash
make infra-test
```
