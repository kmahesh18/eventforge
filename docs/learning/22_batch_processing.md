# 22 — Batch Processing, Partial Failures & Streaming ZIPs

## The Problem Being Solved
Real users rarely resize one image at a time — they drop 50 product photos and expect parallel execution, honest per-item progress, independent retry of only the 2 files that failed, and one-click download of all 48 successful outputs without blowing up server RAM.

## How EventForge Implements Batches (`backend/internal/jobs/batches.go`)
1. **Atomic Fan-Out (`CreateBatch`)**: Validates every artifact first, then inside ONE PostgreSQL transaction inserts 1 `batches` row + `N` `jobs` + `N` `job_events` + `N` `outbox_events`.
2. **Zero Double-Counting Progress (`GetBatchProgress`)**:
   Instead of incrementing mutable counters (`succeeded_count = succeeded_count + 1`) that drift under retries or concurrent completions, `GetBatchProgress` aggregates live counts directly from `jobs WHERE batch_id = $1` using PostgreSQL `COUNT(*) FILTER (WHERE status = ...)`. It is 100% accurate across restarts!
3. **Partial Failure Semantics**:
   - If 48 succeed and 2 fail, `batch.status` becomes `partial_failure`.
   - `POST /api/v1/batches/{id}/retry-failed` retries **only** `failed` and `dead_lettered` items — never re-running the 48 succeeded jobs!
4. **Bounded-Memory Streaming ZIP (`StreamBatchOutputsZip`)**:
   Streams each succeeded artifact straight into `zip.NewWriter(httpResponseWriter)` via `io.Copy`, sanitizing filenames (`SanitizeZipEntryName`) and disambiguating collisions (`photo.png`, `photo-2.png`).

## Exercise
Inspect `ArchiveZipHandler.Execute` in `backend/internal/handlers/archive_zip.go`. How does `io.Pipe()` let `zip.NewWriter` stream directly into `storage.Store.Put` without buffering the entire ZIP file in RAM?
