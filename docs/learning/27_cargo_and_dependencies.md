# 27 — Cargo, Crates & Dependency Management

## Simple Explanation
`cargo` is Rust's unified build system, package manager, test runner, formatter (`cargo fmt`), linter (`cargo clippy`), and benchmark runner (`cargo bench`).

## Why It Exists in EventForge
Instead of juggling CMake + vcpkg + separate linters, `workers/rust/Cargo.toml` and `workers/rust/Cargo.lock` guarantee reproducible builds locally and inside `infra/docker/Dockerfile.rust-worker`.

## Go / C++ Comparison
- `Cargo.toml` ≈ `go.mod` + `package.json`; `Cargo.lock` ≈ `go.sum` + `pnpm-lock.yaml`.
- Feature flags (e.g., `sqlx = { version = "0.8", default-features = false, features = ["runtime-tokio", "postgres", "uuid", "chrono", "json", "macros"] }`) let you compile only the codecs/drivers you actually use, keeping binary size and compile time small.

## Actual EventForge Files
- `workers/rust/Cargo.toml` — Notice `[profile.release]` (`opt-level = 3`, `lto = "thin"`, `codegen-units = 1`, `strip = "symbols"`) and `[[bench]] name = "handlers_bench"`.
- `infra/docker/Dockerfile.rust-worker` — Uses dummy `src/main.rs` pre-build caching and `CARGO_BUILD_JOBS=4` so a 16 GB laptop doesn't OOM during compilation.

## Common Mistakes & Debugging
- Forgetting `default-features = false` on crates like `image` (pulls in AVIF/TIFF/WebP codecs you don't need).
- Omitting `Cargo.lock` from version control for binaries (binaries SHOULD commit `Cargo.lock` for reproducible deployments).

## Practical Experiment
Run `CARGO_BUILD_JOBS=4 cargo clippy --all-targets -- -D warnings` inside `workers/rust/` and inspect `Cargo.toml` feature flags.

## Interview Questions
1. **What does `lto = "thin"` do in `[profile.release]`?** Enables cross-crate Link-Time Optimization with parallel codegen, giving near-fat-LTO speedups at a fraction of the compile time.

## Independent Exercise
Inspect `ls -lh workers/rust/target/release/eventforge-rust-worker` and compare its stripped release binary size against `backend/bin/worker`.
