# EventForge — Complete Verified Command Reference

## Application & Core Stack
```bash
make doctor           # Check tools, versions, Docker, RAM, disk, .env
make setup            # Generate local .env + install Go & web deps
make dev-mixed        # Start core stack + Go & Rust workers + Web in tmux
make up / make down   # Full Docker Compose stack (preserves volumes)
make status           # API /readyz + tmux windows + Docker containers
make demo             # Submit a live demo image.resize job
make learn            # Print Interactive Learning Centre URL (:5173/learn)
```

## Database (PostgreSQL 17) & Broker (RabbitMQ 4)
```bash
make migrate
docker exec -it eventforge-postgres-1 psql -U eventforge -d eventforge
curl -sf http://127.0.0.1:8080/api/v1/queues | jq .
```

## Go, Rust, CLI & SDKs
```bash
make build-backend
make rust-build && make rust-test
make cli-build && ./cli/bin/eventforge --help
make sdk-test
make test-contracts
```

## Optional Phase 5 Profiles (127.0.0.1 Only)
```bash
make cache-up / make cache-down             # Valkey (:6379)
make kafka-up / make kafka-down             # Apache Kafka KRaft (:9092)
make monitoring-up / make monitoring-down   # Prometheus (:9090), Grafana (:3005), Loki (:3100)
make tracing-up / make tracing-down         # Tempo (:3200), OTEL (:4317/:4318)
make aws-local-up / make aws-local-down     # LocalStack S3 + SQS (:4566)
make tofu-plan / make tofu-apply            # OpenTofu against 127.0.0.1:4566
make k8s-create / make k8s-deploy / make k8s-status / make k8s-delete
make infra-status / make infra-resources / make infra-test
```

## Testing & Benchmarking
```bash
make test-all           # Lint + Go race + Rust + Contracts + SDKs + Frontend build
make test-mixed         # Cross-runtime Go + Rust integration suite
make test-phase4        # Live Auth, CLI, Python/TS SDKs, Parallel Polyglot DAG
make benchmark-compare  # Go vs Rust release benchmark
.bin/k6 run benchmarks/k6/health.js
```
