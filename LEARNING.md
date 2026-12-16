# EventForge — Learning Guide

EventForge was built so you can read every line of a real distributed background job platform, break it on purpose, measure its bottlenecks, and explain every design decision confidently in senior backend & system design interviews.

## Recommended Study Order

| # | Module | Core Focus |
|---|---|---|
| 00 | [`docs/learning/00_project_overview.md`](./docs/learning/00_project_overview.md) | System mental model, process boundaries, data flow |
| 01 | [`docs/learning/01_go_fundamentals.md`](./docs/learning/01_go_fundamentals.md) | Structs, interfaces, errors, `context.Context`, packages |
| 02 | [`docs/learning/02_advanced_go_concurrency.md`](./docs/learning/02_advanced_go_concurrency.md) | Goroutines, channels, semaphores, `WaitGroup`, graceful shutdown, `-race` |
| 03 | [`docs/learning/03_http_servers_and_apis.md`](./docs/learning/03_http_servers_and_apis.md) | Chi router, middleware, HTTP 202, multipart sniffing, streaming downloads |
| 04 | [`docs/learning/04_postgresql_and_sqlc.md`](./docs/learning/04_postgresql_and_sqlc.md) | Schema design, JSONB, partial indexes, `sqlc`, Goose migrations |
| 05 | [`docs/learning/05_database_transactions.md`](./docs/learning/05_database_transactions.md) | ACID, `pgx` transactions, `FOR UPDATE SKIP LOCKED`, MVCC |
| 06 | [`docs/learning/06_rabbitmq_fundamentals.md`](./docs/learning/06_rabbitmq_fundamentals.md) | Exchanges, durable queues, publisher confirms, prefetch, manual ack |
| 07 | [`docs/learning/07_worker_pools.md`](./docs/learning/07_worker_pools.md) | Bounded concurrency, heartbeats, lease renewal, abandoned-lease reaper |
| 08 | [`docs/learning/08_transactional_outbox.md`](./docs/learning/08_transactional_outbox.md) | Solving the dual-write problem atomically |
| 09 | [`docs/learning/09_delivery_guarantees.md`](./docs/learning/09_delivery_guarantees.md) | At-least-once vs at-most-once vs why "exactly-once" is a myth |
| 10 | [`docs/learning/10_idempotency.md`](./docs/learning/10_idempotency.md) | `Idempotency-Key`, canonical request hashing, `409 Conflict`, fenced writes |
| 11 | [`docs/learning/11_server_sent_events.md`](./docs/learning/11_server_sent_events.md) | SSE vs WebSockets, PostgreSQL `LISTEN/NOTIFY`, `Last-Event-ID` replay |
| 12 | [`docs/learning/12_docker_compose.md`](./docs/learning/12_docker_compose.md) | Multi-stage builds, healthchecks, named volumes, localhost isolation |
| 13 | [`docs/learning/13_system_design.md`](./docs/learning/13_system_design.md) | Scaling bottlenecks, backpressure, polyglot Rust workers, trade-offs |
| 14 | [`docs/learning/14_performance_testing.md`](./docs/learning/14_performance_testing.md) | Acceptance vs completion throughput, p50/p95 latencies, interpreting benchmarks |
| 15 | [`docs/learning/15_interview_preparation.md`](./docs/learning/15_interview_preparation.md) | Whiteboard walkthroughs, deep-dive Q&A, failure-mode questions |

## Practical Labs & Practice
- **Guided Labs**: [`docs/learning/HANDS_ON_LABS.md`](./docs/learning/HANDS_ON_LABS.md) — 10 reproducible experiments (queue buildup, scaling workers, duplicate requests, killing workers mid-flight, SQL inspection).
- **Practice Exercises (No Spoilers)**: [`docs/learning/EXERCISES.md`](./docs/learning/EXERCISES.md)
- **Reference Solutions**: [`docs/learning/SOLUTIONS.md`](./docs/learning/SOLUTIONS.md)
