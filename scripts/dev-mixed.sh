#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [ ! -f .env ]; then
  bash scripts/setup-env.sh
fi

set -a
source .env
set +a

export PATH="$HOME/.cargo/bin:$PATH"

# Ensure release binaries are built for fair local development & Performance Lab
if [ ! -x workers/rust/target/release/eventforge-rust-worker ]; then
  echo "Building Rust worker release binary..."
  (cd workers/rust && CARGO_BUILD_JOBS=4 cargo build --release)
fi

mkdir -p backend/bin
echo "Building Go backend binaries..."
(cd backend && go build -o bin/api ./cmd/api && go build -o bin/publisher ./cmd/publisher && go build -o bin/worker ./cmd/worker)

if ! command -v tmux >/dev/null 2>&1; then
  echo "tmux is required for make dev-mixed"
  exit 1
fi

tmux kill-session -t eventforge 2>/dev/null || true

tmux new-session -d -s eventforge -n api "cd '$ROOT_DIR' && set -a && source .env && set +a && ./backend/bin/api"
tmux new-window -t eventforge -n publisher "cd '$ROOT_DIR' && set -a && source .env && set +a && ./backend/bin/publisher"
tmux new-window -t eventforge -n go-worker "cd '$ROOT_DIR' && set -a && source .env && set +a && WORKER_ID=go-worker-local-1 WORKER_CONCURRENCY=4 ./backend/bin/worker"
tmux new-window -t eventforge -n rust-worker "cd '$ROOT_DIR' && set -a && source .env && set +a && WORKER_ID=rust-worker-local-1 WORKER_CONCURRENCY=4 RAYON_THREADS=4 ./workers/rust/target/release/eventforge-rust-worker"
tmux new-window -t eventforge -n web "cd '$ROOT_DIR/apps/web' && pnpm dev --host 127.0.0.1 --port 5173"

echo "EventForge mixed polyglot stack started in tmux session 'eventforge':"
echo "  - API:         http://127.0.0.1:${API_PORT:-8080}"
echo "  - Web UI:      http://127.0.0.1:5173"
echo "  - RabbitMQ UI: http://127.0.0.1:${RABBITMQ_MGMT_PORT:-15672}"
echo "  - Workers:     go-worker-local-1 + rust-worker-local-1 (release)"
echo "Attach with: tmux attach -t eventforge"
