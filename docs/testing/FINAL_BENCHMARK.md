# EventForge — Final Benchmark Summary

See `PERFORMANCE_REPORT.md` for full methodology and `docs/testing/PHASE3_BENCHMARK.md` for per-operation Go vs Rust release comparisons.

## Reproducible Commands
```bash
make benchmark          # Phase 1 Go worker scaling (1, 2, 4 workers)
make benchmark-compare  # Alternating Go vs Rust release comparison
.bin/k6 run benchmarks/k6/health.js
```

## Key Findings
- **API Read/Health Throughput**: `108.58 req/s` at 15 VUs, `0.39 ms` median, `3.79 ms` p95, `0.00%` error rate.
- **Peak Worker Memory (`/proc/<pid>/status` VmHWM)**: Rust `57.3 MB` vs Go `148.3 MB` under identical image resize workloads.
- **Outbox Dispatch Latency**: Reduced from `0–150 ms` polling wait to `< 2 ms` via PostgreSQL `LISTEN/NOTIFY` while preserving durable `FOR UPDATE SKIP LOCKED` polling fallback.
