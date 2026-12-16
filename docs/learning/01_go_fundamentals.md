# 01 — Go Fundamentals in EventForge

## The Problem Being Solved
Distributed infrastructure needs predictable memory usage, fast startup, explicit error handling, and rock-solid concurrency without runtime surprises.

## Core Go Patterns Used in EventForge
1. **Small, Implicit Interfaces**: Look at `backend/internal/storage/storage.go` (`Store`: `Put`, `Open`, `Delete`) and `backend/internal/handlers/registry.go` (`Handler`: `Spec`, `Validate`, `Execute`). Any struct implementing those methods satisfies the interface automatically — no `implements` keyword.
2. **Explicit Error Values & Wrapping (`errors.Is`, `errors.As`)**:
   In `backend/internal/httpapi/server.go`, `handleCreateJob` inspects errors cleanly:
   ```go
   var vErr *handlers.ValidationError
   if errors.As(err, &vErr) {
       s.writeError(w, r, http.StatusUnprocessableEntity, vErr.Code, vErr.Message)
       return
   }
   if errors.Is(err, jobs.ErrIdempotencyConflict) {
       s.writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", err.Error())
       return
   }
   ```
3. **`context.Context` Everywhere**: Every DB query, HTTP handler, RabbitMQ publish, and job handler accepts `ctx context.Context` as its first argument so timeouts, HTTP client disconnects, and SIGTERM shutdowns propagate cleanly.
4. **LIFO `defer` Cleanup**: `defer tx.Rollback(ctx)` right after `pool.BeginTx` guarantees rollback on any early error return, and is a safe no-op after `tx.Commit(ctx)`.

## Python / TypeScript Comparison
- Go has no `try/catch` exceptions: errors are ordinary return values, forcing you to decide at every call site whether to retry, wrap (`fmt.Errorf("...: %w", err)`), or return.
- Go `internal/` packages are compiler-enforced private modules: external Go repositories cannot import `github.com/kmahesh18/eventforge/backend/internal/...`.

## Common Mistakes
- **Forgetting `defer` order is LIFO**: In our own `integration_test.go`, putting `defer cancel()` *before* `defer pool.Close()` caused `pool.Close()` to hang waiting for the `LISTEN` goroutine until the 45s timeout! Moving `defer cancel()` *after* `defer pool.Close()` dropped test time from 46s to 1.8s.
- **Ignoring `io.ReadCloser.Close()`**: Leaks file descriptors under load.

## Practical Experiment
Run `cd backend && go vet ./...` and inspect `backend/internal/handlers/registry.go`. Notice how `Registry` uses `sync.RWMutex` so concurrent worker goroutines can read handlers without blocking each other.

## Interview Question
**Q: When should you use `errors.Is` vs `errors.As`?**  
**A:** Use `errors.Is` to match a sentinel error value (like `pgx.ErrNoRows` or `jobs.ErrIdempotencyConflict`) anywhere in a wrapped error chain. Use `errors.As` to extract a typed error struct (like `*handlers.ValidationError` or `*pgconn.PgError`) so you can inspect its fields (e.g., `pgErr.Code == "23505"`).

## Exercise
Read `backend/internal/storage/storage.go` and explain why `Put` writes to `os.CreateTemp` followed by `os.Rename` instead of writing directly to the final path.
