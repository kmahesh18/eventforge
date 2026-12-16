# 53 — Designing Ergonomic Python SDKs

## Why It Matters
A great Python SDK feels native to Python developers: modern `pyproject.toml`, zero surprise dependencies, full type hints, typed exceptions, and fluent `job.wait().download(...)` ergonomics.

## Core Concept
`sdks/python/` packages `eventforge` with zero mandatory third-party runtime dependencies (built on Python's `urllib.request`, `dataclasses`, and `typing`):
- **Namespaced Resources**: `client.artifacts`, `client.jobs`, `client.batches`, `client.workflows`.
- **Fluent Handle**: `JobHandle.wait(timeout=...)` polls with bounded backoff and raises `JobFailedError` or `EventForgeTimeoutError` on failure/timeout, while `JobHandle.download(path)` streams the output artifact to disk.
- **Typed Exceptions**: `EventForgeError`, `AuthenticationError` (401/403), `RateLimitError` (429), `ConflictError` (409).

## Where It Lives in EventForge
- Package Config: `sdks/python/pyproject.toml`
- Client: `sdks/python/eventforge/client.py`
- Unit Tests: `sdks/python/tests/test_sdk.py`

## Common Mistakes
- Swallowing HTTP 429 or 5xx responses without raising a typed exception or respecting timeouts.
- Forgetting to set `Content-Type` multipart boundaries properly when uploading binary files.

## Hands-On Experiment
```bash
cd sdks/python && python3 -m unittest discover -s tests -v
```

## Interview Check
- Why is zero-dependency `urllib` + `pyproject.toml` often a strong choice for a lightweight SDK compared to pinning heavy HTTP frameworks?
