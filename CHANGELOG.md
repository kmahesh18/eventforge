# Changelog

## [0.4.0] — Consolidated Phase 4: Developer Platform, Workflows, Scheduling, CLI & SDKs (2026-12-14)
- **Authentication & Multi-Tenancy (`4A`)**: Argon2id password hashing, HTTP-only `SameSite=Lax` session cookies, CSRF token enforcement, session listing/revocation/logout-all, personal workspaces, organizations, projects, and strict tenant isolation (`00004_phase4_platform.sql`).
- **RBAC, API Keys & Audit Logs (`4B`)**: 4-tier role hierarchy (`owner`, `admin`, `developer`, `viewer`), project-scoped API keys (`ef_live_...`, one-time secret, SHA-256 digest, revocation), and append-only `audit_logs`.
- **Durable Scheduler (`4C`)**: PostgreSQL-backed cron, interval, and one-time scheduler with IANA timezones (`Asia/Kolkata`), missed-run policies, overlap policies, and `UNIQUE (schedule_id, scheduled_for)` deduplication.
- **DAG Workflow Engine & React Flow Builder (`4D`–`4E`)**: Versioned DAG definitions, Kahn topological sort & cycle detection, fan-out/fan-in parallel execution across Go + Rust workers, safe constrained condition evaluator, durable delays, 5 working templates, and interactive `/workflows` React Flow editor.
- **Go CLI, Python SDK & TypeScript SDK (`4F`)**: Cobra CLI (`cli/`), zero-dependency typed Python SDK (`sdks/python/`), and TypeScript SDK (`sdks/typescript/`).
- **Signed Webhooks (`4G`)**: HMAC-SHA256 `X-EventForge-Signature` deliveries with SSRF protection, secret rotation, retries, and delivery history.
- **Product UX & Curriculum (`4H`)**: Consolidated 6-activity navigation with Project Switcher, Developer Quickstart (`/developers`), Settings (`/settings`), Phase 3 Linux VmHWM/VmRSS benchmark correction, and curriculum `41`–`58`.

## [0.3.0] — Phase 3: Rust Workers & Polyglot Execution (2026-12-14)
- Tokio + Rayon Rust worker, 12-queue runtime-aware routing, `contracts/`, Performance Lab, Dataset Inspection, curriculum `26`–`40`.

## [0.2.0] — Phase 2: Reliability Engineering & Batch Execution (2026-12-14)
- Full-jitter retries, dead-letter ledger, 4-lane priority queues, rate limiting, timeouts, batches + ZIP download, curriculum `16`–`25`.

## [0.1.0] — Phase 1: Core Distributed Background Job Platform (2026-12-14)
- Go API + SSE, PostgreSQL + Goose + sqlc, RabbitMQ + Transactional Outbox, Go Worker Pool, editorial React 19 UI, curriculum `00`–`15`.

## [0.5.0] - Consolidated Phase 5 (Distributed Infrastructure, Observability, K8s, OpenTofu & Local AWS)
### Added
- Modular localhost-only Docker Compose profiles (`cache`, `streaming`, `monitoring`, `tracing`, `aws`) and Makefile targets (`cache-up/down`, `kafka-up/down`, `monitoring-up/down`, `tracing-up/down`, `aws-local-up/down`, `tofu-plan/apply`, `k8s-create/deploy/status/delete`, `infra-status/resources/test`).
- Migration `00005_phase5_infrastructure.sql` (`jobs.trace_id`, `kafka_outbox_events`, `kafka_processed_events`, `execution_analytics`, `project_usage_daily`).
- Valkey cache-aside store with `singleflight` and atomic Lua multi-replica rate limiter (`backend/internal/cache/`).
- Apache Kafka KRaft durable outbox relay and two idempotent consumer groups (`backend/internal/streaming/`).
- OpenTelemetry W3C `TraceContext` propagation across Go and Rust + low-cardinality Prometheus `/metrics` + 5 provisioned Grafana dashboards + Loki + Tempo + alert rules (`infra/observability/`).
- AWS S3-compatible storage adapter (`STORAGE_PROVIDER=s3`), SQS-compatible queue adapter (`QUEUE_PROVIDER=sqs`), OpenTofu local modules (`infra/opentofu/`), and local serverless handler (`infra/serverless/handler.py`).
- Helm chart (`infra/helm/eventforge/`) and isolated `k3d` Kubernetes workflow.
- Frontend `/infrastructure` live topology & health matrix page (`apps/web/src/pages/InfrastructurePage.tsx`).
- 24 curriculum modules (`docs/learning/59`–`82`), `PHASE5_HANDS_ON_LABS.md`, `INFRASTRUCTURE_GUIDE.md`, `CLOUD_ARCHITECTURE.md`, `OBSERVABILITY_GUIDE.md`, `KUBERNETES_LABS.md`, `AWS_LOCAL_LABS.md`, and `docs/operations/RESOURCE_USAGE.md`.

## [1.0.0-rc1] - Consolidated Phase 6 (Final Verification, Interactive Learning Centre & Open-Source Release)
### Added
- Interactive Learning Centre (`/learn/*`) integrating all 83 modules (`00`–`82`), 17-component Architecture Map, 18-step Job Lifecycle, DB ER Explorer, 5 Algorithm Visualizers, and 100-question Quiz & Revision Queue persisted per user (`00006_phase6_learning.sql`).
- PostgreSQL `LISTEN/NOTIFY` outbox wake-up trigger (`trg_outbox_wakeup`) with durable polling fallback.
- `k6` local load testing suite (`benchmarks/k6/`) and `PERFORMANCE_REPORT.md`.
- `make doctor`, `make status`, `make learn`, `make test-all`, `scripts/k8s-preflight.sh` (restoring safe kubelet eviction defaults).
- GitHub Actions CI workflow (`.github/workflows/ci.yml`), issue/PR templates, `CODE_OF_CONDUCT.md`, `START_HERE.md`, `COMMANDS.md`, `SYSTEM_DESIGN.md`, `LEARNING_ROADMAP.md`, `TECHNOLOGY_CHEATSHEET.md`, `DEMO_SCRIPT.md`, `RESUME.md`, `TROUBLESHOOTING.md`, and `FINAL_VERIFICATION_REPORT.md`.
