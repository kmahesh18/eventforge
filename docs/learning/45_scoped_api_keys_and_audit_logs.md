# 45 — Scoped API Keys and Append-Only Audit Logs

## Why It Matters
CI pipelines, CLIs, and backend services cannot complete interactive browser logins. They need revocable, least-privilege credentials — and security teams need an immutable record of who created or revoked them.

## Core Concept
1. **API Keys (`ef_live_<prefix>_<secret>`)**:
   - Full secret is generated with `crypto/rand` and returned **once** at creation time.
   - PostgreSQL stores only `key_prefix` (for UI identification) and `key_hash` (SHA-256 digest), plus `scopes[]`, `expires_at`, `revoked_at`, and `last_used_at`.
   - Keys are bound to a single `project_id`, so a leaked CI key cannot jump projects.
2. **Audit Logs (`audit_logs`)**:
   - Append-only table capturing `organization_id`, `project_id`, `actor_user_id`, `actor_api_key_id`, `action` (e.g., `api_key.created`, `webhook.rotated`), `resource_type`, `resource_id`, and JSONB metadata.

## Where It Lives in EventForge
- Service: `backend/internal/auth/service.go` (`CreateAPIKey`, `AuthenticateAPIKey`, `RevokeAPIKey`, `RecordAudit`)
- API Routes: `POST/GET/DELETE /api/v1/api-keys`, `GET /api/v1/audit-logs`
- Frontend: `apps/web/src/pages/DevelopersPage.tsx`, `apps/web/src/pages/SettingsPage.tsx`

## Common Mistakes
- Logging the `Authorization` header in HTTP access logs.
- Allowing API keys to be viewed in plaintext after creation.

## Hands-On Experiment
Create a read-only API key (`jobs:read`) on `/developers`, then try submitting a job with `curl` using that key. Confirm the API returns `403 Forbidden` while `GET /api/v1/jobs` returns `200 OK`.

## Interview Check
- Why is a fast hash (SHA-256) safe for high-entropy random API keys, whereas passwords require Argon2id?
