# 32 — Async Rust and Tokio

## Simple Explanation
Async Rust compiles `async fn` into zero-allocation state machines (`Future`). **Tokio** is the multi-threaded work-stealing runtime that polls those futures on a small pool of OS threads whenever network sockets (PostgreSQL, RabbitMQ) or timers become ready.

## Why It Exists in EventForge
A single Rust worker concurrently manages: (1) RabbitMQ AMQP consumer streams across 8 priority/runtime queues, (2) a worker heartbeat loop, (3) an expired-lease reaper loop, (4) per-job lease renewal loops, and (5) `SIGINT`/`SIGTERM` graceful shutdown — all without dedicating an OS thread to every idle socket.

## Go Comparison
- Go goroutines are stackful and preemptive (the Go runtime moves blocking syscalls onto extra OS threads automatically).
- Tokio tasks are **stackless and cooperative**: a task only yields at `.await` points! Blocking a Tokio thread with synchronous CPU work starves other tasks on that worker thread.

## Actual EventForge Files
- `workers/rust/src/runtime/mod.rs` — Uses `tokio::sync::Semaphore` (bounded concurrency), `tokio::sync::mpsc` (bounded backpressure channel), `tokio::sync::watch` (shutdown broadcast), `tokio::task::JoinSet` (in-flight drain), and `tokio::time::timeout` (per-job execution deadlines).
- `workers/rust/src/main.rs` — `#[tokio::main]` + Unix `SignalKind::terminate()` listener.

## Common Mistakes & Debugging
- Running heavy synchronous CPU code (like PNG decoding) directly inside an `async fn` without offloading to Rayon or `spawn_blocking`.
- Holding a `std::sync::MutexGuard` or `ThreadRng` across an `.await` point.

## Practical Experiment
Inspect `WorkerRuntime::run` in `workers/rust/src/runtime/mod.rs` and trace how `tokio::select! { biased; _ = shutdown.changed() => ..., maybe_delivery = rx.recv() => ... }` guarantees clean shutdown priority.

## Interview Questions
1. **What happens if you call `std::thread::sleep` inside a Tokio `async fn`?** It blocks the underlying OS worker thread, stalling all other Tokio tasks scheduled on that thread. Always use `tokio::time::sleep(...).await`.

## Independent Exercise
Write a small Tokio test using `tokio::time::timeout` that cancels a 5-second sleep after 50ms and asserts `Err(_)` is returned.
