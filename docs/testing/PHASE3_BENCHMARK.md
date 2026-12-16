# EventForge — Phase 3 Performance Benchmark Report (Go vs Rust)

All measurements below were collected on **2026-12-14** on the local development workstation using **optimized production Go binaries** (`go build`) and **optimized Rust release binaries** (`cargo build --release` with `opt-level=3`, `lto="thin"`). No numbers are simulated or extrapolated.

## Test Hardware & Environment
- **OS**: Ubuntu 26.04.1 LTS (Linux)
- **CPU**: Intel 13th Gen (16 logical CPUs)
- **RAM**: 16 GB (14 GiB usable)
- **Infrastructure**: PostgreSQL 17 & RabbitMQ 4 (Docker Compose, `127.0.0.1`)
- **Worker Configuration**: 1 Go worker (`concurrency=4`) vs 1 Rust release worker (`concurrency=4`, `RAYON_THREADS=4`)
- **Methodology**: 5 warm-up jobs + 40 measured jobs per run, alternating Go-first and Rust-first across operations to reduce cache/thermal bias (`scripts/benchmark-compare.sh`).

---

## Category 1: Algorithm-Level Microbenchmarks (Rust Criterion)
Run via `cargo bench --bench handlers_bench` (release profile, 20 samples):

| Benchmark | Input Fixture | Mean Time | Throughput |
|---|---|---|---|
| `rust_sha256_1mb` | 1 MB binary file (64 KB stream) | **794.48 µs** | ~1.26 GB/s |
| `rust_blake3_1mb` | 1 MB binary file (64 KB stream) | **366.16 µs** | ~2.73 GB/s (**2.17×** vs SHA-256) |
| `rust_image_resize_800x600_to_320` | 800×600 PNG → 320×240 PNG (Catmull-Rom + atomic write) | **11.12 ms** | ~90.0 ops/s (single-thread) |

---

## Category 2 & 3: End-to-End Distributed Execution (Go vs Rust)
Measured through full stack: Go API (`POST /api/v1/benchmarks/run`) → PostgreSQL job + outbox transaction → Outbox Publisher (`150ms` poll) → RabbitMQ direct routing → Worker claim + execute + atomic artifact write + fenced PostgreSQL commit.

Fixture: Generated 960×640 PNG (~40 KB). Each run: `job_count=40`, `warmup_count=5`, `workers=1`, `concurrency=4`.

| Operation | Runtime | Completed | Throughput (jobs/s) | Mean Exec | p50 Exec | p95 Exec | e2e p95 | Ratio |
|---|---|---:|---:|---:|---:|---:|---:|---|
| **`image.resize`** (640px) | Go | 40/40 | 49.08 | 59.38 ms | 58 ms | 71 ms | 705 ms | 1.00× |
| **`image.resize`** (640px) | **Rust** | 40/40 | **109.40** | **22.15 ms** | **20 ms** | **28 ms** | **250 ms** | **2.23× faster** |
| **`image.compress`** (q=72) | Go | 40/40 | 70.50 | 32.50 ms | 27 ms | 71 ms | 436 ms | 1.00× |
| **`image.compress`** (q=72) | **Rust** | 40/40 | **88.29** | **25.45 ms** | **23 ms** | **37 ms** | **318 ms** | **1.25× faster (1.92× lower p95)** |
| **`file.checksum`** (SHA-256) | **Go** | 40/40 | **148.43** | 3.18 ms | 2 ms | 3 ms | 176 ms | 1.11× (I/O-bound) |
| **`file.checksum`** (SHA-256) | Rust | 40/40 | 133.87 | 3.00 ms | 2 ms | 3 ms | 177 ms | 1.00× (I/O-bound) |

### Observed Worker Memory Footprint (Corrected Same-Methodology Linux `/proc/<pid>/status`)
*Methodology correction (Phase 4 Pre-Audit)*: Earlier Phase 3 telemetry reported Go's `runtime.MemStats.Sys` (`159.9 MB`) next to Rust's Linux `/proc/self/statm` RSS (`56.6 MB`), which are not equivalent metrics. Measuring both live processes with the **identical Linux kernel `/proc/<pid>/status` counters** after identical workloads shows:
- **Go worker (`backend/bin/worker`, 190 jobs)**: Peak RSS (`VmHWM`) = **`148.3 MB`**, Idle RSS (`VmRSS`) = **`21.2 MB`** (Go's runtime scavenger returns idle pages to the OS via `MADV_DONTNEED`).
- **Rust worker (`eventforge-rust-worker`, 196+ jobs)**: Peak RSS (`VmHWM`) = **`57.3 MB`** (**2.59× lower peak RSS** under load), Idle RSS (`VmRSS`) = **`49.7 MB`** (glibc allocator retains freed arenas for fast reuse).
- *Note*: Observed speedups on `image.resize` and `image.compress` reflect **both** runtime characteristics (zero-GC deterministic allocation, LLVM vectorization) **and** library/codec differences (`disintegration/imaging` + Go stdlib JPEG/PNG vs Rust `image` + `zune-jpeg`). Do not attribute the full ratio exclusively to language or GC.

---

## Honest Engineering Analysis & Bottlenecks
1. **CPU-bound workloads (`image.resize`, `image.compress`)**: Rust's zero-GC memory model, LLVM auto-vectorization, and `zune-jpeg` / `image` codecs cut mean resize time from `59.38 ms` to `22.15 ms` (**2.23× throughput**) and nearly halved `image.compress` p95 tail latency (`71 ms` → `37 ms`).
2. **Tiny I/O-bound workloads (`file.checksum` on 40 KB)**: Both runtimes execute SHA-256 in `2–3 ms`. Total end-to-end throughput (~134–148 jobs/s) is dominated by PostgreSQL commit latency and the Go Outbox Publisher's `150 ms` polling cadence — proving that rewriting an I/O- or coordination-bound task in Rust yields no speedup until the broker/DB bottleneck is addressed.
3. **Codec Differences**: Go uses `disintegration/imaging` + Go stdlib `image/png` & `image/jpeg`; Rust uses `image 0.25` (`png` + `zune-jpeg`). Output byte sizes differ slightly (`28.5 KB` vs `35.6 KB` for resize) due to different PNG filter/compression defaults, while dimensions and format validity are identical. For SHA-256, outputs are **byte-for-byte identical** (`f05f58fa...`).

## Reproducing These Benchmarks
```bash
make dev-mixed
make benchmark-compare
# Or interactively in the browser: http://127.0.0.1:5173/perf-lab
```
