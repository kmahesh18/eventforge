# EventForge — Phase 3 Cross-Runtime Test Report

- **Date**: 2026-12-14
- **Scope**: Go Backend (`go test -race`), Rust Worker (`cargo fmt/clippy/test`), Frontend (`tsc/eslint/vitest/vite`), Shared Contracts (`contracts/examples/`), Live Mixed-Runtime Verification (`scripts/test-mixed-runtime.sh`), and Isolated Containerized Mixed-Runtime Docker Compose Stack.

## Automated Test Matrix

| Suite | Command | Result | Details |
|---|---|---|---|
| Go Vet & Race Tests | `cd backend && go vet ./... && go test -race ./...` | **PASS** | All 7 test packages passed (`handlers`, `httpapi`, `integration`, `jobs`, `queue`, `retry`, `storage`), including SSE `stream.sync` out-of-order commit regression test. |
| Shared Contract Tests (Go) | `cd backend && go test -v ./internal/queue -run TestSharedContract` | **PASS** | Decodes & round-trips `contracts/examples/job_message_v2.json` and validates all 12 runtime/priority routing keys. |
| Shared Contract Tests (Rust) | `cd workers/rust && cargo test decodes_shared_` | **PASS** | Decodes `job_message_v2.json` and `execution_result_v1.json`. |
| Rust Format & Clippy | `cd workers/rust && cargo fmt --check && cargo clippy --all-targets -- -D warnings` | **PASS** | 0 formatting diffs, 0 clippy warnings. |
| Rust Unit & Handler Tests | `cd workers/rust && cargo test` | **PASS** | Storage path-traversal rejection, atomic writes, full-jitter bounds, SHA-256/BLAKE3 vectors, resize/convert/compress/thumbnail/transform, `dataset.inspect` duplicate & corruption detection, cooperative cancellation. |
| Frontend Checks & Build | `cd apps/web && pnpm typecheck && pnpm lint && pnpm test && pnpm build` | **PASS** | 0 TS errors, 0 ESLint warnings/errors, 6/6 Vitest tests passed, production bundle built in 1.85s. |

## Live Cross-Runtime Verification (`scripts/test-mixed-runtime.sh`)

Executed against live Go API + Publisher + `go-worker-local-1` + `rust-worker-local-1` (`--release`):

1. **Polyglot Worker Registration**: Both `go` (`1 online`) and `rust` (`1 online`) registered in PostgreSQL with distinct capabilities and live RSS memory telemetry. **PASS**
2. **Byte-for-Byte SHA-256 Parity**: Same uploaded artifact hashed by `sha256sum`, Go worker, and Rust worker produced identical digest `f05f58fad56113885b7221b33c51fc2fb07ab562bb022100df87df9d3f47ae41` with `executed_runtime="go"` and `executed_runtime="rust"`. **PASS**
3. **Rust-Only Auto Routing (`file.blake3`)**: Submitted with `requested_runtime="auto"`, routed automatically to `jobs.dispatch.rust.normal` without hitting Go workers, completed with `executed_runtime="rust"`. **PASS**
4. **Unsupported Runtime Rejection**: Submitting `csv.analyze` with `requested_runtime="rust"` rejected at API admission with **HTTP 422**. **PASS**
5. **Go Submit → Rust Execute → Go API Download**: `image.resize` executed on Rust produced a valid 17,715-byte PNG downloaded via Go API `/api/v1/artifacts/{id}/download`. **PASS**
6. **Rust-Native Image Operations**: `image.thumbnail` (128px) and `image.transform` (rotate 90 + grayscale) succeeded end-to-end. **PASS**
7. **Rust `dataset.inspect`**: Inspected uploaded duplicate images, detected `duplicate_groups=1`, and emitted downloadable `dataset_manifest.json` + `dataset_manifest.csv` (3 lines). **PASS**

## Bugs Caught & Fixed During Real Cross-Runtime Testing
1. **PostgreSQL column name alignment**: Rust SQLx initially referenced `active_jobs`/`supported_job_types`/`size_bytes`/`last_error_class`; aligned to EventForge's exact schema (`current_jobs`, `supported_types`, `byte_size`, `failure_class`).
2. **`lapin` AMQP URI trailing slash quirk**: `amqp091-go` treats `amqp://.../` as default vhost `/`, whereas `lapin` interprets a bare trailing `/` as empty vhost `""`. Added URL normalization in `workers/rust/src/broker/mod.rs`.
3. **RabbitMQ topology parity**: Aligned Rust default exchange (`eventforge.exchange`, `Direct`), DLX (`eventforge.exchange.dlx`), and DLQ (`eventforge.jobs.dlq`) with `backend/internal/queue/rabbitmq.go`.
4. **SSE `stream.sync` reconciliation**: Added bounded 4096-entry FIFO ring buffer + `stream.sync` event on SSE connect/reconnect and updated both frontend `useEventStream.ts` and Go integration regression test.
