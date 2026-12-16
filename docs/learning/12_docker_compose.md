# 12 — Docker Compose & Local Infrastructure Engineering

## The Problem Being Solved
"Works on my machine" breaks down when a project needs PostgreSQL, RabbitMQ, Go binaries, and a Node frontend. At the same time, local development shouldn't expose databases to the LAN or wipe user data on `make down`.

## How EventForge Structures Docker (`compose.yaml`, `infra/docker/`)
1. **Localhost-Only Port Bindings**: Every port uses `127.0.0.1:${PORT}:...` so PostgreSQL (`5432`), RabbitMQ (`5672`/`15672`), and the API (`8080`) are unreachable from external networks.
2. **Profiles for Hybrid Dev**:
   - `docker compose up -d postgres rabbitmq` starts *only* infrastructure so you can run Go binaries and Vite natively with fast reloads (`make dev`).
   - `docker compose --profile full up -d --build` (`make up`) runs the entire containerized stack including `migrate`, `api`, `publisher`, `worker`, and Nginx-served `web`.
3. **Multi-Stage Minimal Images**:
   - `Dockerfile.backend` compiles static `CGO_ENABLED=0` Go binaries in `golang:1.26-alpine` and copies only the binaries into a tiny `alpine:3.21` runtime running as `USER nobody:nobody`.
   - `Dockerfile.web` builds static Vite assets in `node:24-alpine` and serves them from `nginx:1.27-alpine` with SPA fallback (`try_files $uri $uri/ /index.html`).
4. **Healthchecks & Startup Ordering**: `depends_on` uses `condition: service_healthy` and `service_completed_successfully` (for `migrate`), backed by connection retry loops in Go (`database.Connect`, `RabbitConsumer.Consume`).
5. **Safe Persistence**: `eventforge_pgdata`, `eventforge_rabbitmq`, and `eventforge_artifacts` are named Docker volumes. `make down` preserves all data; only `make reset-dev-data CONFIRM=yes` deletes volumes.

## Practical Experiment
Run `docker compose ps` and `docker stats --no-stream` to inspect actual memory usage of PostgreSQL 17 and RabbitMQ 4 on your 16 GB laptop.

## Interview Question
**Q: Why still implement retry loops in Go if Docker Compose already has `depends_on: condition: service_healthy`?**  
**A:** `depends_on` only governs initial container startup — it does not protect you when RabbitMQ restarts 2 hours later or when someone runs `go run ./cmd/worker` natively on the host. Resilient reconnection belongs in application code too.

## Exercise
Inspect `infra/docker/Dockerfile.backend`. Why do we copy `go.mod go.sum` and run `go mod download` *before* `COPY . .`?
