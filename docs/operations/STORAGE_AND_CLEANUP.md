# EventForge — Storage Audit & Safe Cleanup Guide

## Measured Disk Consumption (Phase 6A Audit)

Measured on the local Ubuntu 26.04 development machine (`326G` root partition, `14G` / `4%` free prior to cleanup):

| Path / Category | Measured Size | Classification | Safe to Regenerate? |
| :--- | ---: | :--- | :--- |
| `workers/rust/target/` | `3.3 GB` | Reproducible Rust Cargo build artifacts (`debug/` + `release/`) | Yes (`make rust-build`) |
| `.bin/` | `296 MB` | Local CLI tools (`sqlc`, `kubectl`, `k3d`, `helm`, `tofu`, `k6`) | Yes (re-downloadable) |
| `apps/web/node_modules/` | `229 MB` | Frontend dependencies | Yes (`pnpm install`) |
| `backend/bin/` | `178 MB` | Compiled Go binaries (`api`, `publisher`, `worker`, `migrate`, `bench`) | Yes (`make build-backend`) |
| `sdks/typescript/node_modules/` | `26 MB` | TypeScript SDK dev dependencies | Yes (`pnpm install`) |
| `.data/` | `12 MB` | Persistent local artifact storage | **NO — User/App Data** |
| `cli/bin/` | `9.4 MB` | Compiled Go CLI binary | Yes (`make cli-build`) |
| `apps/web/dist/` | `1.3 MB` | Production Vite bundle | Yes (`make build-web`) |
| `docs/` | `444 KB` | Required source documentation & 83 learning modules | **NO — Source** |
| Docker Build Cache | `11.3 GB` | Reproducible Docker layer build cache | Yes (`docker builder prune`) |
| Docker Images (all) | `18.43 GB` | Cached base & optional profile images | Yes (re-pullable) |
| Docker Volumes | `579.9 MB` | Persistent PostgreSQL & RabbitMQ data | **NO — Persistent Data** |

## Safe, Targeted Cleanup Commands (Manual Opt-In Only)

EventForge **never** runs destructive cleanup automatically. When you want to reclaim disk space safely without losing any database or artifact data:

```bash
# 1. Reclaim ~11 GB of Docker build cache (preserves all images, containers, and volumes)
docker builder prune --filter "until=24h"

# 2. Reclaim ~2.5 GB of Rust debug build artifacts while keeping the release binary
rm -rf workers/rust/target/debug

# 3. Remove stopped EventForge optional profile containers (preserves volumes)
docker compose --profile cache --profile streaming --profile monitoring --profile tracing --profile aws rm -s

# 4. Inspect disk space after cleanup
df -h .
docker system df
```

## Kubernetes Disk-Pressure Protection
`make k8s-create` runs `scripts/k8s-preflight.sh` before starting `k3d` and uses **default safe kubelet eviction thresholds** (no weakened `eviction-hard` override). Ensure at least **15% free disk space** (or clear Docker build cache above) before running local Kubernetes labs so `kubelet` does not apply a `DiskPressure` taint.
