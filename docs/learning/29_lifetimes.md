# 29 — Lifetimes

## Simple Explanation
A lifetime (`'a`) tells the Rust compiler how long a returned reference remains valid relative to its input references — zero runtime cost, purely compile-time verification that references never outlive the data they point to.

## Why It Exists in EventForge
In `workers/rust/src/handlers/image_ops.rs`, `require_input<'a>(ctx: &'a HandlerContext, op: &str) -> Result<&'a ArtifactRecord, HandlerError>` takes TWO borrowed inputs (`ctx` and `op`) and returns a borrowed `&ArtifactRecord`. Without `'a`, the compiler cannot know whether the returned reference lives as long as `ctx` or as long as `op`.

## Go / C++ Comparison
- **C++**: Returning `const Artifact&` from a function taking two references has no compiler check — returning a reference to a temporary is undefined behavior.
- **Go**: Escape analysis moves referenced structs onto the heap automatically (paying GC cost).

## Actual EventForge Files
- `workers/rust/src/handlers/image_ops.rs` (`require_input<'a>`) — Explicit lifetime annotation binding the returned `&'a ArtifactRecord` to `ctx: &'a HandlerContext`.
- `workers/rust/src/database/mod.rs` (`insert_artifact_tx`) — Uses `sqlx::Transaction<'_, sqlx::Postgres>` elided lifetime.

## Common Mistakes & Debugging
- Adding `'static` everywhere to silence lifetime errors. Use `'static` only for data that truly lives for the entire program or is moved into `'static` spawned tasks (`tokio::spawn`).

## Practical Experiment
Temporarily remove `<'a>` from `require_input` in `workers/rust/src/handlers/image_ops.rs`, run `cargo check`, and read the exact `E0106` diagnostic before restoring it.

## Interview Questions
1. **Do lifetimes change how long a value lives at runtime?** No! Lifetimes are purely descriptive annotations that let the borrow checker prove references don't dangle.

## Independent Exercise
Write a function `fn first_non_empty<'a>(a: &'a str, b: &'a str) -> &'a str` and unit test it with two string slices.
