# 31 — `Result`, `Option`, `thiserror`, and `anyhow`

## Simple Explanation
Rust has no `null` and no exceptions. Optional values use `Option<T>`, and fallible operations return `Result<T, E>` propagated concisely with `?`.

## Why It Exists in EventForge
In a distributed worker, distinguishing **permanent validation failures** (dead-letter immediately) from **transient storage/network errors** (retry with exponential backoff) is mission-critical. `thiserror` lets us define strongly-typed `HandlerError` variants in library code (`workers/rust/src/error.rs`), while `anyhow::Result` gives ergonomic context in binary startup code (`main.rs`, `config.rs`).

## Go / C++ Comparison
- Go's `if err != nil { return nil, err }` becomes a single `?` operator in Rust, while automatic `#[from]` conversions map `std::io::Error` → `HandlerError::Storage` and `serde_json::Error` → `HandlerError::Json`.

## Actual EventForge Files
- `workers/rust/src/error.rs` — `#[derive(Debug, Error)] pub enum HandlerError` + `failure_class()` inspecting `io::ErrorKind::NotFound` (permanent) vs other I/O errors (transient).
- `workers/rust/src/handlers/checksum.rs` — Uses `.ok_or_else(|| HandlerError::validation(...))?` to reject missing `input_artifact_id`.

## Common Mistakes & Debugging
- Calling `.unwrap()` in production worker code (panicking crashes a task!). Reserve `.unwrap()` for tests and mathematically proven invariants.

## Practical Experiment
Read `workers/rust/src/error.rs` and trace how `HandlerError::failure_class()` maps every error kind to `contracts/errors/failure-classes.json`.

## Interview Questions
1. **When do you use `thiserror` vs `anyhow`?** `thiserror` for structured domain/library errors callers match on (`HandlerError`); `anyhow` for application boundaries (`main.rs`) where errors are logged and exited.

## Independent Exercise
Add a `HandlerError::UnsupportedFormat(String)` variant using `#[error("unsupported format: {0}")]` and map it to `FailureClass::Permanent`.
