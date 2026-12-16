# 13 — System Design: Scaling EventForge Beyond a Single Laptop

## The Problem Being Solved
How does EventForge evolve from handling 76 jobs/sec on one laptop to handling 50,000 jobs/sec in production — and where do the bottlenecks move first?

## Bottleneck Analysis (Order of Failure Under Growth)
1. **CPU-Bound Workers (First Bottleneck)**: Image decoding/resampling saturates CPU cores.
   - *Fix*: Scale `cmd/worker` horizontally across machines (or swap in Phase 3 **Rust + Rayon** workers consuming the same RabbitMQ JSON contract).
2. **Local Shared Filesystem (`STORAGE_DIR`)**: Works on one host or NFS, breaks across cloud availability zones.
   - *Fix*: Swap `storage.LocalStore` for an S3-compatible implementation of `storage.Store` (Phase 10) — zero changes needed in handlers or worker logic!
3. **Outbox Polling & PostgreSQL Write IOPS**: At tens of thousands of jobs/sec, `outbox_events` polling and `job_events` writes saturate a single primary DB.
   - *Fix*: Batch outbox relays, partition `job_events` by time, archive completed jobs, or migrate outbox capture to WAL-based CDC (Debezium).
4. **PostgreSQL `LISTEN/NOTIFY` Fan-Out**: Single-primary `NOTIFY` doesn't scale across 100 API replicas.
   - *Fix*: Bridge `events.Hub` onto Valkey Pub/Sub or Kafka (Phase 7) behind the same `Hub` interface.
5. **Noisy Neighbor / Head-of-Line Blocking**: One tenant submitting 10,000 slow jobs delays everyone else.
   - *Fix*: Per-type / priority queues and token-bucket rate limiting (Phase 2).

## Why We Kept Phase 1 Simple
Every interface in EventForge (`storage.Store`, `queue.Publisher`, `queue.Consumer`, `handlers.Handler`) is a clean seam — we did *not* prematurely deploy Kafka, Redis, or Kubernetes before measuring a real baseline.

## Interview Question
**Q: Why did EventForge pass only `job_id` through RabbitMQ instead of the entire image binary?**  
**A:** Claim-Check Pattern! Passing 10 MB images through RabbitMQ exhausts broker RAM, slows disk persistence, and increases network amplification. Storing the blob in `storage.Store` and passing a 120-byte JSON pointer keeps RabbitMQ fast and predictable.

## Exercise
Sketch how a Phase 3 Rust worker binary integrates with Phase 1 EventForge without modifying a single line of `cmd/api` or `cmd/publisher`.
