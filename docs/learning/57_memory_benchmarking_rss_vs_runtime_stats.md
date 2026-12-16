# 57 — Honest Memory Benchmarking: Linux RSS vs Runtime Stats

## Why It Matters
Comparing Go's `runtime.MemStats.Sys` against Rust's `/proc/self/status` `VmRSS` is an apples-to-oranges comparison: `MemStats.Sys` includes virtual memory reservations that the OS has not even backed with physical RAM pages.

## Core Concept
In Consolidated Phase 4's Pre-Phase Audit, we corrected the Phase 3 benchmark methodology to measure both Go and Rust workers using the **exact same Linux kernel metric** (`/proc/<pid>/status`):
- **`VmRSS`** (Resident Set Size): Physical RAM pages currently mapped into the process.
- **`VmHWM`** (High Water Mark): Peak physical RAM usage observed over the process lifetime.

Observed live worker measurements under identical image workloads:
- **Go worker**: `VmHWM = 148.3 MB`, `VmRSS = 21.2 MB` (GC returns unused pages via `madvise`).
- **Rust worker**: `VmHWM = 57.3 MB`, `VmRSS = 49.7 MB` (lower peak spike, no GC).

Equally important: codec implementations (`golang.org/x/image` vs Rust `image` crate) differ in SIMD/algorithmic details, so speed differences must never be attributed solely to "language or GC".

## Where It Lives in EventForge
- Benchmark Report: `docs/testing/PHASE3_BENCHMARK.md`

## Common Mistakes
- Reporting `MemStats.Sys` as "RAM used by Go".
- Comparing a Rust debug build against a Go compiled binary.

## Hands-On Experiment
Inspect both live EventForge workers right now:
```bash
for name in eventforge-worker eventforge-rust-worker; do
  pid=$(pgrep -f "$name" | head -n1)
  echo "=== $name (PID $pid) ==="
  grep -E 'VmRSS|VmHWM' /proc/$pid/status
done
```

## Interview Check
- Why can a Go process have a higher `VmHWM` than a Rust process during bursty image decoding, yet a lower idle `VmRSS` afterward?
