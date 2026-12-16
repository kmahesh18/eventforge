#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$ROOT_DIR/.env"

if [ -f "$ENV_FILE" ]; then
  echo ".env already exists at $ENV_FILE (preserving existing credentials)."
  exit 0
fi

gen_secret() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 16
  else
    head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n'
  fi
}

PG_PASS="$(gen_secret)"
RMQ_PASS="$(gen_secret)"

cat > "$ENV_FILE" <<EOF
# Auto-generated local development credentials (never commit .env)
POSTGRES_USER=eventforge
POSTGRES_PASSWORD=${PG_PASS}
POSTGRES_DB=eventforge
POSTGRES_PORT=5432

RABBITMQ_USER=eventforge
RABBITMQ_PASSWORD=${RMQ_PASS}
RABBITMQ_PORT=5672
RABBITMQ_MGMT_PORT=15672
RABBITMQ_QUEUE_NAME=eventforge.jobs
RABBITMQ_EXCHANGE_NAME=eventforge.exchange

DATABASE_URL=postgres://eventforge:${PG_PASS}@127.0.0.1:5432/eventforge?sslmode=disable
RABBITMQ_URL=amqp://eventforge:${RMQ_PASS}@127.0.0.1:5672/
RABBITMQ_MGMT_URL=http://eventforge:${RMQ_PASS}@127.0.0.1:15672

API_HOST=127.0.0.1
API_PORT=8080
CORS_ALLOWED_ORIGINS=http://127.0.0.1:5173,http://localhost:5173,http://127.0.0.1:3000,http://localhost:3000
MAX_UPLOAD_BYTES=26214400
MAX_IMAGE_PIXELS=40000000
MAX_IMAGE_DIMENSION=10000
ARTIFACT_RETENTION_HOURS=168

STORAGE_DIR=${ROOT_DIR}/.data/artifacts

OUTBOX_POLL_INTERVAL=150ms
OUTBOX_BATCH_SIZE=50

WORKER_ID=worker-local-1
WORKER_CONCURRENCY=4
WORKER_PREFETCH=4
WORKER_LEASE_DURATION=60s
WORKER_HEARTBEAT_INTERVAL=5s
WORKER_REAPER_INTERVAL=10s

WEB_PORT=5173
VITE_API_BASE_URL=http://127.0.0.1:8080

LOG_LEVEL=info
LOG_FORMAT=text
EOF

chmod 600 "$ENV_FILE"
mkdir -p "$ROOT_DIR/.data/artifacts"
echo "Generated $ENV_FILE with fresh local credentials and created .data/artifacts."
