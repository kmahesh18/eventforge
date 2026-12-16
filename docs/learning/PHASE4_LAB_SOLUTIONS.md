# EventForge — Phase 4 Hands-On Lab Solutions

Reference notes & verification commands for `PHASE4_HANDS_ON_LABS.md`.

- **Lab 1 (Tenant Isolation)**: Verified in `backend/internal/httpapi/phase4.go` (`verifyResourceProject`) and automated in `backend/internal/integration/phase4_integration_test.go`.
- **Lab 2 (API Key Lifecycle)**: `auth.Service.CreateAPIKey` stores `SHA256Hex(fullSecret)` only; `RevokeAPIKey` sets `revoked_at = NOW()` so `AuthenticateAPIKey` immediately rejects the key.
- **Labs 3–5 (CLI, Python SDK, TypeScript SDK)**: Fully automated in `scripts/test-phase4-e2e.sh` — run `bash scripts/test-phase4-e2e.sh` to verify all three in one command!
- **Lab 6 (Parallel Polyglot DAG)**: `workflows.Engine.AdvanceRun` (`backend/internal/workflows/runtime.go`) compiles `image.resize` and `image.thumbnail` concurrently (up to `max_concurrency`), waits at `control.join`, collects both `output_artifact_id` values into `collectedArtifacts`, and passes them as `artifact_ids` to Go's `archive.zip` handler.
- **Lab 7 (Cycle Detection)**: `workflows.ValidateDAG` (`backend/internal/workflows/engine.go`) runs Kahn's topological sort; if `len(order) != len(def.Nodes)`, a cycle exists and HTTP 422 is returned.
- **Lab 8 (Scheduler Deduplication)**: `schedule_runs` has `UNIQUE (schedule_id, scheduled_for)` in `00004_phase4_platform.sql`, preventing duplicate submissions even across multiple `publisher` replicas or restarts.
- **Lab 9 (Webhook Signatures)**: `X-EventForge-Signature: t=<unix>,v1=<hex>` is computed over `<unix>.<raw_json_body>` with HMAC-SHA256; verify using `webhooks.VerifySignature` (Go), `verify_webhook_signature` (Python), or `verifyWebhookSignature` (TypeScript).
