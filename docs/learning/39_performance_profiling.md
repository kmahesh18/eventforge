# 39 — Performance Profiling & Honest Benchmarking

## Simple Explanation
Good performance engineering separates **algorithm microbenchmarks** (Criterion), **worker execution time**, and **end-to-end distributed latency** (API + Postgres + Outbox + RabbitMQ + Worker), always using warm-up runs, release binaries, and alternating run order.

## Why It Exists in EventForge
Without separating `exec_p95_ms` from `queue_wait_p95_ms` and `e2e_p95_ms`, you cannot tell whether slowness comes from CPU processing or from outbox polling (`OUTBOX_POLL_INTERVAL=150ms`)!

## Actual EventForge Files
- `workers/rust/benches/handlers_bench.rs` — Criterion microbenchmarks (`rust_sha256_1mb` = 794 µs, `rust_blake3_1mb` = 366 µs, `rust_image_resize` = 11.12 ms).
- `backend/internal/httpapi/benchmarks.go` — Live Performance Lab runner storing real percentiles in `benchmark_runs`.
- `scripts/benchmark-compare.sh` — Alternating Go-first / Rust-first release benchmark script.

## Common Mistakes & Debugging
- Benchmarking `cargo build` (debug) against Go (`go build`) — debug Rust can be 10–30× slower!
- Skipping warm-up runs (cold CPU frequency scaling, cold OS page cache, cold DB connection pools skew results).
- Reporting only averages instead of `p50`, `p95`, and `p99` tail latency.

## Interview Questions
1. **Why did `file.checksum` show `exec_p50_ms = 2ms` but `e2e_p50_ms = 68ms`?** Because the outbox publisher polls PostgreSQL every 150ms (average wait ~75ms) before publishing to RabbitMQ. Lowering `OUTBOX_POLL_INTERVAL` or adding a PostgreSQL `NOTIFY outbox_events` wake-up reduces queue wait dramatically.

## Independent Exercise
Run `cd workers/rust && cargo bench --bench handlers_bench` and compare `rust_blake3_1mb` vs `rust_sha256_1mb`.
