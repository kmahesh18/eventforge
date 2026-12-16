# 72 — Pods, Deployments, Jobs, and Services

## What Problem It Solves
Different EventForge components have different lifecycles: `migrate` runs once to completion, `api` serves HTTP with rolling updates, and `go-worker`/`rust-worker` scale horizontally.

## How It Works Internally
- **Job (`migrate-job.yaml`)**: Runs `/app/migrate up` until exit code 0 (`restartPolicy: OnFailure`).
- **Deployment (`api.yaml`, `workers.yaml`, `publisher.yaml`, `web.yaml`)**: Manages ReplicaSets, rolling updates (`maxUnavailable: 0, maxSurge: 1` for zero-downtime API updates), liveness/readiness probes (`/healthz`, `/readyz`), and graceful `SIGTERM` (`terminationGracePeriodSeconds: 30`).
- **ClusterIP Service**: Provides stable internal DNS (`eventforge-api:8080`, `eventforge-postgres:5432`, `eventforge-rabbitmq:5672`) across ephemeral pod IPs.

## Where It Lives
- Templates: `infra/helm/eventforge/templates/{api,publisher,workers,web,migrate-job,dependencies}.yaml`

## Interview Question
What is the difference between a Kubernetes `readinessProbe` and `livenessProbe`, and why does EventForge use `/readyz` for readiness and `/healthz` for liveness?
