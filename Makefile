SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

ifneq (,$(wildcard ./.env))
  include .env
  export
endif

.PHONY: help setup infra-up infra-down up down dev dev-mixed migrate test test-race test-contracts test-mixed test-phase4 cli-build sdk-test lint logs demo benchmark benchmark-go benchmark-rust benchmark-compare build-backend build-web rust-setup rust-build rust-test rust-worker sqlc reset-dev-data

help: ## Show available EventForge commands
	@awk 'BEGIN {FS = ":.*##"; printf "\nEventForge — Development Commands\n\n"} /^[a-zA-Z0-9_-]+:.*?##/ { printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2 } END { printf "\n" }' $(MAKEFILE_LIST)

setup: ## Generate local .env credentials, install backend/frontend dependencies, and start infra
	@bash scripts/setup-env.sh
	@mkdir -p .data/artifacts
	@cd backend && go mod download
	@cd apps/web && pnpm install

infra-up: ## Start PostgreSQL and RabbitMQ containers (localhost-only)
	@docker compose up -d postgres rabbitmq
	@echo "Waiting for PostgreSQL and RabbitMQ healthchecks..."
	@docker compose ps

infra-down: ## Stop infrastructure containers (preserves volumes)
	@docker compose stop postgres rabbitmq

up: ## Start full EventForge stack (including Go + Rust workers) in Docker Compose
	@docker compose --profile full up -d --build

down: ## Stop all Docker Compose services (preserves volumes and user data)
	@docker compose --profile full down

dev: infra-up migrate ## Start Go API, Publisher, Go Worker, and Web locally in tmux
	@bash scripts/dev-local.sh

dev-mixed: infra-up migrate ## Start Go API, Publisher, Go Worker, Rust Release Worker, and Web in tmux
	@bash scripts/dev-mixed.sh

migrate: ## Run PostgreSQL Goose database migrations
	@set -a && source .env && set +a && cd backend && go run ./cmd/migrate up

build-backend: ## Compile all Go backend binaries into backend/bin/
	@mkdir -p backend/bin
	@cd backend && go build -o bin/api ./cmd/api
	@cd backend && go build -o bin/publisher ./cmd/publisher
	@cd backend && go build -o bin/worker ./cmd/worker
	@cd backend && go build -o bin/migrate ./cmd/migrate
	@cd backend && go build -o bin/bench ./cmd/bench

build-web: ## Build production frontend bundle
	@cd apps/web && pnpm build

rust-setup: ## Verify Rust toolchain and pre-fetch Cargo crates
	@export PATH="$$HOME/.cargo/bin:$$PATH" && rustc --version && cargo --version && cd workers/rust && cargo fetch

rust-build: ## Build optimized Rust worker release binary
	@export PATH="$$HOME/.cargo/bin:$$PATH" && cd workers/rust && CARGO_BUILD_JOBS=4 cargo build --release

rust-test: ## Run Rust fmt check, clippy, and unit/contract tests
	@export PATH="$$HOME/.cargo/bin:$$PATH" && cd workers/rust && cargo fmt --check && CARGO_BUILD_JOBS=4 cargo clippy --all-targets -- -D warnings && CARGO_BUILD_JOBS=4 cargo test

rust-worker: rust-build ## Run the local Rust release worker against local Postgres + RabbitMQ
	@set -a && source .env && set +a && ./workers/rust/target/release/eventforge-rust-worker

test-contracts: ## Run shared Go + Rust contract verification tests against contracts/examples/
	@cd backend && go test -v ./internal/queue -run TestSharedContract
	@export PATH="$$HOME/.cargo/bin:$$PATH" && cd workers/rust && cargo test decodes_shared_

test-mixed: ## Run cross-runtime Go + Rust integration verification script
	@bash scripts/test-mixed-runtime.sh

cli-build: ## Build the EventForge Go CLI into cli/bin/eventforge
	@mkdir -p cli/bin
	@cd cli && go build -o bin/eventforge ./cmd/eventforge

sdk-test: ## Run Python and TypeScript SDK unit tests and build checks
	@cd sdks/python && python3 -m unittest discover -s tests -v
	@cd sdks/typescript && pnpm build && pnpm test

test-phase4: cli-build ## Run live Phase 4 E2E verification (Auth, CLI, Python SDK, TS SDK, Polyglot DAG)
	@bash scripts/test-phase4-e2e.sh

test: ## Run Go, Rust, and frontend automated tests
	@set -a && [ -f .env ] && source .env; set +a; cd backend && go test -v ./...
	@export PATH="$$HOME/.cargo/bin:$$PATH" && cd workers/rust && CARGO_BUILD_JOBS=4 cargo test
	@cd apps/web && pnpm test

test-race: ## Run Go tests with the race detector enabled
	@set -a && [ -f .env ] && source .env; set +a; cd backend && go test -race ./...

lint: ## Run Go vet, Rust clippy/fmt, and frontend lint + typecheck
	@cd backend && go vet ./...
	@export PATH="$$HOME/.cargo/bin:$$PATH" && cd workers/rust && cargo fmt --check && CARGO_BUILD_JOBS=4 cargo clippy --all-targets -- -D warnings
	@cd apps/web && pnpm typecheck && pnpm lint

logs: ## Follow Docker Compose logs
	@docker compose --profile full logs -f --tail=100

demo: ## Submit a real demo image-resize job against the local API
	@bash scripts/demo-job.sh

benchmark: ## Run Phase 1 reproducible benchmark (1, 2, and 4 workers)
	@set -a && source .env && set +a && bash scripts/run-benchmark.sh

benchmark-go: ## Run Go release benchmark via Performance Lab API
	@curl -sf -X POST http://127.0.0.1:${API_PORT:-8080}/api/v1/benchmarks/run -H 'Content-Type: application/json' -d '{"job_type":"image.resize","runtime":"go","job_count":40,"payload":{"width":640,"preserve_aspect_ratio":true}}' | jq .

benchmark-rust: ## Run Rust release benchmark via Performance Lab API
	@curl -sf -X POST http://127.0.0.1:${API_PORT:-8080}/api/v1/benchmarks/run -H 'Content-Type: application/json' -d '{"job_type":"image.resize","runtime":"rust","job_count":40,"payload":{"width":640,"preserve_aspect_ratio":true}}' | jq .

benchmark-compare: ## Run alternating Go vs Rust release benchmarks across checksum, resize, and compress
	@bash scripts/benchmark-compare.sh

sqlc: ## Regenerate sqlc Go code from SQL queries
	@cd backend && ../.bin/sqlc generate

reset-dev-data: ## DESTRUCTIVE: Remove local Docker volumes and .data/artifacts (requires CONFIRM=yes)
	@if [ "$$CONFIRM" != "yes" ]; then \
		echo "Refusing to delete data. Run: make reset-dev-data CONFIRM=yes"; \
		exit 1; \
	fi
	@docker compose --profile full down -v
	@rm -rf .data/artifacts/*
	@echo "Local development volumes and artifacts cleared."

# ---------------------------------------------------------------------------
# Phase 5 Optional Infrastructure Profiles (127.0.0.1 localhost-only)
# ---------------------------------------------------------------------------

cache-up: ## Start optional Valkey distributed cache & rate limiter profile
	@docker compose --profile cache up -d valkey
	@docker compose ps valkey

cache-down: ## Stop Valkey profile (does not affect core Postgres/RabbitMQ)
	@docker compose stop valkey

kafka-up: ## Start optional Apache Kafka KRaft event streaming profile
	@docker compose --profile streaming up -d kafka
	@docker compose ps kafka

kafka-down: ## Stop Apache Kafka profile
	@docker compose stop kafka

monitoring-up: ## Start Prometheus, Loki, and Grafana (5 provisioned dashboards)
	@docker compose --profile monitoring up -d prometheus loki grafana
	@echo "Prometheus: http://127.0.0.1:9090 | Grafana: http://127.0.0.1:3005 | Loki: http://127.0.0.1:3100"

monitoring-down: ## Stop Prometheus, Loki, and Grafana
	@docker compose stop prometheus loki grafana

tracing-up: ## Start Tempo and OpenTelemetry Collector (OTLP 4317/4318)
	@docker compose --profile tracing up -d tempo otel-collector
	@echo "Tempo: http://127.0.0.1:3200 | OTLP HTTP: http://127.0.0.1:4318"

tracing-down: ## Stop Tempo and OpenTelemetry Collector
	@docker compose stop otel-collector tempo

aws-local-up: ## Start free local AWS-compatible emulator (S3 + SQS on 127.0.0.1:4566)
	@docker compose --profile aws up -d aws-local
	@docker compose ps aws-local

aws-local-down: ## Stop local AWS-compatible emulator
	@docker compose stop aws-local

tofu-plan: ## Run OpenTofu fmt, init, validate, and plan against local AWS emulator
	@cd infra/opentofu/environments/local && ../../../../.bin/tofu fmt -recursive ../.. && ../../../../.bin/tofu init -input=false && ../../../../.bin/tofu validate && ../../../../.bin/tofu plan -input=false

tofu-apply: ## Provision local S3 bucket and SQS queues via OpenTofu (localhost emulator only)
	@cd infra/opentofu/environments/local && ../../../../.bin/tofu apply -auto-approve -input=false

k8s-create: ## Run disk/RAM preflight and create isolated local k3d cluster (safe kubelet defaults)
	@bash scripts/k8s-preflight.sh
	@mkdir -p infra/k8s
	@.bin/k3d cluster create eventforge-local --agents 0 --k3s-arg "--disable=traefik@server:0" --kubeconfig-update-default=false
	@.bin/k3d kubeconfig get eventforge-local > infra/k8s/.kubeconfig
	@chmod 600 infra/k8s/.kubeconfig

k8s-deploy: ## Lint, build local images, import to k3d, and install EventForge Helm chart
	@KUBECONFIG=infra/k8s/.kubeconfig .bin/helm lint infra/helm/eventforge
	@docker build -t eventforge-backend:local -f infra/docker/Dockerfile.backend ./backend
	@docker build -t eventforge-rust-worker:local -f infra/docker/Dockerfile.rust-worker ./workers/rust
	@docker build -t eventforge-web:local -f infra/docker/Dockerfile.web ./apps/web
	@.bin/k3d image import eventforge-backend:local eventforge-rust-worker:local eventforge-web:local -c eventforge-local
	@KUBECONFIG=infra/k8s/.kubeconfig .bin/helm upgrade --install eventforge infra/helm/eventforge -f infra/helm/eventforge/values-local.yaml --wait --timeout 240s

doctor: ## Check local tooling, versions, Docker, RAM, disk space, and .env
	@bash scripts/doctor.sh

status: ## Show live EventForge API health, workers, tmux windows, and Docker containers
	@curl -sf http://127.0.0.1:${API_PORT:-8080}/readyz | jq . || echo "API not reachable on 127.0.0.1:${API_PORT:-8080}"
	@tmux list-windows -t eventforge -F '  tmux #I:#W (dead=#{pane_dead})' 2>/dev/null || echo "  tmux session 'eventforge' not running"
	@docker compose ps

learn: ## Open the EventForge Interactive Learning Centre URL
	@echo "Interactive Learning Centre: http://127.0.0.1:5173/learn"
	@echo "Start the stack first with: make dev-mixed"

test-all: lint test-race rust-test test-contracts sdk-test ## Run complete Go, Rust, Frontend, Contract, and SDK verification suite
	@cd apps/web && pnpm test && pnpm build

k8s-status: ## Inspect EventForge Kubernetes pods and services in isolated k3d cluster
	@KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl get pods,svc,pvc,jobs -o wide

k8s-delete: ## Delete the isolated EventForge k3d cluster cleanly
	@.bin/k3d cluster delete eventforge-local
	@rm -f infra/k8s/.kubeconfig

infra-status: ## Show status of all running EventForge Docker services
	@docker compose --profile full --profile cache --profile streaming --profile monitoring --profile tracing --profile aws ps

infra-resources: ## Measure live container CPU and memory usage
	@docker stats --no-stream --format 'table {{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}'

infra-test: ## Run Phase 5 live infrastructure verification suite (Valkey, Kafka, Observability, AWS S3+SQS, OpenTofu)
	@bash scripts/test-phase5-infra.sh
