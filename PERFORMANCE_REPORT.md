# EventForge — Performance & Load Test Report

All measurements below were collected on a single local Ubuntu 26.04 laptop (Intel 13th Gen CPU, 16 GB RAM / 14.75 GiB usable, NVMe SSD) using compiled Go binaries and Rust `--release` builds.

## 1. k6 HTTP API Load Test (`benchmarks/k6/health.js`)
- **Command**: `.bin/k6 run benchmarks/k6/health.js`
- **Workload**: 20s ramp up to 15 concurrent virtual users hitting `/healthz`, `/api/v1/statistics`, and `/api/v1/job-types`.
- **Measured Results**:
  - Total requests: **2,184** (`108.58 req/s`)
  - Error rate: **0.00%** (`2184 / 2184` checks passed)
  - Latency: **median `0.39 ms`**, **avg `1.33 ms`**, **p90 `3.52 ms`**, **p95 `3.79 ms`**, **max `19.08 ms`**

## 2. Outbox Dispatch Optimization (Phase 6C)
- **Before (Phases 1–5)**: Outbox publisher polled `outbox_events` every `150 ms` (`avg ~75 ms` idle wake-up latency).
- **After (Phase 6C)**: Added PostgreSQL trigger `trg_outbox_wakeup` (`NOTIFY eventforge_outbox_wakeup`) with `OutboxPublisher.listenOutboxWakeup` waking `ProcessBatch` in `< 2 ms`, while retaining the `150 ms` durable polling ticker as guaranteed crash/disconnect fallback.

## 3. Go vs Rust Worker Memory & Throughput (Honest Methodology)
Measured via identical Linux kernel `/proc/<pid>/status` metrics (never mixing Go `MemStats.Sys` with OS RSS):
- **Go Worker (`backend/bin/worker`)**: `VmHWM = 148.3 MB` peak, `VmRSS = 21.2 MB` idle.
- **Rust Release Worker (`eventforge-rust-worker`)**: `VmHWM = 57.3 MB` peak, `VmRSS = 49.7 MB` steady.
- **Multi-Worker Throughput (Phase 2, 100 resize jobs + 10 warmup)**:
  - 1 Go worker: `26.04 jobs/sec`
  - 2 Go workers: `39.01 jobs/sec`
  - 4 Go workers: `84.98 jobs/sec`
- **Codec Transparency**: Go uses `golang.org/x/image` while Rust uses the `image` crate (`0.25`); speed differences reflect both runtime and underlying codec/SIMD implementations, not garbage collection alone.

## 4. Container Resource Budget (`docker stats --no-stream`)
- Valkey: `3.8 MiB` | Prometheus: `27.3 MiB` | Tempo: `21.0 MiB` | OTEL Collector: `27.0 MiB` | Grafana: `70.5 MiB` | Kafka KRaft: `383.8 MiB` | LocalStack AWS: `426.3 MiB` | Isolated `k3d` (10 pods): `868.1 MiB`.
