# 59 — Redis and Valkey Fundamentals

## What Problem It Solves
Relational databases like PostgreSQL excel at durable ACID transactions, but serving high-frequency dashboard aggregates or shared rate-limit counters directly from disk-backed SQL tables adds unnecessary latency and contention.

## How It Works Internally
Valkey (the Linux Foundation open-source successor to Redis) stores key-value structures (strings, hashes, lists, sorted sets) in RAM on a single-threaded event loop, executing atomic commands and Lua scripts in sub-millisecond time without lock contention.

## Why It Is Used in EventForge
EventForge uses `valkey/valkey:8-alpine` (`--profile cache`, capped at `128mb` with `allkeys-lru`) for two optional capabilities:
1. Tenant-scoped cache-aside for read-heavy statistics.
2. Atomic Lua-script distributed rate limiting across multiple API replicas.
PostgreSQL remains authoritative — if Valkey is stopped, EventForge degrades gracefully.

## Where It Lives
- Compose profile: `compose.yaml` (`valkey`, `profiles: ["cache"]`)
- Go client: `backend/internal/cache/valkey.go` (`ValkeyStore`, `NoopStore`)

## Inspect & Experiment
```bash
make cache-up
docker exec eventforge-valkey-1 valkey-cli INFO memory | grep used_memory_human
docker exec eventforge-valkey-1 valkey-cli KEYS 'ef:v1:*'
```

## Trade-Offs & Common Errors
- **Trade-off**: Volatility vs speed — EventForge disables AOF/RDB persistence on Valkey (`--save ""`) because every cached value is reconstructible from PostgreSQL.
- **Common error**: Putting unprefixed keys in Valkey and leaking tenant data across projects.

## Interview Question
Why can single-threaded Valkey serve >100k ops/sec while avoiding mutex contention?
