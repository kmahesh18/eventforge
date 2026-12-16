# EventForge — Rust Hands-On Labs (15 Practical Experiments)

Practice Rust directly against the live EventForge repository. Try each lab yourself first; reference solutions live separately in `docs/learning/RUST_LAB_SOLUTIONS.md`.

> **Shell Tip**: If `cargo` is not in your default PATH, run `export PATH="$HOME/.cargo/bin:$PATH"` first.

---

### Lab 1: Compile a Rust Program Manually (`rustc`)
**Objective**: Compile a standalone `.rs` file without Cargo to understand what Cargo automates.
- Create `/tmp/ef_hello.rs` printing `"EventForge Rust Lab"`.
- Compile with `rustc -O /tmp/ef_hello.rs -o /tmp/ef_hello` and run it.
- Compare binary size with and without `-O`.

### Lab 2: Understand Ownership Move Errors
**Objective**: Trigger and diagnose `E0382: borrow of moved value`.
- Write a `String` variable, pass it by value to a function `consume(s: String)`, then try to `println!("{s}")`.
- Observe `rustc`'s compiler diagnostic and explain why C++ would copy silently while Rust moves by default.

### Lab 3: Fix a Borrowing Error (`&T` vs `&mut T`)
**Objective**: Resolve an aliasing conflict (`E0502`).
- Hold an immutable reference `let first = &vec[0];` while calling `vec.push(42);` and then print `first`.
- Fix it without `.clone()` by narrowing the borrow scope (Non-Lexical Lifetimes).

### Lab 4: Implement a Streamed SHA-256 Helper
**Objective**: Hash a file using `sha2::Sha256` without loading the file into RAM.
- Inspect `workers/rust/src/handlers/checksum.rs` (`run_sha256`).
- Write a 20-line test that hashes a 1 MB buffer in 64 KB chunks and asserts it equals `sha256sum`.

### Lab 5: Read Files Using Bounded Buffers & Path Safety
**Objective**: Verify how `workers/rust/src/storage/mod.rs` prevents path traversal (`../etc/passwd`).
- Run `cd workers/rust && cargo test storage::tests`.
- Explain why `LocalStore::save_reader` writes to `.tmp-<uuid>` and calls `fs::rename`.

### Lab 6: Asynchronous Tasks with Tokio
**Objective**: Spawn two concurrent `tokio::spawn` tasks communicating over `tokio::sync::mpsc::channel(4)` with bounded backpressure.
- Compare `tokio::select!` in `workers/rust/src/runtime/mod.rs` with Go's `select {}`.

### Lab 7: CPU Parallelism with Rayon
**Objective**: Understand why CPU work must NOT run directly on Tokio's async executor.
- Inspect `execute_job_with_timeout` in `workers/rust/src/runtime/mod.rs`.
- Trace how `rayon_pool.spawn` + `tokio::sync::oneshot::channel` bridges async I/O and bounded CPU threads.

### Lab 8: Decode a Real Language-Neutral `JobMessage`
**Objective**: Run shared contract tests in both Go and Rust.
```bash
make test-contracts
```
- Inspect `contracts/examples/job_message_v2.json` and `workers/rust/src/contracts/mod.rs`.

### Lab 9: Start the Rust Worker Independently
**Objective**: Run a second Rust worker and watch it register in PostgreSQL and the `/workers` UI.
```bash
set -a && source .env && set +a
WORKER_ID=rust-lab-2 WORKER_CONCURRENCY=2 RAYON_THREADS=2 ./workers/rust/target/release/eventforge-rust-worker
```
- Open `http://127.0.0.1:5173/workers` and observe its `RUST v0.3.0` badge, capabilities, and live RSS memory.

### Lab 10: Observe RabbitMQ Runtime-Aware Routing
**Objective**: Inspect the 12 queues (`eventforge.jobs.{critical,high,normal,low}`, `.go.*`, `.rust.*`) in RabbitMQ Management (`http://127.0.0.1:15672`).
- Verify `rust-worker-local-1` has consumers on `.rust.*` and shared `.{critical,high,normal,low}`, and **0** consumers on `.go.*`.

### Lab 11: Execute a Rust-Only Operation (`file.blake3`)
**Objective**: Submit a `file.blake3` job with `requested_runtime: "auto"` and confirm automatic Rust routing.
```bash
bash scripts/test-mixed-runtime.sh
```

### Lab 12: Compare Go vs Rust Release Performance
**Objective**: Measure real release-vs-release throughput on `image.resize`, `image.compress`, and `file.checksum`.
```bash
make benchmark-compare
```
- Open `http://127.0.0.1:5173/perf-lab` and compare `image.resize` (CPU-bound) vs `file.checksum` (I/O-bound).

### Lab 13: Stop a Rust Worker Mid-Job (Graceful Drain)
**Objective**: Send `SIGTERM` to `rust-lab-2` while processing a batch and observe graceful in-flight draining and `status = 'offline'` in PostgreSQL.

### Lab 14: Simulate Crash & Observe Lease Recovery
**Objective**: Send `SIGKILL` (`kill -9`) to a worker holding a job lease and watch the lease reaper (`reap_expired_leases`) reclaim the job with `attempt_generation + 1` after `lease_expires_at`.

### Lab 15: Implement a New Rust Job Handler Independently
**Objective**: Add a `file.linecount` handler in `workers/rust/src/handlers/` that streams a text file with `BufReader`, counts lines + bytes + words, registers in `SUPPORTED_JOB_TYPES`, and passes a unit test!
