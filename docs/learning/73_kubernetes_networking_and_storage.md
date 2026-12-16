# 73 — Kubernetes Networking and Shared Artifact Storage

## What Problem It Solves
Containers inside separate Pods have isolated filesystems. If the API Pod writes an uploaded image to `/tmp`, a Rust Worker Pod on another node cannot read it!

## How It Works Internally
- **Networking**: Every Pod gets its own cluster IP; Services load-balance traffic via `ClusterIP` DNS (`eventforge-api.default.svc.cluster.local`). EventForge never exposes Postgres or RabbitMQ via public LoadBalancers — developers inspect locally via `kubectl port-forward`.
- **Storage**:
  - In single-node `k3d`, EventForge mounts a shared `PersistentVolumeClaim` (`eventforge-artifacts`) at `/data/artifacts`.
  - In multi-node cloud clusters (EKS/GKE), `ReadWriteOnce` volumes cannot mount across nodes — switch to `--set storage.provider=s3` so all Pods share artifacts via S3!

## Where It Lives
- PVC & ConfigMap: `infra/helm/eventforge/templates/configmap-secret.yaml`
- S3 Adapter: `backend/internal/storage/s3.go`

## Interview Question
Why does a `ReadWriteOnce` PVC work in single-node k3d but fail when Pods are scheduled across two separate worker nodes?
