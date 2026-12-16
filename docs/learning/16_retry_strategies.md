# 16 — Retry Strategies: Exponential Backoff, Full Jitter & Failure Classification

## The Problem Being Solved
Naive retries fail in two opposite ways: retrying permanent errors (like a corrupt PNG) wastes CPU forever, while retrying transient errors at fixed intervals causes synchronized "thundering herd" retry storms that knock recovering dependencies back down.

## How EventForge Implements Retries (`backend/internal/retry/policy.go`)
1. **Failure Classification (`ClassifyError`)**:
   - `validation` / `permanent` → **Never retry**; move straight to `dead_lettered`.
   - `cancelled` → **Never retry**; respect user cancellation.
   - `transient` / `timeout` / `worker_loss` → **Retryable** up to `max_attempts` (default 5).
2. **Exponential Backoff with Full Jitter**:
   $$\text{cap} = \min(\text{maxDelay}, \text{initialDelay} \times \text{multiplier}^{\text{attempt}-1})$$
   $$\text{delay} = \text{UniformRandom}[0, \text{cap}]$$
   Using AWS's Full Jitter formula spreads retries evenly across time so 500 failed jobs never hammer storage simultaneously.
3. **Durable PostgreSQL Scheduling (Not `time.Sleep`)**:
   Instead of sleeping inside a worker goroutine (which wastes concurrency slots and loses the retry on restart), `Worker.finalizeJob` updates `status = 'retry_wait', next_retry_at = $6` and acks RabbitMQ. `OutboxPublisher.ProcessDueRetries` polls `idx_jobs_retry_wait_due` (`WHERE status = 'retry_wait' AND next_retry_at <= NOW() FOR UPDATE SKIP LOCKED`), bumps `attempt_generation`, and re-enqueues via the outbox!
4. **Deterministic Testing**: `Policy.NextRetryAt` accepts injectable `Clock` and `Rand` interfaces (`policy_test.go`).

## Practical Experiment
Run `cd backend && go test -v ./internal/retry/...` and inspect `TestFullJitterBoundariesAndCap`.

## Exercise
Open `backend/internal/retry/policy.go`. Write a small Go test asserting that `attempt = 20` with `InitialDelayMs = 2000`, `BackoffMultiplier = 2.0`, `MaxDelayMs = 60000` never overflows `float64` or exceeds `60s`.
