# 74 — Scaling, Self-Healing, and Graceful Shutdown

## What Problem It Solves
When a worker Pod crashes mid-job or traffic spikes 3x, the platform must recover automatically without losing jobs or corrupting artifacts.

## How It Works Internally
1. **Self-Healing**: Deleting a Rust worker Pod triggers the Deployment controller to spawn a replacement within seconds. Any in-flight job's PostgreSQL lease expires and is reclaimed safely; fencing tokens reject any zombie completion.
2. **Horizontal Scaling**: `kubectl scale deployment eventforge-rust-worker --replicas=2` or optional `HorizontalPodAutoscaler` (`templates/web.yaml`, `autoscaling.enabled=true`) scales workers on CPU utilization.
3. **Graceful Shutdown**: Kubernetes sends `SIGTERM` and waits `terminationGracePeriodSeconds: 30` so Go and Rust workers finish active jobs before exiting.

## Where It Lives
- Lab walkthrough: `KUBERNETES_LABS.md`
- HPA & Probes: `infra/helm/eventforge/templates/{api,workers,web}.yaml`

## Interview Question
How do EventForge's PostgreSQL fencing tokens complement Kubernetes Pod replacement?
