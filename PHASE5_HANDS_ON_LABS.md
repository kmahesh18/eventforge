# EventForge — Phase 5 Hands-On Infrastructure Labs (30 Guided Experiments)

Every lab below is 100% free, localhost-only (`127.0.0.1`), and designed to run comfortably on a 16 GB RAM laptop by activating one optional Docker Compose profile at a time.

---

## Profile 1: Valkey Distributed Caching & Rate Limiting (`cache`)

### Lab 1 — Start Valkey
- **Profile**: `cache`
- **Command**: `make cache-up`
- **Expected**: `eventforge-valkey-1` healthy on `127.0.0.1:6379` (~6–12 MB RAM).
- **Source**: `compose.yaml`, `backend/internal/cache/valkey.go`

### Lab 2 — Inspect Safe Tenant-Scoped Cache Keys
- **Command**: `docker exec eventforge-valkey-1 valkey-cli KEYS 'ef:v1:*'`
- **Explanation**: Keys always include `proj:<project_id>:` so data never leaks across tenants, and API secrets are SHA-256 hashed via `cache.HashSubject`.

### Lab 3 — Observe Cache Hits and Misses
- **Command**:
  ```bash
  curl -si http://127.0.0.1:8080/api/v1/statistics | grep -i x-cache
  curl -sf http://127.0.0.1:8080/api/v1/infrastructure/cache/stats | jq .
  ```
- **Expected**: First call `X-Cache: MISS`, subsequent calls within `CACHE_TTL` return `X-Cache: HIT`.

### Lab 4 — Compare Cached vs Uncached Requests
- **Command**:
  ```bash
  curl -sf -w "total=%{time_total}s\n" -o /dev/null http://127.0.0.1:8080/api/v1/statistics
  curl -sf -w "total=%{time_total}s\n" -o /dev/null http://127.0.0.1:8080/api/v1/statistics
  ```

### Lab 5 & Lab 6 — Multi-API Replicas & Shared Distributed Rate Limiting
- **Command**:
  ```bash
  cd backend && VALKEY_ADDR=127.0.0.1:6379 go test -v -count=1 -run TestValkeyCacheAndMultiReplicaRateLimit ./internal/cache/...
  ```
- **Expected**: Two independent `DistributedLimiter` replicas alternating requests share an exact burst of 4 tokens via Valkey's atomic Lua script (`tokenBucketLua`) instead of allowing 8.
- **Cleanup**: `make cache-down`

---

## Profile 2: Apache Kafka KRaft Event Streaming (`streaming`)

### Lab 7 — Start Apache Kafka (KRaft, No ZooKeeper)
- **Command**: `make kafka-up`
- **Expected**: `eventforge-kafka-1` healthy on `127.0.0.1:9092`.

### Lab 8 — List Kafka Topics
- **Command**: `docker exec eventforge-kafka-1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 --list`

### Lab 9, 10 & 11 — Observe Job Events, Consumer Groups & Idempotent Replay
- **Command**:
  ```bash
  set -a && source .env && set +a
  cd backend && KAFKA_BROKERS=127.0.0.1:9092 go test -v -count=1 -run TestKafkaRelayConsumersAndIdempotentReplay ./internal/streaming/...
  ```
- **Expected**: `kafka_outbox_events` relays to Kafka, `eventforge-execution-analytics` and `eventforge-project-usage` process independently, duplicates are skipped via `kafka_processed_events`, and a fresh consumer group replays from offset 0.
- **Inspect**: `docker exec eventforge-kafka-1 /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server 127.0.0.1:9092 --list`
- **Cleanup**: `make kafka-down`

---

## Profile 3: Observability — Prometheus, Grafana, Loki & Tempo (`monitoring` + `tracing`)

### Lab 12 & 13 — Open Prometheus & Execute PromQL Queries
- **Commands**:
  ```bash
  make monitoring-up
  curl -sf http://127.0.0.1:8080/metrics | grep '^eventforge_' | head -n 20
  curl -sf http://127.0.0.1:9103/metrics
  ```
- Open `http://127.0.0.1:9090` and run:
  - `sum(rate(eventforge_http_requests_total[1m])) by (method, status)`
  - `eventforge_workers_online`

### Lab 14 & 15 — Open Grafana & Inspect All 5 Provisioned Dashboards
- Open `http://127.0.0.1:3005` (anonymous Viewer enabled locally; admin=`admin`/`eventforge`).
- Open folder **EventForge**: Platform Overview, Worker Performance (Go vs Rust), Reliability & Recovery, Infrastructure, Workflow Performance.

### Lab 16 & 17 — Inspect Distributed Traces (Tempo) & Correlated Logs (Loki)
- **Commands**:
  ```bash
  make tracing-up
  curl -si http://127.0.0.1:8080/api/v1/infrastructure/status | grep -i x-trace-id
  ```
- Submit a job, then inspect `GET /api/v1/jobs/{id}/observability` to see `trace_id`, `queue_wait_ms`, `execution_ms`, and the Grafana Tempo Explore URL.
- **Cleanup**: `make tracing-down && make monitoring-down`

---

## Profile 4: Kubernetes (`k3d`) & Helm (`kubernetes`)

### Lab 18, 19 & 20 — Create Isolated k3d Cluster, Deploy via Helm & List Pods
- **Commands**:
  ```bash
  make k8s-create
  make k8s-deploy
  make k8s-status
  ```
- Uses isolated `infra/k8s/.kubeconfig` (never modifies `~/.kube/config`).

### Lab 21, 22, 23 & 24 — Scale Workers, Pod Self-Healing, Services & Helm Upgrade
- **Commands**:
  ```bash
  KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl scale deployment eventforge-rust-worker --replicas=2
  KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl delete pod -l app.kubernetes.io/component=rust-worker --wait=false
  KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl get pods -l app.kubernetes.io/component=rust-worker
  KUBECONFIG=infra/k8s/.kubeconfig .bin/helm upgrade eventforge infra/helm/eventforge -f infra/helm/eventforge/values-local.yaml --set replicas.goWorker=2
  ```
- **Cleanup**: `make k8s-delete`

---

## Profile 5: OpenTofu & Local AWS Emulator (`aws`)

### Lab 25 — Run OpenTofu Plan & Apply Locally
- **Commands**:
  ```bash
  make aws-local-up
  make tofu-plan
  make tofu-apply
  ```
- **Source**: `infra/opentofu/environments/local/main.tf` (explicitly pinned to `127.0.0.1:4566` with dummy `test`/`test` credentials).

### Lab 26 & 27 — S3-Compatible Artifact Upload & Retrieval
- **Command**:
  ```bash
  cd backend && S3_ENDPOINT=http://127.0.0.1:4566 go test -v -count=1 -run TestS3StoreIntegration ./internal/storage/...
  ```

### Lab 28 & 29 — SQS-Compatible Queue Execution & Local Serverless Demo
- **Commands**:
  ```bash
  cd backend && SQS_ENDPOINT=http://127.0.0.1:4566 go test -v -count=1 -run TestSQSTransportIntegration ./internal/queue/...
  python3 infra/serverless/handler.py
  ```

### Lab 30 — Shut Down Temporary Profiles Safely
- **Command**:
  ```bash
  make aws-local-down cache-down kafka-down monitoring-down tracing-down
  make infra-status
  ```
- Core PostgreSQL (`5432`), RabbitMQ (`5672`), and your `tmux` mixed Go+Rust application remain running and intact.
