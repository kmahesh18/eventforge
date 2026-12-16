# 34 — Rust RabbitMQ Integration (`lapin`)

## Simple Explanation
`lapin` is the mature async AMQP 0-9-1 client for Rust. EventForge's Rust worker uses `lapin` with manual acknowledgements (`no_ack: false`), channel QoS prefetch (`basic_qos`), dead-letter exchange bindings, and automatic exponential-backoff reconnection.

## Why It Exists in EventForge
Both Go (`amqp091-go`) and Rust (`lapin`) must declare the **exact same 12-queue RabbitMQ topology** (`eventforge.exchange` direct exchange, `eventforge.exchange.dlx`, `eventforge.jobs.dlq`, plus `.critical/.high/.normal/.low` across `auto`, `go`, and `rust` lanes) so either runtime can boot first without `406 PRECONDITION_FAILED`.

## Real Cross-Runtime Gotchas We Caught & Fixed!
1. **AMQP URI trailing slash**: `amqp091-go` treats `amqp://user:pass@127.0.0.1:5672/` as default vhost `"/"`, whereas `lapin` treats a bare trailing `/` as an empty vhost `""` (`530 NOT_ALLOWED - vhost  not found`). Fix in `workers/rust/src/broker/mod.rs`: strip a bare trailing `/` before `Connection::connect`.
2. **Exact exchange & DLX arguments**: Declaring `eventforge.exchange` as `Topic` when Go declared `Direct`, or `x-dead-letter-exchange: eventforge.dlx` when Go declared `eventforge.exchange.dlx`, triggers RabbitMQ `406 PRECONDITION_FAILED`.

## Actual EventForge Files
- `workers/rust/src/broker/mod.rs` — `run_consumer_loop`, `connect_and_consume`, `IncomingDelivery::{ack, nack}`.
- `backend/internal/queue/rabbitmq.go` — Go's matching topology declaration.

## Common Mistakes & Debugging
- Acknowledging a message *before* PostgreSQL commits the job result (violates EventForge's durability invariant!).
- Requeuing poison JSON messages (`nack(requeue: true)`), which causes infinite hot loops. EventForge Nacks malformed JSON with `requeue: false` so RabbitMQ routes it to `eventforge.jobs.dlq`.

## Practical Experiment
Open RabbitMQ Management (`http://127.0.0.1:15672`), inspect `eventforge.jobs.rust.normal` vs `eventforge.jobs.go.normal` vs `eventforge.jobs.normal`, and verify consumer counts match your running workers.

## Interview Questions
1. **Why does EventForge set `basic_qos(prefetch)` on the AMQP channel?** Without prefetch limits, RabbitMQ pushes all queued messages to one worker immediately, causing memory spikes and priority inversion.

## Independent Exercise
Restart the RabbitMQ container (`docker compose restart rabbitmq`) while `make dev-mixed` is running and watch `rust-worker` reconnect automatically in `tmux`.
