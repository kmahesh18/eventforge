#!/usr/bin/env bash
set -euo pipefail

API_URL="${API_URL:-http://127.0.0.1:8080}"
COUNT="${BENCH_COUNT:-40}"
WARMUP="${BENCH_WARMUP:-5}"

echo "=== EventForge Phase 3 Alternating Go vs Rust Release Benchmark (n=$COUNT, warmup=$WARMUP) ==="

run_one() {
  local op="$1"
  local rt="$2"
  local payload="$3"
  echo "--- Running $op on $rt (n=$COUNT, warmup=$WARMUP) ---"
  curl -sf -X POST "$API_URL/api/v1/benchmarks/run" \
    -H 'Content-Type: application/json' \
    -d "{\"operation\":\"$op\",\"runtime\":\"$rt\",\"job_count\":$COUNT,\"warmup_count\":$WARMUP,\"payload\":$payload}" \
    | jq '{operation, runtime, workers, concurrency, job_count, metrics}'
}

# Alternate Go-first and Rust-first across operations to prevent cache/thermal bias
run_one "file.checksum" "go" '{"algorithm":"sha256"}'
run_one "file.checksum" "rust" '{"algorithm":"sha256"}'

run_one "image.resize" "rust" '{"width":640,"preserve_aspect_ratio":true}'
run_one "image.resize" "go" '{"width":640,"preserve_aspect_ratio":true}'

run_one "image.compress" "go" '{"quality":72}'
run_one "image.compress" "rust" '{"quality":72}'
