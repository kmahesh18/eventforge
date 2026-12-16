# 43 — Multi-Tenancy and Project Isolation

## Why It Matters
In a multi-user platform, a single missing `WHERE project_id = $1` check can leak another organization's jobs, artifacts, or secrets (IDOR — Insecure Direct Object Reference).

## Core Concept
EventForge models tenants as **Organizations → Projects → Resources**:
- Every registered user receives a personal organization and default project.
- Users can create additional organizations and projects, and switch active context via the `X-Project-ID` header (or Project Switcher in the UI).
- Jobs, artifacts, batches, schedules, workflows, webhooks, and API keys carry a nullable `project_id` foreign key.
- **Safe Legacy Migration**: Existing Phase 1–3 records have `project_id = NULL` and are explicitly inaccessible to authenticated tenant projects, preventing historical data from leaking to newly registered accounts.

## Where It Lives in EventForge
- Schema: `backend/db/migrations/00004_phase4_platform.sql` (`organizations`, `projects`, `project_id` columns)
- Tenant Guards: `backend/internal/httpapi/phase4.go` (`verifyResourceProject`, `tagResourceProject`, `enforceTenantPermission`)
- Isolation Test: `backend/internal/integration/phase4_integration_test.go` (Org A vs Org B -> HTTP `403`)

## Common Mistakes
- Relying on frontend filtering alone while leaving `GET /api/v1/jobs/{id}` or `/artifacts/{id}/download` unguarded.
- Forgetting to isolate SSE streams, dead-letter replays, or batch downloads.

## Hands-On Experiment
1. Register two users (Alice and Bob) via `/api/v1/auth/register`.
2. Create an artifact and job as Alice.
3. Attempt `GET /api/v1/jobs/{alice_job_id}` using Bob's API key or session cookie.
4. Confirm EventForge returns HTTP `403 Forbidden`.

## Interview Check
- Compare shared-table `project_id` isolation, PostgreSQL Row-Level Security (RLS), and database-per-tenant trade-offs.
