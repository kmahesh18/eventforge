# EventForge — k6 Local Load Test Report

- **Tool**: `k6 v0.56.0` (`.bin/k6`)
- **Target**: Isolated localhost EventForge API (`http://127.0.0.1:8080`)
- **Scenarios**:
  1. `benchmarks/k6/health.js` — 20s staged ramp (5 → 15 → 0 VUs) across `/healthz`, `/api/v1/statistics`, `/api/v1/job-types`.
  2. `benchmarks/k6/api_workload.js` — Authenticated job submission, job polling, and `/api/v1/infrastructure/status` workload (configurable via `API_KEY`, `ARTIFACT_ID`, `RUNTIME`).

## Verified Run (`benchmarks/k6/health.js`)
| Metric | Measured Value | Threshold | Status |
| :--- | ---: | :--- | :---: |
| Total HTTP Requests | `2,184` (`108.58/s`) | — | PASS |
| Failed Requests | `0.00%` (`0/2,184`) | `< 1%` | PASS |
| Median Latency (`med`) | `0.39 ms` | — | PASS |
| p90 Latency | `3.52 ms` | — | PASS |
| p95 Latency | `3.79 ms` | `< 250 ms` | PASS |
| Max Latency | `19.08 ms` | — | PASS |

## Stop Conditions
Halt local load tests immediately if host free RAM drops below `1.5 GB`, free disk drops below `10 GB`, or `http_req_failed` exceeds `5%`.
