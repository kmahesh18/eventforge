# 03 — HTTP Servers & REST APIs with Go & Chi

## The Problem Being Solved
A production-ready API must handle large file uploads safely, enforce timeouts without killing long-lived SSE streams, return structured errors with request IDs, and use semantically accurate HTTP status codes.

## How EventForge Implements It (`backend/internal/httpapi/server.go`)
1. **Standard Library Compatibility**: Chi (`github.com/go-chi/chi/v5`) builds directly on `net/http.Handler`. Middleware composes cleanly with zero framework lock-in.
2. **Route-Scoped Timeouts**: Notice `r.Get("/events/stream", s.handleEventStream)` is mounted *outside* `middleware.Timeout(30 * time.Second)` so SSE streams can stay open for hours while REST endpoints fail fast at 30s.
3. **HTTP `202 Accepted` for Async Jobs**: `POST /api/v1/jobs` returns `202` (not `200`/`201`) because the job has been durably accepted for asynchronous execution, not yet completed.
4. **Safe Multipart Upload & Content Sniffing**:
   - `http.MaxBytesReader` caps total request size (`MAX_UPLOAD_BYTES + 1 MiB`).
   - Instead of trusting the client's `Content-Type` header (which is trivially spoofed), `handleUploadArtifact` reads the first 512 bytes, calls `http.DetectContentType`, and stitches the stream back together with `io.MultiReader(bytes.NewReader(sniffed), file)` so zero bytes are lost!
5. **Streaming Downloads**: `handleDownloadArtifact` sets `X-Content-Type-Options: nosniff`, sanitized `Content-Disposition`, and streams directly via `io.Copy(w, rc)` without buffering the entire file in RAM.

## Node.js / Express Comparison
Chi's `r.Use(...)` and `r.Route("/api/v1", ...)` mirror Express routers, but Go's `net/http` spawns a goroutine per connection and streams `io.Reader`/`io.Writer` natively without callback hell.

## Common Mistakes
- Applying a global 30s timeout middleware to SSE/streaming endpoints (causes silent disconnects every 30s).
- Trusting `header.Filename` as a filesystem path (classic path-traversal vulnerability).

## Practical Experiment
Inspect the headers returned by `curl -i http://127.0.0.1:8080/healthz` and `curl -i http://127.0.0.1:8080/readyz`. Notice `readyz` checks both PostgreSQL and RabbitMQ and returns `503` if either is down.

## Interview Question
**Q: Why return HTTP `202 Accepted` instead of `200 OK` when submitting a background job?**  
**A:** `202 Accepted` explicitly signals to clients and proxies that the request passed validation and was durably queued, but processing is asynchronous and the client should monitor the returned job ID via polling or SSE.

## Exercise
Look at `handleDownloadArtifact` in `backend/internal/httpapi/server.go`. What does the `?inline=1` query parameter change, and why does the Job Detail UI pass `inline=1` for `<img>` tags but omit it for the "Download output" button?
