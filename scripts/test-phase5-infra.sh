#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"
set -a && source .env && set +a

echo "=== EventForge Phase 5 Live Infrastructure Verification Suite ==="

# ---------------------------------------------------------------------------
# 1. Valkey Cache + Multi-Replica Distributed Rate Limiting
# ---------------------------------------------------------------------------
echo ""
echo "[1/4] Verifying Valkey (cache-aside, tenant isolation, 2-replica Lua rate limit)..."
docker compose --profile cache up -d valkey
for i in $(seq 1 20); do
  if docker exec eventforge-valkey-1 valkey-cli ping 2>/dev/null | grep -q PONG; then
    break
  fi
  sleep 1
done
(cd backend && VALKEY_ADDR=127.0.0.1:6379 go test -v -count=1 -run TestValkey ./internal/cache/...)
echo "Valkey resource usage:"
docker stats --no-stream --format '  {{.Name}}: CPU={{.CPUPerc}} MEM={{.MemUsage}}' eventforge-valkey-1
docker compose stop valkey >/dev/null

# ---------------------------------------------------------------------------
# 2. Apache Kafka KRaft (Relay + 2 Consumer Groups + Replay)
# ---------------------------------------------------------------------------
echo ""
echo "[2/4] Verifying Apache Kafka KRaft (outbox relay, idempotent consumers, replay)..."
docker compose --profile streaming up -d kafka
for i in $(seq 1 30); do
  if docker exec eventforge-kafka-1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 --list >/dev/null 2>&1; then
    break
  fi
  sleep 2
done
(cd backend && KAFKA_BROKERS=127.0.0.1:9092 go test -v -count=1 -run TestKafka ./internal/streaming/...)
echo "Kafka resource usage:"
docker stats --no-stream --format '  {{.Name}}: CPU={{.CPUPerc}} MEM={{.MemUsage}}' eventforge-kafka-1
docker compose stop kafka >/dev/null

# ---------------------------------------------------------------------------
# 3. Observability Stack (Prometheus, Grafana, Loki, Tempo, OTEL Collector)
# ---------------------------------------------------------------------------
echo ""
echo "[3/4] Verifying Monitoring & Tracing (Prometheus, Grafana, Loki, Tempo, OTEL)..."
docker compose --profile monitoring --profile tracing up -d prometheus loki grafana tempo otel-collector
for i in $(seq 1 30); do
  if curl -sf http://127.0.0.1:9090/-/healthy >/dev/null 2>&1 && \
     curl -sf http://127.0.0.1:3005/api/health >/dev/null 2>&1 && \
     curl -sf http://127.0.0.1:3100/ready >/dev/null 2>&1 && \
     curl -sf http://127.0.0.1:3200/ready >/dev/null 2>&1; then
    break
  fi
  sleep 2
done
echo "  Prometheus healthy: $(curl -sf http://127.0.0.1:9090/-/healthy)"
echo "  Grafana dashboards provisioned: $(curl -sf http://127.0.0.1:3005/api/search | jq 'length')"
echo "  Loki ready: $(curl -sf http://127.0.0.1:3100/ready)"
echo "  Tempo ready: $(curl -sf http://127.0.0.1:3200/ready)"
echo "Observability resource usage:"
docker stats --no-stream --format '  {{.Name}}: CPU={{.CPUPerc}} MEM={{.MemUsage}}' \
  eventforge-prometheus-1 eventforge-loki-1 eventforge-grafana-1 eventforge-tempo-1 eventforge-otel-collector-1
docker compose stop prometheus loki grafana tempo otel-collector >/dev/null

# ---------------------------------------------------------------------------
# 4. Local AWS Emulator (S3 + SQS) + OpenTofu + Serverless Demo
# ---------------------------------------------------------------------------
echo ""
echo "[4/4] Verifying Local AWS Emulator (S3, SQS, OpenTofu, Serverless Demo)..."
docker compose --profile aws up -d aws-local
for i in $(seq 1 30); do
  if curl -sf http://127.0.0.1:4566/_localstack/health 2>/dev/null | grep -q '"s3"'; then
    break
  fi
  sleep 2
done
(cd infra/opentofu/environments/local && \
  ../../../../.bin/tofu fmt -recursive ../.. && \
  ../../../../.bin/tofu init -input=false >/dev/null && \
  ../../../../.bin/tofu validate && \
  ../../../../.bin/tofu apply -auto-approve -input=false >/dev/null && \
  ../../../../.bin/tofu output)
(cd backend && S3_ENDPOINT=http://127.0.0.1:4566 go test -v -count=1 -run TestS3 ./internal/storage/...)
(cd backend && SQS_ENDPOINT=http://127.0.0.1:4566 go test -v -count=1 -run TestSQS ./internal/queue/...)
python3 infra/serverless/handler.py
echo "AWS Emulator resource usage:"
docker stats --no-stream --format '  {{.Name}}: CPU={{.CPUPerc}} MEM={{.MemUsage}}' eventforge-aws-local-1
docker compose stop aws-local >/dev/null

echo ""
echo "=== ALL PHASE 5 LIVE INFRASTRUCTURE CHECKS PASSED ==="
