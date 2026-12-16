# 42 — Argon2id Password Hashing and CSRF Protection

## Why It Matters
Passwords must resist GPU/ASIC brute-force cracking even if the `users` table is compromised, and cookie-authenticated endpoints must resist Cross-Site Request Forgery (CSRF) from malicious third-party sites.

## Core Concept
1. **Argon2id**: Memory-hard password hashing (`golang.org/x/crypto/argon2`) with per-user 16-byte cryptographic salt, encoded in standard PHC format (`$argon2id$v=19$m=65536,t=3,p=2$...`) and verified in constant time (`subtle.ConstantTimeCompare`).
2. **CSRF Defense in Depth**:
   - Browser cookies use `SameSite=Lax`.
   - Every session has a random `csrf_token` returned in the JSON response (kept in React memory only, never `localStorage`).
   - Mutating browser requests (`POST`, `PUT`, `PATCH`, `DELETE`) must send `X-CSRF-Token` matching the session's token; otherwise the middleware rejects with `403 Forbidden`.
   - Programmatic `Authorization: Bearer ef_live_...` requests are immune to browser cookie CSRF and do not use cookies.

## Where It Lives in EventForge
- Password Hashing: `backend/internal/auth/password.go` (`HashPassword`, `VerifyPassword`)
- CSRF Enforcement: `backend/internal/httpapi/phase4.go` (`authMiddleware`)
- Automated Tests: `backend/internal/auth/auth_test.go` & `backend/internal/integration/phase4_integration_test.go`

## Common Mistakes
- Using fast hashes like SHA-256 or MD5 for passwords.
- Comparing password hashes with `==` instead of constant-time comparison.
- Enforcing CSRF only on the frontend instead of rejecting missing/invalid `X-CSRF-Token` on the server.

## Hands-On Experiment
Run the CSRF integration test:
```bash
cd backend && go test -v -run TestPhase4EndToEnd ./internal/integration/...
```
Observe the test verifying that a cookie-authenticated `POST` without `X-CSRF-Token` returns HTTP `403`.

## Interview Check
- Why does Argon2id require memory (`m=65536` KiB) in addition to CPU iterations (`t=3`)?
