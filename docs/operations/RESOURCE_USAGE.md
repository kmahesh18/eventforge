# EventForge — Local Resource Usage & Laptop Profile Budget (16 GB RAM)

All measurements below were collected on the developer's actual Ubuntu 26.04 laptop (16 GB RAM / 14.75 GiB usable, Intel 13th Gen CPU) using `docker stats --no-stream` during live Phase 5 verification.

## Measured Container Memory & CPU

| Service | Profile | Measured RAM (`MemUsage`) | Notes |
| :--- | :--- | ---: | :--- |
| `eventforge-postgres-1` | `core` | ~35–55 MiB | PostgreSQL 17 Alpine |
| `eventforge-rabbitmq-1` | `core` | ~110–150 MiB | RabbitMQ 4 Management |
| `eventforge-valkey-1` | `cache` | **3.8 MiB** | Valkey 8 Alpine (`--maxmemory 128mb`, no persistence) |
| `eventforge-kafka-1` | `streaming` | **383.8 MiB** | Apache Kafka 3.9 KRaft (`-Xmx384m -Xms256m`, no ZooKeeper) |
| `eventforge-prometheus-1` | `monitoring` | **27.3 MiB** | 24h local TSDB retention |
| `eventforge-grafana-1` | `monitoring` | **70.5 MiB** | 5 provisioned JSON dashboards |
| `eventforge-loki-1` | `monitoring` | ~35–50 MiB | Single-binary filesystem TSDB |
| `eventforge-tempo-1` | `tracing` | **21.0 MiB** | Single-binary local block storage |
| `eventforge-otel-collector-1` | `tracing` | **27.0 MiB** | `memory_limiter` capped at 256 MiB |
| `eventforge-aws-local-1` | `aws` | **426.3 MiB** | LocalStack 3.8 (`SERVICES=s3,sqs`) |
| `k3d-eventforge-local-server-0` | `kubernetes` | ~900–1300 MiB | Full K3s control plane + all EventForge pods |

## Recommended Concurrent Profile Combinations

1. **Daily Development (~250 MiB Docker + local Go/Rust/Vite)**
   - `make dev-mixed` (+ optional `make cache-up` for +4 MiB).
2. **Kafka Streaming Lab (~600 MiB Docker)**
   - `core` + `make kafka-up` (stop with `make kafka-down` when done).
3. **Observability Lab (~350 MiB Docker)**
   - `core` + `make monitoring-up tracing-up` (stop with `make tracing-down monitoring-down`).
4. **Local AWS & OpenTofu Lab (~650 MiB Docker)**
   - `core` + `make aws-local-up` (stop with `make aws-local-down`).
5. **Kubernetes & Helm Lab (~1.2 GiB Docker)**
   - Run `make k8s-create && make k8s-deploy` with optional Docker profiles stopped; clean up with `make k8s-delete`.

**Avoid** running `streaming`, `monitoring`, `tracing`, `aws`, and `kubernetes` simultaneously on 16 GB RAM alongside an IDE and browser. Use `make infra-resources` at any time to inspect live container memory.
