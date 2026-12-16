# 30 — Structs, Enums, Pattern Matching & Traits

## Simple Explanation
Rust replaces class inheritance with **structs** (data), **enums** (algebraic sum types where each variant can carry data), **exhaustive `match`**, and **traits** (composable interfaces with zero-cost static dispatch via generics).

## Why It Exists in EventForge
Failure classification (`FailureClass` in `workers/rust/src/error.rs`) is an `enum` with 6 exact variants (`Transient`, `Permanent`, `Validation`, `Cancelled`, `Timeout`, `WorkerLost`). Because `match` is exhaustive, adding a 7th failure class forces the compiler to flag every place that decides retryability!

## Go / C++ Comparison
- **Go**: Uses string constants (`const FailureTransient = "transient"`) + implicit interfaces. The compiler won't catch a missing `switch` case.
- **C++**: Closest equivalent is `std::variant` + `std::visit`, which is far more verbose than Rust's `enum` + `match`.

## Actual EventForge Files
- `workers/rust/src/error.rs` — `enum FailureClass` and `enum HandlerError` (carrying structured fields inside `HandlerError::Classified { code, message, class }`).
- `workers/rust/src/contracts/mod.rs` — `compute_full_jitter_delay<R: Rng>(&self, attempt_number: i32, rng: &mut R)` uses the `Rng` trait so production passes `ThreadRng` while unit tests pass deterministic `StdRng::seed_from_u64(42)`.

## Common Mistakes & Debugging
- Using a catch-all `_ =>` arm when you actually want the compiler to warn you if a new enum variant is added.

## Practical Experiment
Inspect `workers/rust/src/contracts/mod.rs` and notice how `#[derive(Serialize, Deserialize)]` auto-generates JSON codecs via procedural macro traits.

## Interview Questions
1. **Static dispatch (`impl Trait` / `<T: Trait>`) vs dynamic dispatch (`dyn Trait`)?** Static dispatch monomorphizes at compile time (faster, zero vtable, slightly larger binary); `dyn Trait` uses a fat pointer vtable (heterogeneous collections).

## Independent Exercise
Add a `fn retry_hint(&self) -> &'static str` method on `FailureClass` using an exhaustive `match` with no wildcard `_` arm.
