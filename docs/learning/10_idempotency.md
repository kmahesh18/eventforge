# 10 — Idempotency & Conflict Detection

## The Problem Being Solved
A mobile client or webhook sender submits `POST /api/v1/jobs`, the API commits the job to PostgreSQL, and then the Wi-Fi drops before the HTTP `202` response reaches the client. The client retries. Without idempotency, EventForge creates a **second duplicate job**.

## How EventForge Implements Idempotency (`backend/internal/jobs/state.go`, `service.go`)
1. Client supplies an optional `Idempotency-Key` HTTP header (or `idempotency_key` JSON field).
2. `ComputeRequestHash` canonicalizes `(type, input_artifact_id, payload)` by unmarshaling and re-marshaling JSON (Go's `encoding/json` sorts map keys alphabetically!), then computes its SHA-256 digest.
3. PostgreSQL enforces `idempotency_key TEXT UNIQUE` on the `jobs` table.
4. When a request arrives with an existing `idempotency_key`:
   - **Same `request_hash`**: Returns the original job with `200 OK` and header `Idempotency-Replayed: true`.
   - **Different `request_hash`**: Returns `409 Conflict` (`IDEMPOTENCY_CONFLICT`) so accidental key reuse never silently ignores new parameters!
5. **Race-Safe Concurrent Duplicates**: Even if two identical requests arrive at the exact same millisecond and both pass the initial `SELECT`, PostgreSQL's `UNIQUE` index raises error code `23505` on the second `INSERT`, which `CreateJob` catches and cleanly resolves by returning the winning row.

## Practical Experiment
In the Playground, enter `my-idem-key-1`, upload an image, and submit. Submit a second time with the exact same parameters (replayed!), then change `width` to `300` and submit with the same key — observe `IDEMPOTENCY_CONFLICT` (`409`).

## Interview Question
**Q: Why do we hash the canonicalized JSON payload instead of the raw HTTP request bytes?**  
**A:** Two semantically identical retries might format whitespace or JSON key order differently (`{"a":1,"b":2}` vs `{"b": 2, "a": 1}`). Canonicalizing before SHA-256 prevents false `409 Conflict` errors.

## Exercise
Read `TestComputeRequestHashCanonical` in `backend/internal/jobs/state_test.go` and trace how `CreateJob` handles `pgErr.Code == "23505"` in `backend/internal/jobs/service.go`.
