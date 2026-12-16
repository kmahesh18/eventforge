# 25 — Performance Engineering: Warm-Ups, Tail Latencies & Scaling

## The Problem Being Solved
Short cold benchmarks (like 30 jobs with no warm-up) mix connection-pool establishment, OS page-cache misses, and Go heap growth into the signal. Real performance engineering isolates steady-state throughput and **tail latency (p95 & p99)**.

## Lessons from Our Phase 2 Benchmark (`docs/testing/PHASE2_BENCHMARK.md`)
Comparing 100 measured `1024x768` PNG `image.resize` jobs (+ 10 warm-up jobs):
- **1 worker (2 slots)**: `26.04 jobs/s` | Queue wait p99: `3,053 ms` | E2E p99: `3,110 ms`
- **2 workers (4 slots)**: `39.01 jobs/s` | Queue wait p99: `1,471 ms` | E2E p99: `1,542 ms`
- **4 workers (8 slots)**: **`84.98 jobs/s`** | Queue wait p99: **`230 ms`** | E2E p99: **`290 ms`**

### Three Rules to Remember
1. **Little's Law in Action**: $L = \lambda W$. When arrival rate ($\lambda \approx 114\text{ req/s}$) exceeds service rate ($26\text{ jobs/s}$), queue depth ($L$) and wait time ($W$) grow linearly with burst size. Matching worker capacity closer to arrival rate collapses p99 wait time by **92.5%**!
2. **Measure Before Optimizing**: Pure Go `image.resize` takes `~69ms` median CPU time per 1024x768 PNG — far more than PostgreSQL (`~6ms` submit) or RabbitMQ (`<1ms`). Optimizing SQL before optimizing image resampling would barely move throughput.
3. **Phase 3 Target**: Replacing the Go image worker with a **Rust + Tokio + Rayon + SIMD** worker consuming the exact same `JobMessage` (`schema_version: 2`) JSON contract directly targets that `69ms` CPU bottleneck!

## Exercise
Run `cd backend && go run ./cmd/bench -workers 4 -concurrency 2 -warmup 10 -jobs 100 -type file.checksum` and compare `complete_jobs_per_s` against `image.resize` (`84.98 jobs/s`). Explain why I/O-bound hashing scales differently from CPU-bound resampling.
