# 35 — Rust PostgreSQL & `sqlx`

## Simple Explanation
`sqlx` is a pure-Rust async SQL toolkit with built-in connection pooling (`PgPool`), transactions (`pool.begin().await`), and struct mapping (`#[derive(FromRow)]`).

## Why It Exists in EventForge
PostgreSQL is EventForge's single source of truth. Both Go (`pgx` + `sqlc`) and Rust (`sqlx`) execute the exact same fenced state transitions (`claim_job`, `renew_lease`, `complete_job_success`, `schedule_job_retry`, `dead_letter_job`, `reap_expired_leases`) against the same tables.

## Go (`pgx`/`sqlc`) vs Rust (`sqlx`)
- `sqlc` generates typed Go methods from `.sql` files at codegen time.
- `sqlx` can either verify queries at compile time (`query!` macros needing a live DB or offline `.sqlx/` cache) OR run runtime-bound queries (`sqlx::query` / `sqlx::query_as`) with `#[derive(FromRow)]` — EventForge uses `sqlx::query_as` so Docker multi-stage builds work cleanly without needing a live PostgreSQL instance during `docker build`!

## Actual EventForge Files
- `workers/rust/src/database/mod.rs` — Look at `#[sqlx(rename = "byte_size")] pub size_bytes: i64` on `ArtifactRecord`, and atomic transactions in `claim_job` and `complete_job_success`.

## Common Mistakes & Debugging
- Forgetting `tx.commit().await?` — dropping an uncommitted `sqlx::Transaction` automatically rolls it back (great safety net for error paths, especially when a stale worker is fenced out!).
- Column name drift between Go migrations and Rust queries — always verify against `backend/db/queries/*.sql`.

## Practical Experiment
Run `psql "$DATABASE_URL" -c "SELECT id, runtime, version, current_jobs, jobs_completed, memory_rss_bytes FROM workers ORDER BY last_heartbeat_at DESC LIMIT 5;"` to inspect live Go and Rust rows side-by-side.

## Interview Questions
1. **How does EventForge prevent a slow Rust worker from overwriting a job that was cancelled or reclaimed by a Go worker?** Every completion/failure SQL `UPDATE` includes `WHERE id = $1 AND status = 'running' AND lease_token = $2`. If `rows_affected() == 0`, the Rust worker rolls back the transaction and deletes any output file it wrote.

## Independent Exercise
Trace `Database::reap_expired_leases` in `workers/rust/src/database/mod.rs` and explain why `FOR UPDATE SKIP LOCKED` allows both Go and Rust workers to run reapers concurrently without double-reclaiming the same job.
