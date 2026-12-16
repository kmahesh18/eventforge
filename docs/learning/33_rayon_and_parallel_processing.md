# 33 — Rayon and Bounded CPU Parallelism

## Simple Explanation
**Rayon** is Rust's data-parallel work-stealing thread pool designed for CPU-bound computation (image decoding, resampling, hashing, analytics). Unlike Tokio (optimized for I/O), Rayon threads run tight CPU loops without yielding.

## Why It Exists in EventForge
If our Rust worker decoded 4K PNGs directly on Tokio threads, RabbitMQ heartbeats and PostgreSQL lease renewals would stall, causing false lease expirations! Instead, `WorkerRuntime` creates a **bounded `rayon::ThreadPool`** (`RAYON_THREADS`, default `min(CPUs, 4)`) and bridges async Tokio to sync Rayon with a `tokio::sync::oneshot` channel.

## Go / C++ Comparison
- **C++**: Similar to Intel TBB or OpenMP thread pools, but without data races.
- **Go**: Go's single `GOMAXPROCS` scheduler handles both I/O and CPU; Rust explicitly separates the I/O executor (Tokio) from the CPU pool (Rayon) for deterministic tail latency.

## Actual EventForge Files
- `workers/rust/src/runtime/mod.rs`:
  - `rayon::ThreadPoolBuilder::new().num_threads(cfg.rayon_threads).thread_name(|idx| format!("eventforge-rayon-{idx}")).build()?`
  - `execute_job_with_timeout`: spawns `execute_sync(&job_type, &ctx)` onto `rayon_pool` and awaits `tokio::time::timeout(..., res_rx)`.

## Common Mistakes & Debugging
- Using the global Rayon pool (`rayon::spawn`) without bounding thread count on a multi-worker laptop — causes CPU oversubscription when running 2+ worker processes! Always construct an explicit bounded `ThreadPool`.

## Practical Experiment
Start the Rust worker with `RAYON_THREADS=1` vs `RAYON_THREADS=4` and run `make benchmark-rust` to observe how Rayon thread count affects `image.resize` throughput.

## Interview Questions
1. **How do you bridge Tokio and Rayon without blocking Tokio?** Create a `tokio::sync::oneshot::channel()`, call `rayon_pool.spawn(move || { let res = compute(); let _ = tx.send(res); })`, and `.await` the `rx` receiver on Tokio.

## Independent Exercise
Inspect `workers/rust/src/runtime/mod.rs` and trace what happens when `tokio::time::timeout` fires while Rayon is still running (note `cancelled.store(true, Ordering::Relaxed)` and cooperative cancellation checkpoints in `checksum.rs` and `image_ops.rs`).
