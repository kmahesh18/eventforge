# 19 — Rate Limiting with Token Buckets

## The Problem Being Solved
A buggy client loop submitting 5,000 requests/second can exhaust PostgreSQL connections, fill disk with uploads, and starve interactive UI users.

## How EventForge Implements Rate Limiting (`backend/internal/httpapi/ratelimit.go`)
A **Token Bucket** starts with `capacity = burst` tokens and refills continuously at `rate` tokens/sec:
- Every incoming request consumes 1 token.
- If `tokens >= 1.0`, the request proceeds immediately (allowing short bursts!).
- If `tokens < 1.0`, EventForge responds with **`HTTP 429 Too Many Requests`** and a computed **`Retry-After`** header (`ceil((1 - tokens) / rate)` seconds).

EventForge applies two separate buckets in `server.go`:
1. `apiLimiter` (`API_RATE_LIMIT_RPS=100`, burst `200`) across all REST endpoints.
2. `submitLimiter` (`JOB_SUBMIT_RATE_LIMIT_RPS=40`, burst `80`) specifically guarding `POST /api/v1/jobs` and `POST /api/v1/batches`.

## Local vs. Distributed Rate Limiting
Phase 2 uses an in-memory `sync.Mutex`-protected `TokenBucket` — zero external dependencies, ideal for a single local API server. When scaling to multiple API replicas in Phase 7, a shared **Valkey/Redis** Lua token bucket coordinates limits globally across nodes.

## Exercise
Read `TestTokenBucketAllowAndRefill` in `backend/internal/httpapi/ratelimit_test.go` and explain why token buckets handle bursty UI traffic more gracefully than fixed-window counters.
