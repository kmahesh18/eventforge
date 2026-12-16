# 41 — Authentication and Browser Sessions

## Why It Matters
A developer platform must separate **who you are** (authentication) from **what you can do** (authorization), without exposing long-lived credentials to JavaScript where XSS could steal them.

## Core Concept
EventForge uses **server-side opaque sessions** stored in PostgreSQL (`sessions`) paired with an `HttpOnly`, `SameSite=Lax` browser cookie (`ef_session`).
- Only a SHA-256 digest of the random 32-byte session token is stored in `sessions.token_hash`.
- Even if a read-only SQL leak occurred, raw session cookies cannot be reconstructed from the database.
- Users can list active sessions, revoke individual devices, or log out everywhere (`POST /api/v1/auth/logout-all`).

## Where It Lives in EventForge
- Schema: `backend/db/migrations/00004_phase4_platform.sql` (`users`, `sessions`)
- Service: `backend/internal/auth/service.go` (`Register`, `Login`, `AuthenticateSession`, `RevokeSession`, `RevokeAllSessions`)
- HTTP Middleware & Cookies: `backend/internal/httpapi/phase4.go` (`authMiddleware`, `setSessionCookie`)
- Frontend Context: `apps/web/src/lib/auth.tsx`

## Common Mistakes
- Storing JWTs or session tokens in `localStorage` (vulnerable to any XSS script).
- Storing plaintext session tokens in PostgreSQL instead of hashing them.
- Returning distinct "user not found" vs "wrong password" errors (enables account enumeration).

## Hands-On Experiment
1. Register a user on `/auth` and open Chrome DevTools -> Application -> Cookies.
2. Confirm `ef_session` has `HttpOnly` checked and `SameSite=Lax`.
3. Inspect `localStorage` and confirm zero session or CSRF tokens are stored there.
4. Revoke the session from `/settings` and verify the next API call returns `401 Unauthorized`.

## Interview Check
- Why are opaque database-backed sessions often preferred over stateless JWTs for immediate device revocation?
