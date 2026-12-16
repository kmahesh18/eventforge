# 81 — Local Infrastructure vs Production Cloud Infrastructure

## What Problem It Solves
Developing against local emulators saves 100% of cloud costs and enables offline iteration, but engineers must know where local emulators diverge from real cloud environments.

## Honest Gaps to Remember
- **LocalStack S3/SQS vs AWS**: Local emulation skips real IAM policy evaluation, VPC endpoint routing, KMS encryption, and cross-AZ replication latency.
- **Single-broker Kafka vs MSK**: Local KRaft (`replication-factor=1`) cannot demonstrate ISR shrink, leader election failover, or rack-aware partition placement.
- **Single-node k3d vs EKS**: Local `k3d` hides cross-node networking latency, `ReadWriteOnce` multi-node attach errors, and cloud LoadBalancer provisioning.

## Where It Lives
- Full comparison table: `CLOUD_ARCHITECTURE.md`
- Resource budget: `docs/operations/RESOURCE_USAGE.md`

## Interview Question
What bugs can pass in a single-node local Kubernetes cluster but fail immediately in a 3-AZ EKS cluster?
