# 14 — Performance Testing & Interpreting Benchmarks

## The Problem Being Solved
"It feels fast" is not engineering. To know whether adding workers, tuning prefetch, or rewriting a worker in Rust actually helps, you need controlled, reproducible measurements that separate **acceptance** from **completion**.

## Key Metrics Measured in `backend/cmd/bench/main.go`
1. **Acceptance Throughput (`accept_throughput_ps`) & Submit Latency (`submit_p50_ms`, `submit_p95_ms`)**: How fast the API/PostgreSQL outbox accepts jobs (`HTTP 202`).
2. **Queue Wait Time (`queue_wait_p50_ms`, `queue_wait_p95_ms`)**: Time from `created_at` to `started_at`. Climbs when workers are saturated!
3. **Execution Duration (`exec_p50_ms`, `exec_p95_ms`)**: Pure handler runtime (`completed_at - started_at`).
4. **End-to-End Latency (`e2e_p50_ms`, `e2e_p95_ms`)**: Total wall-clock time from submission to `succeeded`.
5. **Completion Throughput (`complete_jobs_per_s`)**: Actual finished jobs per second.

## Reading Our Real Phase 1 Baseline (`docs/testing/PHASE1_BENCHMARK.md`)
On 30 `1024x768` PNG `image.resize` jobs:
- **1 worker (2 slots)**: `32.74 jobs/s` | Queue wait p95: `750 ms` | E2E p95: `794 ms`
- **2 workers (4 slots)**: `44.84 jobs/s` | Queue wait p95: `440 ms` | E2E p95: `509 ms`
- **4 workers (8 slots)**: `76.61 jobs/s` | Queue wait p95: `236 ms` | E2E p95: `300 ms`

Notice two crucial lessons:
- **Why p95 matters more than average**: Averages hide tail latency spikes caused by queuing or GC pauses.
- **Diminishing returns beyond CPU saturation**: Moving from 2 -> 8 slots raised `exec_p50` slightly (`50ms -> 71ms`) due to CPU cache & Go GC contention, while slashing queue wait by 68%!

## Practical Experiment
Run a benchmark for `file.checksum` vs `image.resize`:
```bash
set -a && source .env && set +a
cd backend && go run ./cmd/bench -workers 2 -concurrency 4 -jobs 50 -type file.checksum
```
Compare `exec_p50_ms` between I/O-bound `file.checksum` and CPU-bound `image.resize`.

## Interview Question
**Q: Why must you separate API acceptance throughput from worker completion throughput in an async system?**  
**A:** Because an API backed by a queue can accept 300+ jobs/sec even if workers only complete 30 jobs/sec. Measuring only HTTP `202` latency hides unbounded queue buildup!

## Exercise
Run `cmd/bench` with `-workers 1 -concurrency 1`, `-concurrency 4`, and `-concurrency 16` on `image.resize`. At what concurrency does `exec_p95_ms` start degrading due to CPU oversubscription?
