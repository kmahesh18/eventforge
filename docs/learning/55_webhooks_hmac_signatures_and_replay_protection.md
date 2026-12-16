# 55 — Webhooks, HMAC-SHA256 Signatures, and Replay Protection

## Why It Matters
When EventForge pushes `job.succeeded` or `workflow.failed` to a customer's HTTP endpoint, the receiver must cryptographically verify that the payload came from EventForge and was not replayed hours later.

## Core Concept
Every outbound delivery includes:
- `X-EventForge-Delivery`: Unique UUID for receiver-side idempotency.
- `X-EventForge-Event`: Event type (e.g. `job.succeeded`).
- `X-EventForge-Signature`: `t=<unix_timestamp>,v1=<hex_hmac_sha256(secret, "<t>.<raw_body>")>`
- **Replay Protection**: Receivers reject timestamps older than a tolerance window (e.g., 5 minutes) and verify the HMAC using constant-time comparison (`hmac.Equal` / `hmac.compare_digest` / `crypto.timingSafeEqual`).
- **Secret Rotation & Retries**: Secrets can be rotated via `POST /api/v1/webhooks/{id}/rotate`; failed deliveries retry with exponential backoff up to 5 attempts and support manual redelivery.

## Where It Lives in EventForge
- Signer & Delivery Worker: `backend/internal/webhooks/service.go` (`SignPayload`, `VerifySignature`, `ProcessDueDeliveries`)
- Unit Tests: `backend/internal/webhooks/webhooks_test.go`

## Common Mistakes
- Signing parsed/re-serialized JSON instead of the exact raw HTTP body bytes.
- Using `==` instead of constant-time HMAC comparison (timing side-channel).

## Hands-On Experiment
Run `cd backend && go test -v ./internal/webhooks/...` and inspect `TestSignAndVerifySignature`.

## Interview Check
- Why does the HMAC input include both the Unix timestamp `t` and the raw body (`t + "." + body`) instead of the body alone?
