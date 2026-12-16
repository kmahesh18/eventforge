# 20 — Backpressure & Bounded Queues

## The Problem Being Solved
Queues absorb short bursts, but an **unbounded** queue is a ticking time bomb: if producers sustain 200 jobs/sec while workers finish 80 jobs/sec, the queue grows until disk or RAM runs out and the entire system collapses.

## Four Layers of Backpressure in EventForge
1. **Admission Cap (`MAX_PENDING_JOBS=5000`)**: `Service.CheckBacklogCapacity` counts `pending + queued + retry_wait` jobs in PostgreSQL and returns `429 Too Many Requests` (`QUEUE_BACKLOG_FULL`) with `Retry-After: 5` when the backlog is full.
2. **Upload & Batch Bounds**: `MAX_UPLOAD_BYTES` (25 MB), `MAX_BATCH_FILES` (100), `MAX_IMAGE_PIXELS` (40M px), and `MAX_IMAGE_DIMENSION` (10,000 px) reject oversized payloads at the edge before decoding.
3. **Broker Prefetch QoS (`ch.Qos(prefetch, 0, true)`)**: RabbitMQ stops pushing messages to a worker once it has `prefetch` unacknowledged deliveries in flight.
4. **Worker Concurrency Semaphore (`sem := make(chan struct{}, concurrency)`)**: Caps simultaneous CPU-bound goroutines so memory stays predictable on a 16 GB laptop.

## Exercise
Explain what happens in EventForge if you set `MAX_PENDING_JOBS=10`, pause all workers, and submit 15 jobs via `curl`. Which HTTP status code and JSON error code do jobs 11–15 receive?
