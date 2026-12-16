# EventForge — Known Limitations & Honest Engineering Boundaries

EventForge is a real, working local distributed system engineered to run 100% free on a 16 GB laptop. The following boundaries are documented honestly:

1. **Delivery Semantics**: EventForge provides **at-least-once** delivery with idempotent/fenced DB transitions—never falsely claiming distributed "exactly-once" execution.
2. **Single-Host Local Infrastructure**:
   - Local Kafka KRaft runs with `replication-factor=1` (no multi-broker failover or ISR shrink testing).
   - Local `k3d` runs single-node (`ReadWriteOnce` PVC works on 1 node; multi-node clusters must set `storage.provider=s3`).
   - LocalStack S3/SQS emulation does not enforce real AWS IAM policies, KMS encryption, or multi-AZ durability.
3. **SQS vs RabbitMQ Parity**: RabbitMQ is the default primary transport supporting 12 priority+runtime routing queues; the SQS adapter (`backend/internal/queue/sqs.go`) implements publish/receive/ack/visibility-extension/DLQ without native multi-lane priority.
4. **Cooperative Cancellation**: Go `context.Context` and Rust cancellation flags stop work at safe checkpoints (e.g., streaming checksum chunks), not instantaneously inside opaque third-party image decoding loops.
5. **Security Scope**: Completed an internal defensive review (`docs/testing/DEFENSIVE_REVIEW.md`), not an independent external penetration test. Production deployments require HTTPS/TLS termination, `Secure` cookies, managed KMS secrets, and DNS-rebinding dialer controls.
6. **GitHub Actions Hosted Verification**: `.github/workflows/ci.yml` mirrors verified local commands (`make test-all`, `helm lint`, `tofu fmt`) but has not been triggered on hosted GitHub runners yet because commits are not pushed automatically.
