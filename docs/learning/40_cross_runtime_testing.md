# 40 — Cross-Runtime Testing & Contract Verification

## Simple Explanation
In a polyglot system, unit tests inside Go and Rust alone are not enough — you must test **golden wire contracts** shared by both languages AND **live end-to-end mixed-runtime workflows** (Go API → Postgres → RabbitMQ → Rust Worker → Go API Download).

## Why It Exists in EventForge
Cross-runtime testing caught three real integration bugs before Phase 3 shipped:
1. `ExecutionResultEnvelope` schema mismatch against `contracts/examples/execution_result_v1.json`.
2. `lapin` AMQP URI trailing slash vhost parsing difference vs `amqp091-go`.
3. RabbitMQ `eventforge.exchange` (`Direct` vs `Topic`) and `eventforge.exchange.dlx` naming parity.

## Actual EventForge Files
- `contracts/examples/job_message_v2.json` & `execution_result_v1.json` — Shared golden fixtures.
- `backend/internal/queue/contract_test.go` — Go contract tests.
- `workers/rust/src/contracts/mod.rs` — Rust contract tests.
- `scripts/test-mixed-runtime.sh` — 7-step live cross-runtime test suite verifying SHA-256 parity across `sha256sum`, Go, and Rust, plus auto-routing, HTTP 422 rejection, artifact download, and `dataset.inspect`.

## Interview Questions
1. **What is Contract-Driven Development in polyglot systems?** Maintaining versioned schemas and golden JSON fixtures in a shared `contracts/` directory so CI fails immediately if either language breaks serialization compatibility.

## Independent Exercise
Run `make test-contracts && make test-mixed` and inspect how every step verifies cross-runtime invariants.
