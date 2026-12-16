# 36 — Rust Memory Management & Bounded Buffers

## Simple Explanation
Rust allocates values on the **stack** by default and uses deterministic heap containers (`Box<T>`, `Vec<T>`, `String`, `Arc<T>`) that free memory immediately when their last owner goes out of scope — zero stop-the-world GC pauses.

## Why It Exists in EventForge
Processing 100 images in `dataset.inspect` or hashing a 500 MB upload on a 16 GB laptop requires **bounded memory**. In our Phase 3 run, `rust-worker-local-1` used **`56.6 MB`** RSS after 196 jobs compared to **`159.9 MB`** (`MemStats.Sys`) for `go-worker-local-1`.

## Actual EventForge Files
- `workers/rust/src/handlers/checksum.rs` — Fixed stack buffer `let mut buf = [0u8; 64 * 1024];` streams arbitrary file sizes in constant 64 KB RAM.
- `workers/rust/src/handlers/dataset.rs` — Inspects one image at a time inside a loop; each decoded `DynamicImage` is dropped immediately at the end of its iteration, never holding the entire dataset in RAM.
- `workers/rust/src/telemetry.rs` — `current_rss_bytes()` reads `/proc/self/statm` resident pages × 4096 bytes and reports it on every worker heartbeat.

## Common Mistakes & Debugging
- Using `std::fs::read(&path)` on unbounded user uploads (loads entire file into RAM). Always stream with `Read` / `BufReader`.

## Practical Experiment
Watch `mem:` on `http://127.0.0.1:5173/workers` before and after running a 60-job `image.resize` benchmark on both Go and Rust.

## Interview Questions
1. **Why is Rust's RSS often 2–3× lower than Go's for image processing?** Go's GC intentionally keeps heap headroom (`GOGC=100` defaults to ~2× live heap) to amortize collection cost, whereas Rust drops image pixel buffers synchronously as soon as `run_resize` returns.

## Independent Exercise
Inspect `workers/rust/src/handlers/image_ops.rs` and identify the exact line where the decoded `DynamicImage` and resized `DynamicImage` are dropped.
