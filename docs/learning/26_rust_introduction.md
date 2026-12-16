# 26 — Rust Introduction for Go & C++ Developers

## Simple Explanation
Rust gives you C++-class performance and predictable memory usage (no garbage collector) while preventing data races, use-after-free, and null pointer dereferences **at compile time**.

## Why It Exists in EventForge
EventForge's Go control plane excels at HTTP, SSE, and database orchestration, but CPU-heavy image resizing (`image.resize`) and compression (`image.compress`) benefit from zero-GC native execution. In our Phase 3 benchmarks, the Rust worker achieved **2.23×** higher `image.resize` throughput (`109.4` vs `49.1 jobs/s`) and **~2.8×** lower RSS memory (`56.6 MB` vs `159.9 MB`).

## Go / C++ Comparison
| Concept | C++ | Go | Rust |
|---|---|---|---|
| Memory safety | Manual / smart pointers | Tracing GC | Ownership & Borrow Checker (compile time) |
| Null handling | `nullptr` | `nil` | `Option<T>` (`Some(v)` / `None`) |
| Error handling | Exceptions / codes | `(T, error)` | `Result<T, E>` + `?` operator |
| Concurrency safety | Programmer discipline | `-race` detector (runtime) | `Send` / `Sync` traits (compile time) |

## Actual EventForge Files
- `workers/rust/src/main.rs` — `#[tokio::main] async fn main()` entrypoint and graceful SIGINT/SIGTERM handling.
- `workers/rust/src/lib.rs` — Library module tree (`broker`, `config`, `contracts`, `database`, `error`, `handlers`, `runtime`, `storage`, `telemetry`).

## Small Runnable Example
```rust
fn main() {
    let runtime = "rust";
    let workers: u32 = 4;
    println!("EventForge {runtime} worker ready with {workers} slots");
}
```

## Common Mistakes & Debugging
- Fighting the borrow checker by wrapping everything in `Arc<Mutex<T>>` or calling `.clone()` everywhere. Read compiler hints (`rustc --explain E0382`) — they almost always point to a cleaner data flow.
- Comparing `cargo build` (debug, unoptimized) against Go binaries — always benchmark with `cargo build --release`!

## Practical Experiment
Run `make rust-test` and inspect `workers/rust/src/main.rs` to trace how `watch::channel(false)` broadcasts shutdown across all background tasks.

## Interview Questions
1. **Why doesn't Rust need a garbage collector?** Because ownership rules determine exact drop points at compile time (deterministic RAII like C++, but verified safe).
2. **When should you NOT rewrite a Go service in Rust?** When the workload is I/O- or DB-bound (like our 40 KB `file.checksum` benchmark where Go and Rust performed within ~10% of each other).

## Independent Exercise
Add a `--version` print to `workers/rust/src/main.rs` using `env!("CARGO_PKG_VERSION")` and verify with `cargo run`.
