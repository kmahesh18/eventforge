# EventForge

**Give your backend room to breathe.**

EventForge is an original, open-source, polyglot (**Go + Rust**) distributed background job processing, DAG workflow orchestration, and interactive engineering learning platform designed to run 100% free on a local developer machine.

![EventForge Landing](docs/screenshots/landing.png)

---

## Core Capabilities

- **Authoritative Reliability Engine**: PostgreSQL 17 transactional outbox (woken by `LISTEN/NOTIFY` with durable `FOR UPDATE SKIP LOCKED` fallback), RabbitMQ 4 publisher confirms, manual acks after commit, fenced worker leases (`status = 'running' AND lease_token = $2`), automatic exponential backoff + full jitter retries, dead-letter ledger with replay lineage, and 12 runtime+priority queues.
- **Polyglot Go + Rust Execution**: Shared language-neutral JSON contracts (`contracts/`) validated by both Go and Rust (`Tokio` + bounded `Rayon` pool) workers supporting `image.resize`, `image.convert`, `image.compress`, `image.thumbnail`, `image.transform`, `file.checksum`, `file.blake3`, `csv.analyze`, `archive.zip`, and `dataset.inspect`.
- **Developer Platform**: Argon2id + `HttpOnly` cookie + CSRF authentication, Organizations, Multi-Tenant Projects, 4-role RBAC, project-scoped `ef_live_...` API keys, append-only audit logs, timezone-aware durable Cron Scheduler (`Asia/Kolkata`), versioned DAG Workflow Engine + React Flow visual builder, Batch Processing with streaming ZIP downloads, and HMAC-SHA256 SSRF-hardened Webhooks.
- **CLI & SDKs**: Go Cobra CLI (`cli/`), zero-dependency Python SDK (`sdks/python/`), and TypeScript ESM SDK (`sdks/typescript/`).
- **Optional Cloud-Native Profiles**: Independently runnable localhost profiles for **Valkey** (cache-aside + atomic Lua distributed rate limiting), **Apache Kafka KRaft** (decoupled analytics outbox + 2 idempotent consumer groups), **OpenTelemetry + Prometheus + Grafana (5 dashboards) + Loki + Tempo**, **Local AWS S3 + SQS + OpenTofu**, and **Kubernetes (`k3d`) + Helm**.
- **Interactive Learning Centre (`/learn`)**: All 83 codebase-linked learning modules (`00`–`82`) across 12 tracks, interactive 17-node Architecture Map, 18-step Job Lifecycle walkthrough, Database ER Explorer, 5 interactive Algorithm Visualizers, and a 100-question Quiz & Revision Queue.

| Visual DAG Workflow Builder | Live Infrastructure & Topology | Interactive Learning Centre |
| :---: | :---: | :---: |
| ![Workflows](docs/screenshots/workflows.png) | ![Infrastructure](docs/screenshots/infrastructure.png) | ![Learning Centre](docs/screenshots/learning-centre.png) |

---

## Architecture Overview

```text
Browser / CLI / SDKs
        │  REST (202 Accepted) + SSE (Last-Event-ID) + W3C traceparent
        ▼
  Go Chi API (:8080, /metrics) ──► Valkey (:6379, optional cache + Lua rate limit)
        │  Single ACID Tx (jobs + job_events + outbox_events + NOTIFY)
        ▼
  PostgreSQL 17 (:5432, Authoritative State) ──► Kafka Outbox ──► Kafka KRaft (:9092, optional)
        │  LISTEN/NOTIFY + FOR UPDATE SKIP LOCKED
        ▼
  Outbox Publisher (:9101) ──► RabbitMQ 4 (:5672, 12 runtime+priority lanes) [or Local SQS]
                                      │
                   ┌──────────────────┴──────────────────┐
                   ▼                                     ▼
          Go Workers (:9102)               Rust Workers (Tokio + Rayon, :9103)
                   └──────────────────┬──────────────────┘
                                      ▼
                       Pluggable Artifact Storage (Local Disk / Local S3)
```

---

## Quick Start (100% Free & Localhost-Only)

```bash
make doctor      # Verify Go, Docker, Node, pnpm, Rust, and system resources
make setup       # Generate local .env credentials & install dependencies
make dev-mixed   # Start Postgres, RabbitMQ, API, Publisher, Go & Rust Workers, and Web UI
```

Open `http://127.0.0.1:5173` (or `http://127.0.0.1:5173/learn` for the Interactive Learning Centre).

### CLI, Python SDK & TypeScript SDK Examples

```bash
# Go CLI
make cli-build
./cli/bin/eventforge run image.resize --file testdata/sample.png --width 640 --runtime rust --out /tmp/out.png
```

```python
# Python SDK (pip install -e sdks/python)
from eventforge import EventForge

client = EventForge(api_key="ef_live_...", base_url="http://127.0.0.1:8080")
art = client.artifacts.upload("image.png")
job = client.jobs.submit("image.resize", artifact_id=art.id, width=1280, runtime="rust")
job.wait().download("output.png")
```

```ts
// TypeScript SDK (server-side only; never ship API keys in browser bundles)
import { EventForgeClient } from "@eventforge/sdk";

const client = new EventForgeClient({ apiKey: process.env.EVENTFORGE_API_KEY!, baseUrl: "http://127.0.0.1:8080" });
const job = await client.jobs.submit({ type: "file.blake3", inputArtifactId: art.id, requestedRuntime: "rust" });
const done = await client.jobs.wait(job.id);
```

---

## Optional Infrastructure Profiles (16 GB Laptop Friendly)

Run one profile at a time without affecting core services:

```bash
make cache-up         # Valkey 8 (127.0.0.1:6379, ~4 MiB RAM)
make kafka-up         # Apache Kafka 3.9 KRaft (127.0.0.1:9092, ~384 MiB RAM)
make monitoring-up    # Prometheus (:9090), Grafana (:3005), Loki (:3100)
make tracing-up       # Tempo (:3200), OpenTelemetry Collector (:4317/:4318)
make aws-local-up     # Free Local AWS S3 + SQS Emulator (:4566) + make tofu-plan / tofu-apply
make k8s-create && make k8s-deploy   # Isolated k3d Kubernetes + Helm chart
```

---

## Verified Performance & Testing

- **Full Verification Suite**: `make test-all` (Go `vet` + `-race` across 13 packages, Rust `fmt` + `clippy -D warnings` + `test`, Frontend `typecheck` + `lint` + 12 Vitest tests + Vite build, Shared Contracts, Python & TS SDK tests).
- **k6 Local Load Test** (`benchmarks/k6/health.js`, 15 VUs, 20s): `2,184` requests (`108.58 req/s`), `0.00%` error rate, `0.39 ms` median / `3.79 ms` p95 latency.
- **Worker Memory (`/proc/<pid>/status` VmHWM)**: Rust release `57.3 MB` vs Go `148.3 MB` under equivalent image resize workloads (`PERFORMANCE_REPORT.md`).

---

## Documentation Index

- **Getting Started**: [START_HERE.md](START_HERE.md) · [COMMANDS.md](COMMANDS.md) · [TEST_IT_YOURSELF.md](TEST_IT_YOURSELF.md) · [TROUBLESHOOTING.md](TROUBLESHOOTING.md)
- **Architecture & Cloud**: [MASTER_DEVELOPER_GUIDE.md](MASTER_DEVELOPER_GUIDE.md) · [SYSTEM_DESIGN.md](SYSTEM_DESIGN.md) · [INFRASTRUCTURE_GUIDE.md](INFRASTRUCTURE_GUIDE.md) · [CLOUD_ARCHITECTURE.md](CLOUD_ARCHITECTURE.md) · [OBSERVABILITY_GUIDE.md](OBSERVABILITY_GUIDE.md)
- **Learning & Career**: [LEARNING_ROADMAP.md](LEARNING_ROADMAP.md) · [TECHNOLOGY_CHEATSHEET.md](TECHNOLOGY_CHEATSHEET.md) · [INTERVIEW_PREPARATION.md](INTERVIEW_PREPARATION.md) · [DEMO_SCRIPT.md](DEMO_SCRIPT.md) · [RESUME.md](RESUME.md)
- **Quality & Ops**: [PERFORMANCE_REPORT.md](PERFORMANCE_REPORT.md) · [SECURITY.md](SECURITY.md) · [docs/operations/KNOWN_LIMITATIONS.md](docs/operations/KNOWN_LIMITATIONS.md) · [docs/operations/STORAGE_AND_CLEANUP.md](docs/operations/STORAGE_AND_CLEANUP.md) · [FINAL_VERIFICATION_REPORT.md](FINAL_VERIFICATION_REPORT.md)

## License

MIT — see [LICENSE](LICENSE). Created by Mahesh Kumar Kolli (`@kmahesh18`).
