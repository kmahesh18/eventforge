# 44 — Role-Based Access Control (RBAC) and Permission Matrices

## Why It Matters
Teams need least-privilege access: a read-only observer (`viewer`) should inspect job timelines without being able to cancel production jobs or rotate API keys.

## Core Concept
EventForge defines four roles with an explicit, centralized permission matrix:
- **`owner`**: Full organization, membership, project, and execution control.
- **`admin`**: Project settings, member management, API keys, webhooks, schedules, workflows, jobs.
- **`developer`**: Submit/cancel/retry jobs, upload artifacts, create/run workflows, manage schedules.
- **`viewer`**: Read-only access to jobs, artifacts, workflows, schedules, and metrics.

Permissions are fine-grained strings (`jobs:read`, `jobs:write`, `jobs:cancel`, `artifacts:read`, `artifacts:write`, `workflows:read`, `workflows:run`, `schedules:read`, `schedules:write`, `webhooks:write`, `apikeys:write`, `members:write`). Both browser sessions (via role lookup) and scoped API keys (via explicit scope list) are evaluated through the same `HasPermission` check.

## Where It Lives in EventForge
- Role Matrix: `backend/internal/auth/rbac.go` (`RoleHasPermission`, `ScopeAllows`)
- Enforcement: `backend/internal/httpapi/phase4.go` (`enforceTenantPermission`)
- Unit Tests: `backend/internal/auth/auth_test.go`

## Common Mistakes
- Scattering `if role == "admin"` checks across handlers instead of checking semantic permissions (`jobs:write`).
- Checking role on the UI button while forgetting the backend route.

## Hands-On Experiment
Run `cd backend && go test -v ./internal/auth/...` and inspect `TestRBACPermissionMatrix` in `backend/internal/auth/auth_test.go`.

## Interview Check
- Why is checking a capability (`jobs:write`) better than hardcoding role names (`role == "developer" || role == "admin"`) in every HTTP handler?
