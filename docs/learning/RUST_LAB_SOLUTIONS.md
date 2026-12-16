# EventForge — Rust Hands-On Lab Solutions

Reference solutions for `RUST_HANDS_ON_LABS.md`.

### Lab 1
```bash
printf 'fn main() { println!("EventForge Rust Lab"); }\n' > /tmp/ef_hello.rs
rustc /tmp/ef_hello.rs -o /tmp/ef_hello_debug
rustc -O /tmp/ef_hello.rs -o /tmp/ef_hello_opt
ls -lh /tmp/ef_hello_* && /tmp/ef_hello_opt
```

### Lab 2 (Ownership Move)
Pass `&str` instead of `String` so ownership stays with the caller:
```rust
fn inspect(s: &str) { println!("len={}", s.len()); }
fn main() {
    let s = String::from("eventforge");
    inspect(&s);
    println!("still valid: {s}");
}
```

### Lab 3 (Borrowing Scope)
Finish reading `first` before mutating `vec`:
```rust
let mut v = vec![10, 20, 30];
let first = v[0]; // Copy i32, or finish using &v[0] before v.push(42)
println!("{first}");
v.push(42);
```

### Lab 4–8
- Lab 4: See `run_sha256` in `workers/rust/src/handlers/checksum.rs` (`[0u8; 64 * 1024]` stack buffer, constant memory).
- Lab 5: `fs::rename` within the same filesystem directory is atomic on POSIX, so readers never observe half-written artifacts.
- Lab 6: `tokio::select! { biased; ... }` checks shutdown before accepting new deliveries, mirroring Go's `select` with priority check.
- Lab 7: Blocking a Tokio worker thread with 50ms PNG decoding starves AMQP heartbeats and lease renewals; `rayon_pool.spawn` isolates CPU work.
- Lab 8: `make test-contracts` verifies both `backend/internal/queue/contract_test.go` and `workers/rust/src/contracts/mod.rs`.

### Lab 9–14
- Lab 9–12: Commands are directly verified against `make dev-mixed`, `scripts/test-mixed-runtime.sh`, and `make benchmark-compare`.
- Lab 13: `tokio::signal::unix::SignalKind::terminate()` flips the `watch::Sender<bool>` channel, breaking the receive loop and waiting up to 15s for `JoinSet` tasks to commit before marking `status = 'offline'`.
- Lab 14: After `kill -9`, `lease_expires_at` passes and `Database::reap_expired_leases` re-enqueues the job via `outbox_events` with `attempt_generation = attempt_generation + 1`. Any late response from the old lease is rejected by `WHERE status = 'running' AND lease_token = $2`.

### Lab 15 (`file.linecount` Handler Sketch)
```rust
use std::io::{BufRead, BufReader};
use serde_json::json;

pub fn run_linecount(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = ctx.input_artifact.as_ref().ok_or_else(|| {
        HandlerError::validation("MISSING_INPUT_ARTIFACT", "input_artifact_id required")
    })?;
    let reader = BufReader::new(ctx.store.open(&art.storage_key)?);
    let (mut lines, mut words, mut bytes) = (0u64, 0u64, 0u64);
    for line in reader.lines() {
        let l = line?;
        lines += 1;
        words += l.split_whitespace().count() as u64;
        bytes += l.len() as u64 + 1;
    }
    Ok(HandlerOutput {
        result: json!({ "lines": lines, "words": words, "bytes": bytes, "runtime": "rust" }),
        primary_output: None,
        extra_outputs: Vec::new(),
    })
}
```
Register `"file.linecount"` in `SUPPORTED_JOB_TYPES` and `execute_sync` in `workers/rust/src/handlers/mod.rs`, and add its `JobTypeSpec` in `backend/internal/handlers/rust_specs.go`.
