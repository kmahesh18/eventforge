# 37 — Go vs Rust: Honest Architectural Trade-Offs

## Simple Explanation
Neither Go nor Rust is universally "better." EventForge uses **Go for the control plane** (fast builds, ergonomic HTTP/SSE, `sqlc`, simple goroutines) and **Rust for CPU-heavy workers** (zero-GC tail latency, SIMD/LLVM optimization, 2–3× lower memory).

## Real Measured Phase 3 Evidence (`docs/testing/PHASE3_BENCHMARK.md`)
| Workload | Go (1w × 4c) | Rust `--release` (1w × 4c) | Why |
|---|---|---|---|
| `image.resize` (640px) | 49.08 jobs/s (p95 71ms) | **109.40 jobs/s (p95 28ms)** | CPU-bound pixel resampling + zero GC |
| `image.compress` (q=72) | 70.50 jobs/s (p95 71ms) | **88.29 jobs/s (p95 37ms)** | `zune-jpeg` + predictable tail latency |
| `file.checksum` (40 KB) | **148.43 jobs/s** (exec 3.2ms) | 133.87 jobs/s (exec 3.0ms) | Bottlenecked by Postgres/outbox I/O, not CPU! |
| Memory footprint | 159.9 MB (`MemStats.Sys`) | **56.6 MB** (Linux RSS) | Deterministic drop vs GC heap headroom |

## Compile Time & Ergonomics
- Go compiles all 5 backend binaries in ~2 seconds.
- Rust `--release` compiles in ~1m 25s cold (~20s incremental), trading compile time for runtime speed and compile-time safety.

## Interview Questions
1. **How would you justify a polyglot Go + Rust architecture to a skeptical staff engineer?** Keep the control plane in one fast-moving language (Go) and isolate Rust behind a strict language-neutral broker/DB contract (`contracts/`) strictly for measurable CPU-bound workloads where profiling proves the ROI.

## Independent Exercise
Open `http://127.0.0.1:5173/perf-lab`, run a Head-to-Head on `image.resize` and `file.checksum`, export the JSON report, and explain the difference in your own words.
