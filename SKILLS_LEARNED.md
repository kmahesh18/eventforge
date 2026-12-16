# Skills Learned Building EventForge (Phases 1 & 2)

A structured map of the senior backend and distributed systems skills practiced in this codebase:

- **Advanced Go**: Small implicit interfaces, `context.Context` timeouts & cancellation propagation, bounded worker-pool semaphores, `sync.RWMutex`, `atomic.Int32`, `io.Pipe` streaming ZIP archives, LIFO `defer` shutdown safety, and `go test -race`.
- **PostgreSQL Internals**: Normalized relational modeling, `JSONB`, partial indexes, `FOR UPDATE SKIP LOCKED`, compare-and-swap fenced updates, `COUNT(*) FILTER (WHERE ...)`, `LISTEN/NOTIFY` triggers, and out-of-order `BIGSERIAL` MVCC visibility.
- **RabbitMQ & Messaging**: Exchanges, bindings, durable queues, persistent messages, publisher confirms, `mandatory` unroutable returns, manual acknowledgements, prefetch QoS, weighted fair priority queues, and Dead-Letter Exchanges (DLX).
- **Distributed Reliability**: Transactional Outbox pattern, at-least-once delivery + idempotent claims, `Idempotency-Key` canonical request hashing (`409 Conflict`), fenced leases (`lease_token`, `attempt_generation`), abandoned-lease reaping, exponential backoff with full jitter, failure classification, and dead-letter replay lineage.
- **API & Real-Time Design**: HTTP `202 Accepted`, token-bucket rate limiting (`429` + `Retry-After`), backpressure admission control, Server-Sent Events with `Last-Event-ID` lookback replay, multipart content sniffing, and streaming downloads.
- **DevOps & Performance**: Multi-stage minimal Dockerfiles, isolated Docker Compose verification, healthchecks, named volume persistence, warm-up benchmarking, and p50/p95/p99 latency analysis.
