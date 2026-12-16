#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [ -f .env ]; then
  set -a
  source .env
  set +a
fi

echo "=== EventForge Phase 1 Benchmark (1024x768 PNG image.resize, 30 jobs each) ==="
for w in 1 2 4; do
  echo ""
  echo "--- Running with ${w} worker(s) (concurrency=2 each) ---"
  (cd backend && go run ./cmd/bench -workers "$w" -concurrency 2 -jobs 30 -type image.resize)
done
