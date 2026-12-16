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

if command -v tmux >/dev/null 2>&1; then
  SESSION="eventforge"
  if tmux has-session -t "$SESSION" 2>/dev/null; then
    echo "tmux session '$SESSION' already running. Attach with: tmux attach -t $SESSION"
    exit 0
  fi

  tmux new-session -d -s "$SESSION" -n "api" "set -a; source '$ROOT_DIR/.env'; set +a; cd '$ROOT_DIR/backend' && go run ./cmd/api"
  tmux new-window -t "$SESSION" -n "publisher" "set -a; source '$ROOT_DIR/.env'; set +a; cd '$ROOT_DIR/backend' && go run ./cmd/publisher"
  tmux new-window -t "$SESSION" -n "worker" "set -a; source '$ROOT_DIR/.env'; set +a; cd '$ROOT_DIR/backend' && go run ./cmd/worker"
  tmux new-window -t "$SESSION" -n "web" "cd '$ROOT_DIR/apps/web' && pnpm dev --host 127.0.0.1 --port ${WEB_PORT:-5173}"

  echo "EventForge local processes started in tmux session '$SESSION':"
  echo "  Web UI:      http://127.0.0.1:${WEB_PORT:-5173}"
  echo "  API:         http://127.0.0.1:${API_PORT:-8080}"
  echo "  RabbitMQ UI: http://127.0.0.1:${RABBITMQ_MGMT_PORT:-15672}"
  echo "  Attach:      tmux attach -t $SESSION"
  echo "  Stop:        tmux kill-session -t $SESSION"
else
  echo "tmux not found; please run api, publisher, worker, and web in separate terminals."
  exit 1
fi
