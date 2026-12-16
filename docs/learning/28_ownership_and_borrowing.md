# 28 — Ownership and Borrowing

## Simple Explanation
Every value in Rust has **one owner**. When the owner goes out of scope, the value is dropped. You can either **move** ownership, borrow **many immutable references (`&T`)**, or borrow **one mutable reference (`&mut T`)** — never both mutable and immutable at the same time.

## Why It Exists in EventForge
Shared mutable state without synchronization is the #1 source of subtle crashes in concurrent workers. Rust's borrow checker guarantees at compile time that our image buffers, storage paths, and job payloads cannot be mutated concurrently without explicit synchronization (`Arc<AtomicBool>`).

## Go / C++ Comparison
- **C++**: `std::unique_ptr` with `std::move` is optional and use-after-move is UB. In Rust, move semantics are the default and use-after-move is a compile error (`E0382`).
- **Go**: Pointers can be freely aliased across goroutines; you only find races at runtime with `go test -race`.

## Actual EventForge Files
- `workers/rust/src/handlers/image_ops.rs` — `decode_validated_image(ctx: &HandlerContext, art: &ArtifactRecord)` borrows `HandlerContext` immutably without copying file metadata or `LocalStore`.
- `workers/rust/src/runtime/mod.rs` — Notice how `store.clone()` (cheap `Arc`/path clone) and `cancelled.clone()` (`Arc<AtomicBool>`) transfer shared handles into the `rayon_pool.spawn(move || ...)` closure cleanly.

## Small Runnable Example
```rust
fn count_bytes(data: &[u8]) -> usize { data.len() }
fn main() {
    let buf = vec![1u8, 2, 3, 4];
    println!("len = {}", count_bytes(&buf)); // borrowed, not moved
    println!("first = {}", buf[0]);          // still owned here!
}
```

## Common Mistakes & Debugging
- Taking `String` or `Vec<T>` by value in helper functions when `&str` or `&[T]` suffices.
- Holding a non-`Send` value like `rand::thread_rng()` across an `.await` point (we hit and fixed this exact compiler error in `workers/rust/src/runtime/mod.rs` by scoping `let mut rng = rand::thread_rng();` inside `{ ... }` before `.await`!).

## Practical Experiment
In `workers/rust/src/runtime/mod.rs`, inspect lines 320–326 to see how scoping `ThreadRng` satisfies Tokio's `Send` bound.

## Interview Questions
1. **Why can't you hold `&T` and `&mut T` simultaneously?** Prevents iterator invalidation, dangling pointers after vector reallocation, and unsynchronized data races.

## Independent Exercise
Write a function `fn normalize_ext(ext: &str) -> String` that borrows a filename extension without mutating or taking ownership of the caller's string.
