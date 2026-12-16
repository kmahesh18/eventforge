# EventForge — Kubernetes (`k3d`) & Helm Labs

All Kubernetes experiments run inside an isolated local `k3d` cluster named `eventforge-local` using `infra/k8s/.kubeconfig` so your default `~/.kube/config` is never altered.

## Prerequisites
Project-local binaries installed in `.bin/`:
- `.bin/kubectl`
- `.bin/k3d`
- `.bin/helm`

## Step-by-Step Walkthrough
```bash
# 1. Create isolated single-node k3d cluster
make k8s-create

# 2. Lint chart, build local images, import into k3d, and install via Helm
make k8s-deploy

# 3. Inspect pods, services, PVC, and migration job
make k8s-status

# 4. Port-forward API locally (127.0.0.1 only) and verify /readyz
KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl port-forward svc/eventforge-api 18085:8080 &
curl -sf http://127.0.0.1:18085/readyz

# 5. Scale Rust workers to 2 replicas
KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl scale deployment eventforge-rust-worker --replicas=2

# 6. Simulate pod crash and observe Kubernetes self-healing
KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl delete pod -l app.kubernetes.io/component=rust-worker --wait=false
KUBECONFIG=infra/k8s/.kubeconfig .bin/kubectl get pods -l app.kubernetes.io/component=rust-worker

# 7. Perform a rolling Helm upgrade & rollback demonstration
KUBECONFIG=infra/k8s/.kubeconfig .bin/helm upgrade eventforge infra/helm/eventforge -f infra/helm/eventforge/values-local.yaml --set replicas.goWorker=2
KUBECONFIG=infra/k8s/.kubeconfig .bin/helm history eventforge
KUBECONFIG=infra/k8s/.kubeconfig .bin/helm rollback eventforge 1

# 8. Tear down isolated cluster cleanly
make k8s-delete
```

## Single-Node Limitations
In single-node `k3d`, `ReadWriteOnce` PVCs can mount across pods on that single node. In multi-node production clusters (EKS/GKE), set `--set storage.provider=s3` so pods share artifacts via S3-compatible object storage instead of node-local volumes.
