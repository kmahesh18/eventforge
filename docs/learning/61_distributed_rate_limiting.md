# 61 — Distributed Rate Limiting with Atomic Lua Scripts

## What Problem It Solves
A process-local in-memory token bucket allows `N` replicas to silently multiply a tenant's rate limit by `N`.

## How It Works Internally
`backend/internal/cache/ratelimit.go` executes `tokenBucketLua` atomically inside Valkey:
1. Reads `tokens` and last timestamp `ts` from a Valkey Hash (`HMGET`).
2. Refills tokens based on elapsed milliseconds, capped at `capacity`.
3. Consumes 1 token if `tokens >= 1`, or computes `retry_after` seconds.
4. Persists updated hash + `PEXPIRE` in one indivisible server-side script.
Sensitive subjects (API key IDs, IPs) are hashed with `HashSubject` (SHA-256 prefix) so raw secrets never enter Valkey. If Valkey is unreachable, `DistributedLimiter` falls back to a process-local bucket so auth and API limits never disappear.

## Where It Lives
- Limiter: `backend/internal/cache/ratelimit.go` (`tokenBucketLua`, `DistributedLimiter.Allow`)
- Multi-replica test: `backend/internal/cache/cache_test.go` (`TestValkeyCacheAndMultiReplicaRateLimit`)

## Inspect & Experiment
```bash
make cache-up
cd backend && VALKEY_ADDR=127.0.0.1:6379 go test -v -run TestValkeyCacheAndMultiReplicaRateLimit ./internal/cache/...
```

## Interview Question
Why would doing `GET`, computing tokens in Go, and `SET` fail under concurrency across two API replicas?
