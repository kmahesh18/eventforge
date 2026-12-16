# 04 — PostgreSQL Internals, Schema Design & `sqlc`

## The Problem Being Solved
Background job platforms need strict state integrity, fast filtered pagination, tiny hot-path indexes for polling/reaping, and flexible operation-specific payloads — without ORM magic hiding slow queries.

## How EventForge Implements It
- **Schema**: `backend/db/migrations/00001_initial_schema.sql`
- **Queries**: `backend/db/queries/*.sql`
- **Generated Go**: `backend/internal/database/sqlcgen/*.go`

### Why `pgx/v5` + `sqlc` Instead of an ORM?
With `sqlc`, you write real PostgreSQL SQL (using `CHECK` constraints, `JSONB`, `FILTER (WHERE ...)`, `FOR UPDATE SKIP LOCKED`, and `RETURNING *`), and `sqlc` parses your schema and generates compile-time type-safe Go structs and functions. If you misspell a column or mismatch a type, `sqlc generate` or `go build` fails immediately before runtime.

### Partial Indexes (A PostgreSQL Superpower)
Look at `00001_initial_schema.sql`:
```sql
CREATE INDEX idx_outbox_events_pending
    ON outbox_events (id ASC)
    WHERE status = 'pending';

CREATE INDEX idx_jobs_running_lease_expires
    ON jobs (lease_expires_at)
    WHERE status = 'running';
```
Even if `outbox_events` grows to 50 million historical published rows, `idx_outbox_events_pending` only indexes the handful of rows where `status = 'pending'`. It stays tiny in RAM and lightning fast!

### JSONB vs. Normalized Columns
Core scheduling & filtering fields (`status`, `type`, `assigned_worker`, `lease_token`, `created_at`) are first-class typed columns with constraints and indexes. Operation-specific parameters (`width`, `quality`, `target_format`) live in `payload JSONB` so new job types never require altering the `jobs` table!

## Practical Experiment
Run `EXPLAIN (ANALYZE, BUFFERS)` on the pending outbox query:
```bash
source .env
psql "$DATABASE_URL" -c "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM outbox_events WHERE status = 'pending' ORDER BY id ASC LIMIT 50 FOR UPDATE SKIP LOCKED;"
```

## Interview Question
**Q: Why use `UUID` for `jobs.id` but `BIGSERIAL` for `job_events.seq`?**  
**A:** UUIDs prevent enumerable IDs in public URLs (`/jobs/{id}`) and allow client/server generation before insert. `BIGSERIAL` on `job_events.seq` provides a strictly monotonic integer sequence required for SSE `Last-Event-ID` range queries (`WHERE seq > $1 ORDER BY seq ASC`).

## Exercise
Inspect `GetJobStatistics` in `backend/db/queries/jobs.sql`. How does PostgreSQL's `COUNT(*) FILTER (WHERE ...)` compute all 7 status counts in a single table pass?
