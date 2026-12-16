# 60 — Cache-Aside, Invalidation, and Stampede Protection

## What Problem It Solves
Repeated `GET /api/v1/statistics` calls re-scan job counts in PostgreSQL even when no new jobs were submitted.

## How It Works Internally
1. **Cache-Aside**: Check `ef:v1:proj:<project_id>:statistics` in Valkey. On hit, return immediately (`X-Cache: HIT`). On miss, query PostgreSQL, store JSON with TTL (`CACHE_TTL`, default `15s`), and return (`X-Cache: MISS`).
2. **Invalidation**: `handleCreateJob` explicitly deletes the project's statistics key on write, and `POST /api/v1/infrastructure/cache/invalidate` clears a project prefix via `SCAN + DEL`.
3. **Stampede Protection**: `ValkeyStore.GetOrLoadJSON` wraps misses in `golang.org/x/sync/singleflight` so 50 concurrent cache misses trigger only 1 PostgreSQL query.

## Where It Lives
- Cache & singleflight: `backend/internal/cache/valkey.go` (`GetOrLoadJSON`, `ProjectKey`, `DeletePrefix`)
- Wired endpoint: `backend/internal/httpapi/server.go` (`handleGetStatistics`, `handleCreateJob`)

## Inspect & Experiment
```bash
make cache-up
curl -si http://127.0.0.1:8080/api/v1/statistics | grep -i x-cache
curl -sf http://127.0.0.1:8080/api/v1/infrastructure/cache/stats | jq .
```

## Trade-Offs & Common Errors
- Never cache authorization decisions without synchronous revocation invalidation.
- Always bound TTLs so stale data self-heals even if an invalidation call fails.

## Interview Question
What is a cache stampede (thundering herd), and how does `singleflight` mitigate it?
