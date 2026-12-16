# EventForge — Test It Yourself (Hands-On Practical Guide)

This guide walks you through running, inspecting, breaking, and benchmarking EventForge locally on Ubuntu using Docker, `tmux`, `curl`, `psql`, and your browser. Every command below has been verified directly against this repository.

---

## 1. Starting, Stopping & Restarting Without Losing Data

### Start the Local Development Stack (`tmux` + Docker Infra)
```bash
make setup    # First time only: generates .env credentials & installs Go/JS deps
make dev      # Starts Postgres 17 + RabbitMQ 4 in Docker, runs migrations, launches api/publisher/worker/web in tmux
```

### Start the Full Containerized Stack (Docker Compose)
```bash
make up       # Builds and runs postgres, rabbitmq, migrate, api, publisher, worker, web (http://127.0.0.1:3000)
```

### Stop Safely (Preserves Database & Artifacts)
```bash
tmux kill-session -t eventforge   # Stops local Go/Vite dev processes
make down                         # Stops Docker containers WITHOUT deleting volumes
```

### Restart & Verify Persistence
```bash
make dev
curl -s http://127.0.0.1:8080/api/v1/statistics
```
**Expected**: `total_jobs` and historical records remain intact because PostgreSQL (`eventforge_pgdata`), RabbitMQ (`eventforge_rabbitmq`), and `.data/artifacts` are persisted across restarts.

---

## 2. Inspecting Running Infrastructure & Processes

### Inspect Docker Containers & Resource Usage
```bash
docker compose ps
docker stats --no-stream
```

### Inspect & Attach to `tmux` Sessions
```bash
tmux list-windows -t eventforge   # Shows api, publisher, worker, web windows
tmux attach -t eventforge         # Switch windows: Ctrl+B then 0/1/2/3; Detach: Ctrl+B then D
```

### Local Service URLs
| Service | URL | Notes |
|---|---|---|
| Frontend (Vite Dev) | `http://127.0.0.1:5173` | Live hot reload |
| Frontend (Docker Nginx) | `http://127.0.0.1:3000` | When using `make up` |
| Go REST API & SSE | `http://127.0.0.1:8080` | `/healthz`, `/readyz`, `/api/v1/*` |
| RabbitMQ Management | `http://127.0.0.1:15672` | User/pass in `.env` (`RABBITMQ_USER` / `RABBITMQ_PASSWORD`) |
| PostgreSQL 17 | `127.0.0.1:5432` | Connection string in `.env` (`DATABASE_URL`) |

---

## 3. Inspecting PostgreSQL Tables Directly

```bash
set -a && source .env && set +a
psql "$DATABASE_URL" -c "\dt"
psql "$DATABASE_URL" -c "SELECT id, type, status, priority, attempt_count, assigned_worker FROM jobs ORDER BY created_at DESC LIMIT 10;"
psql "$DATABASE_URL" -c "SELECT id, status, concurrency, current_jobs, jobs_completed, last_heartbeat_at FROM workers;"
psql "$DATABASE_URL" -c "SELECT id, name, type, status, total_jobs FROM batches ORDER BY created_at DESC LIMIT 5;"
psql "$DATABASE_URL" -c "SELECT id, job_id, failure_class, error_code, replayed_job_id FROM dead_letters ORDER BY dead_lettered_at DESC LIMIT 5;"
```

---

## 4. Submitting Jobs via Browser & `curl`

### In the Browser
1. Open `http://127.0.0.1:5173`.
2. Click **Run a demo job** on the Landing Page — watch the live banner transition `pending -> succeeded` and click **Inspect timeline**.
3. Open **Playground** (`/playground`), select `image.compress` or `csv.analyze`, upload a file (try `testdata/sample-editorial-960x640.png`), pick a priority lane (`high`), and submit.

### Via `curl` (Upload → Create → Check → Download)
```bash
# 1. Upload file
ART_JSON=$(curl -fsS -X POST http://127.0.0.1:8080/api/v1/artifacts -F "file=@testdata/sample-editorial-960x640.png")
ART_ID=$(echo "$ART_JSON" | grep -oE '"id":"[^"]+"' | head -n 1 | cut -d'"' -f4)
echo "Uploaded artifact: $ART_ID"

# 2. Submit idempotent job (HTTP 202)
JOB_JSON=$(curl -fsS -X POST http://127.0.0.1:8080/api/v1/jobs \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: test-compress-001" \
  -d "{\"type\":\"image.compress\",\"priority\":\"high\",\"input_artifact_id\":\"${ART_ID}\",\"payload\":{\"quality\":60}}")
JOB_ID=$(echo "$JOB_JSON" | grep -oE '"id":"[^"]+"' | head -n 1 | cut -d'"' -f4)
echo "Created job: $JOB_ID"

# 3. Inspect result & download output
sleep 1
curl -fsS "http://127.0.0.1:8080/api/v1/jobs/${JOB_ID}"
```

---

## 5. Watching Live SSE Events & Transactional Outbox

### Watch SSE Stream Live
```bash
# Terminal 1:
curl -N -H "Last-Event-ID: 0" "http://127.0.0.1:8080/api/v1/events/stream"

# Terminal 2:
make demo
```
**Internal flow**: `job_events` insert triggers `pg_notify('eventforge_job_events', NEW.seq)` → `events.Hub` fetches the row → streams `id:`, `event:`, `data:` frames over HTTP.

### Observe Outbox Queuing When RabbitMQ Stops
```bash
docker compose stop rabbitmq
curl -fsS -X POST http://127.0.0.1:8080/api/v1/demo | head -c 140; echo ""
set -a && source .env && set +a
psql "$DATABASE_URL" -c "SELECT id, job_id, status, attempts, last_error FROM outbox_events ORDER BY id DESC LIMIT 3;"
docker compose start rabbitmq
sleep 6
psql "$DATABASE_URL" -c "SELECT id, job_id, status, published_at FROM outbox_events ORDER BY id DESC LIMIT 3;"
```

---

## 6. Pausing Workers, Building a Backlog & Scaling Horizontally

```bash
# Pause worker cleanly (graceful drain)
tmux send-keys -t eventforge:worker C-c

# Submit 10 jobs while worker is stopped
for i in $(seq 1 10); do curl -fsS -X POST http://127.0.0.1:8080/api/v1/demo >/dev/null; done

# Observe backlog across priority queues
curl -fsS http://127.0.0.1:8080/api/v1/queues

# Start TWO workers in separate terminals to observe parallel distribution:
set -a && source .env && set +a
(cd backend && WORKER_ID=worker-local-1 WORKER_CONCURRENCY=4 go run ./cmd/worker) &
(cd backend && WORKER_ID=worker-local-2 WORKER_CONCURRENCY=4 go run ./cmd/worker) &
```
Open `http://127.0.0.1:5173/workers` to watch both workers heartbeat and split the queue.

---

## 7. Testing Controlled Retries, Dead Letters & Replay

Start the API and Worker with the **dev-only failure lab** enabled (`ENABLE_FAILURE_LAB=true`):
```bash
# Restart api and worker with ENABLE_FAILURE_LAB=true in separate shells, then:

# A. Transient failure on first 2 attempts -> retries automatically -> succeeds on attempt 3
curl -fsS -X POST http://127.0.0.1:8080/api/v1/jobs \
  -H "Content-Type: application/json" \
  -d '{"type":"debug.chaos","payload":{"mode":"fail_first_n","fail_first_n":2},"retry_policy":{"max_attempts":5,"initial_delay_ms":1000,"max_delay_ms":5000,"backoff_multiplier":2}}'

# B. Permanent failure -> immediately dead-lettered (no wasted retries)
curl -fsS -X POST http://127.0.0.1:8080/api/v1/jobs \
  -H "Content-Type: application/json" \
  -d '{"type":"debug.chaos","payload":{"mode":"permanent_fail"}}'
```
Open `http://127.0.0.1:5173/dead-letters` to inspect the dead-lettered job, filter by `permanent`, and click **Replay as new job** to observe lineage (`Replayed from #...`).

---

## 8. Testing Batch Processing (Up to 100 Files) & Checksum Verification

1. Open `http://127.0.0.1:5173/batches`.
2. Drag and drop multiple PNG/JPEG files (or select up to 100 files).
3. Choose **Image Resize** (width `640`) or **File Checksum**, pick **High** priority, and click **Submit Batch**.
4. Watch the live flowing progress bar on `/batches/{id}`.
5. Click **Download ZIP** and verify contents locally:
   ```bash
   unzip -l eventforge-batch-*.zip
   sha256sum testdata/sample-editorial-960x640.png
   ```

---

## 9. Simulating Worker Crash & Lease Recovery

```bash
# Run the deterministic automated crash-recovery & lease-reaper test:
set -a && source .env && set +a
cd backend && go test -race -v -run TestEndToEndLifecycleIdempotencyDuplicatesAndRecovery ./internal/integration/...
```

---

## 10. Running Benchmarks & Safe Cleanup

```bash
# Run Phase 2 benchmark (100 jobs + 10 warm-up across 1, 2, and 4 workers)
set -a && source .env && set +a
cd backend && go run ./cmd/bench -workers 4 -concurrency 2 -warmup 10 -jobs 100 -type image.resize

# Clean up ONLY temporary test artifacts (never deletes database unless explicitly confirmed):
rm -rf /tmp/eventforge-bench-*

# Explicit destructive reset (ONLY when you truly want a blank slate):
make reset-dev-data CONFIRM=yes
```

---

## Phase 3 Addendum: Testing the Mixed Go + Rust Polyglot Runtime

### 29. Start the Mixed Polyglot Stack (`make dev-mixed`)
```bash
make dev-mixed
```
This launches PostgreSQL, RabbitMQ, Go API (`127.0.0.1:8080`), Go Outbox Publisher, `go-worker-local-1`, `rust-worker-local-1` (`--release`), and the Vite Web UI (`127.0.0.1:5173`) inside `tmux` session `eventforge`.

### 30. Verify Cross-Runtime Contracts & Parity
```bash
make test-contracts
make test-mixed
```
Verifies that `sha256sum`, Go, and Rust produce byte-for-byte identical SHA-256 hashes, `file.blake3` auto-routes to Rust, `csv.analyze` on Rust is rejected with HTTP 422, and `dataset.inspect` detects duplicate images and emits downloadable CSV/JSON manifests.

### 31. Run Live Go vs Rust Release Benchmarks
```bash
make benchmark-compare
```
Or open **Performance Lab** in your browser at `http://127.0.0.1:5173/perf-lab`, select **Image Resize (640px)**, and click **Head-to-Head**.

### 32. Inspect an Image Dataset on Rust
Open `http://127.0.0.1:5173/datasets`, drag multiple PNG/JPEG files (try dropping a duplicate copy and a renamed `.txt` file!), and click **Inspect Dataset on Rust** to view dimension bars, BLAKE3 duplicate groups, corrupted file reports, and download `dataset_manifest.csv` / `dataset_manifest.json`.

---

## Phase 4 Hands-On Walkthrough (Auth, Workflows, Schedules, CLI, SDKs & Webhooks)

### 29. Run the Full Phase 4 End-to-End Verification Script
Runs live user registration, scoped API key creation, Go CLI (`image.resize` on Rust), Python SDK (`image.resize` on Rust), TypeScript SDK (`file.blake3` on Rust), and a 5-node parallel polyglot DAG workflow (`input.artifact` -> Rust `image.resize` + Rust `image.thumbnail` -> `control.join` -> Go `archive.zip`):
```bash
make test-phase4
```

### 30. Try the Go CLI Locally
```bash
make cli-build
./cli/bin/eventforge version
./cli/bin/eventforge --help
```

### 31. Run Python & TypeScript SDK Unit Tests
```bash
make sdk-test
```

### 32. Explore the Phase 4 Web Screens
1. Open `http://127.0.0.1:5173/auth` to register a local account (or sign in).
2. Open `http://127.0.0.1:5173/workflows` to load any of the 5 DAG templates, drag nodes, save a version, and run it live.
3. Open `http://127.0.0.1:5173/schedules` to create an `Asia/Kolkata` cron schedule and preview upcoming runs.
4. Open `http://127.0.0.1:5173/developers` to mint a scoped `ef_live_...` API key and configure HMAC-signed webhooks.
5. Open `http://127.0.0.1:5173/settings` to manage active sessions, projects, and inspect the append-only audit log.
6. Follow `PHASE4_HANDS_ON_LABS.md` for all 15 guided labs (solutions in `docs/learning/PHASE4_LAB_SOLUTIONS.md`).

---

## Phase 5 Hands-On Infrastructure Walkthrough
33. Run the sequential Phase 5 live infrastructure test suite: `make infra-test`
34. Inspect live system topology & health in the browser: `http://127.0.0.1:5173/infrastructure`
35. Practice all 30 guided infrastructure labs in `PHASE5_HANDS_ON_LABS.md` (Valkey, Kafka, Prometheus/Grafana/Tempo/Loki, k3d/Helm, OpenTofu, Local S3/SQS).
