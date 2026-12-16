# 02 — Advanced Go Concurrency in EventForge

## The Problem Being Solved
A worker must simultaneously:
1. Consume messages from RabbitMQ,
2. Execute up to `N` CPU-heavy jobs in parallel without spawning unbounded goroutines,
3. Renew leases for each running job,
4. Send worker heartbeats to PostgreSQL,
5. Reap expired leases from crashed peers, and
6. Drain all in-flight jobs cleanly when receiving `SIGINT`/`SIGTERM`.

## How It Works Internally in EventForge
Open `backend/internal/worker/worker.go` and inspect `Worker.Run`:
- **Bounded Concurrency Semaphore**: `sem := make(chan struct{}, w.cfg.Concurrency)`. Before spawning a job goroutine, the consumer sends `sem <- struct{}{}`. When the goroutine finishes, `defer func() { <-sem }()` releases the slot.
- **Graceful Shutdown & Drain**: `signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)` cancels `ctx`. The consumer stops fetching new deliveries (`ch.Cancel`), and `w.wg.Wait()` blocks until every in-flight job commits its final state and acks RabbitMQ.
- **Lock-Free Counters**: `activeJobs atomic.Int32` tracks live in-flight work safely across goroutines without a mutex.
- **Detached Context for Finalization**: Inside `handleDelivery`, we pass `dbCtx := context.Background()` to `finalizeJob` so a SIGTERM mid-job doesn't abort the final `COMMIT` right after the image finishes resizing.
- **Lease-Loss Cancellation**: `renewLeaseLoop` runs in a child goroutine per job; if `RenewJobLease` affects `0` rows (e.g. user cancelled the job), it calls `cancelExec()` to stop the handler immediately!

## Node.js / Python Comparison
- Node.js has a single-threaded event loop: CPU-bound image resizing blocks the entire process unless offloaded to Worker Threads.
- Python's GIL limits CPU parallelism across threads (requiring `multiprocessing`).
- Go's M:N scheduler multiplexes thousands of lightweight goroutines (~2 KB stack) across all 16 CPU cores seamlessly.

## Common Mistakes
- **Unbounded goroutine spawning**: `go handle(msg)` without a semaphore or prefetch will OOM a 16 GB laptop when 10,000 images sit in RabbitMQ.
- **Skipping the race detector**: Always run `go test -race ./...` to catch unsynchronized map/field accesses.

## Practical Experiment
Run `make test-race` and inspect `backend/internal/events/hub.go` to see how `sync.RWMutex` protects the SSE `subscribers` map from concurrent reads (`broadcast`) and writes (`Subscribe`/`unsub`).

## Interview Question
**Q: Why does `events.Hub.broadcast` use a non-blocking `select { case ch <- ev: default: }`?**  
**A:** If one browser tab stalls or has a slow network, a blocking channel send while holding `h.mu.RLock()` would freeze event delivery for *every* connected client. Dropping the live push for a full buffer lets that slow client catch up via `Last-Event-ID` replay without hurting other clients.

## Exercise
Trace what happens in `backend/internal/worker/worker.go` when you press `Ctrl+C` while 2 jobs are actively running. Which goroutines exit first, and when is `MarkWorkerOffline` called?
