# EventForge — Hands-On Distributed Systems Laboratory

Run these 10 experiments against your live local EventForge stack (`make dev`).

---

## Lab 1 — Stop Workers & Observe Queue Buildup
**Goal**: Prove that API ingestion stays fast and durable even when zero workers are running.
```bash
# 1. Stop the worker pane in tmux (or Ctrl+C in the worker window)
tmux send-keys -t eventforge:worker C-c

# 2. Submit 5 demo jobs
for i in 1 2 3 4 5; do curl -s -X POST http://127.0.0.1:8080/api/v1/demo | head -c 120; echo ""; done

# 3. Inspect RabbitMQ queue depth via API
curl -s http://127.0.0.1:8080/api/v1/queues
```
**Expected observation**: `messages_ready` rises to `5`, `consumers` is `0`, and Workspace shows `5` in **RabbitMQ Queue**. Restart the worker (`go run ./cmd/worker`) and watch all 5 drain to `succeeded`.

---

## Lab 2 — Start a Second Worker & Observe Load Distribution
```bash
# In a new terminal:
set -a && source .env && set +a
cd backend && WORKER_ID=worker-local-2 WORKER_CONCURRENCY=4 go run ./cmd/worker
```
Open `http://127.0.0.1:5173/workers`, then submit 8 demo jobs. Inspect `/jobs` — notice `assigned_worker` alternates between `worker-local-1` and `worker-local-2` thanks to RabbitMQ prefetch QoS!

---

## Lab 3 — Submit Duplicate Idempotent Requests & Trigger `409 Conflict`
```bash
# Upload any file first or use an existing input_artifact_id from /api/v1/jobs
ART_ID="$(curl -s http://127.0.0.1:8080/api/v1/jobs | grep -oE '"input_artifact_id":"[^"]+"' | head -n 1 | cut -d'"' -f4)"

# 1st call -> HTTP 202
curl -i -s -X POST http://127.0.0.1:8080/api/v1/jobs \
  -H "Content-Type: application/json" -H "Idempotency-Key: lab3-key" \
  -d "{\"type\":\"file.checksum\",\"input_artifact_id\":\"${ART_ID}\",\"payload\":{\"algorithm\":\"sha256\"}}" | head -n 10

# 2nd call (identical) -> HTTP 200 + Idempotency-Replayed: true
curl -i -s -X POST http://127.0.0.1:8080/api/v1/jobs \
  -H "Content-Type: application/json" -H "Idempotency-Key: lab3-key" \
  -d "{\"type\":\"file.checksum\",\"input_artifact_id\":\"${ART_ID}\",\"payload\":{\"algorithm\":\"sha256\"}}" | head -n 10

# 3rd call (different type/payload, same key) -> HTTP 409 Conflict
curl -i -s -X POST http://127.0.0.1:8080/api/v1/jobs \
  -H "Content-Type: application/json" -H "Idempotency-Key: lab3-key" \
  -d "{\"type\":\"image.resize\",\"input_artifact_id\":\"${ART_ID}\",\"payload\":{\"width\":300}}" | head -n 10
```

---

## Lab 4 — Observe a PostgreSQL Transaction Rollback
```bash
set -a && source .env && set +a
psql "$DATABASE_URL" -c "
BEGIN;
INSERT INTO jobs (type, status) VALUES ('file.checksum', 'pending');
SELECT COUNT(*) AS inside_tx FROM jobs;
ROLLBACK;
SELECT COUNT(*) AS after_rollback FROM jobs;"
```
**Expected observation**: `after_rollback` is 1 less than `inside_tx`. This is the exact mechanism guaranteeing `CreateJob` never leaves a half-written job without an outbox row.

---

## Lab 5 — Interrupt RabbitMQ & Verify Outbox Resilience + Reconnection
```bash
docker compose stop rabbitmq
curl -s -X POST http://127.0.0.1:8080/api/v1/demo | head -c 120; echo ""
set -a && source .env && set +a
psql "$DATABASE_URL" -c "SELECT id, job_id, status, attempts, last_error FROM outbox_events ORDER BY id DESC LIMIT 3;"

# Bring RabbitMQ back — publisher & worker automatically reconnect and finish the job!
docker compose start rabbitmq
sleep 6
psql "$DATABASE_URL" -c "SELECT id, job_id, status, published_at FROM outbox_events ORDER BY id DESC LIMIT 3;"
```

---

## Lab 6 — Modify Worker Concurrency & Prefetch
Start a worker with `WORKER_CONCURRENCY=1 WORKER_PREFETCH=1` vs `WORKER_CONCURRENCY=8 WORKER_PREFETCH=8` and compare queue drain speed on 20 concurrent demo jobs.

---

## Lab 7 — Inspect Execution Records & Query Plans with SQL
```bash
set -a && source .env && set +a
psql "$DATABASE_URL" -c "
SELECT j.id, j.type, j.status, j.attempt_count, j.assigned_worker,
       EXTRACT(EPOCH FROM (j.completed_at - j.started_at))*1000 AS exec_ms
FROM jobs j ORDER BY j.created_at DESC LIMIT 10;"
```

---

## Lab 8 — Inspect RabbitMQ Queues & Manual Acknowledgements
Open `http://127.0.0.1:15672` -> **Queues** -> `eventforge.jobs`. Expand **Message rates** while running `make benchmark` to watch real-time publish, deliver, and ack rates.

---

## Lab 9 — Implement a 4th Job Handler (`image.grayscale` or `text.wordcount`)
Follow `backend/internal/handlers/file_checksum.go`, register your new handler in `NewDefaultRegistry` (`backend/internal/handlers/registry.go`), and watch `GET /api/v1/job-types` expose it automatically.

---

## Lab 10 — Measure Throughput Across 1, 2, and 4 Workers
```bash
make benchmark
```
Compare your numbers against `docs/testing/PHASE1_BENCHMARK.md` and observe how queue wait p95 drops as total worker slots scale from 2 -> 4 -> 8.
