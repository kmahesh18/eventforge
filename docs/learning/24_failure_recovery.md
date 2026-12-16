# 24 — Failure Recovery & Chaos Testing

## The Problem Being Solved
Reliability guarantees that have never been tested under failure are just wishes. Every recovery path in EventForge is backed by deterministic tests and a dev-only failure lab.

## Failure Matrix Verified in EventForge
| Failure Mode | Mechanism | Verification |
|---|---|---|
| Transient handler error | `retry_wait` + full jitter + durable scheduler | `TestPhase2RetriesDeadLettersBatchesAndZipDownload` |
| Permanent / validation error | Immediate `dead_lettered` (0 wasted retries) | `TestPhase2RetriesDeadLettersBatchesAndZipDownload` |
| Cooperative timeout | `context.WithTimeout` → `failure_class=timeout` | `TestPhase2RetriesDeadLettersBatchesAndZipDownload` |
| Worker crash / expired lease | `ReapExpiredLeases` + `attempt_generation++` | `TestEndToEndLifecycleIdempotencyDuplicatesAndRecovery` |
| Duplicate RabbitMQ delivery | Idempotent `ClaimJob` + `attempt_generation` guard | `TestEndToEndLifecycleIdempotencyDuplicatesAndRecovery` |
| Out-of-order PG SSE commits | `seen` seq set + 64-seq lookback replay | `TestSSEConcurrentOutOfOrderCommitRegression` |
| RabbitMQ restart | Outbox buffers in PG; publisher/consumer reconnect | Verified in Lab 5 (`TEST_IT_YOURSELF.md`) |
| Container restart | Named Docker volumes + migrations | Verified via `eventforge_verify` Docker restart test |

## Why `ENABLE_FAILURE_LAB=true` Is Disabled by Default
Fault injection (`debug.chaos` in `backend/internal/handlers/chaos_lab.go`) is strictly opt-in via environment variable so production/default instances never expose chaos endpoints.
