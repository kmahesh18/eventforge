# 56 — SSRF Defense for Outbound HTTP (Webhooks)

## Why It Matters
Letting users register arbitrary webhook URLs without egress validation turns your backend into a proxy into your own private network (Server-Side Request Forgery — SSRF), exposing `127.0.0.1` admin ports or cloud metadata services (`169.254.169.254`).

## Core Concept
EventForge validates every webhook URL at registration **and** before delivery:
- Only `http://` and `https://` schemes are allowed.
- Resolves hostnames and blocks loopback (`127.0.0.0/8`, `::1`), RFC1918 private ranges (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), link-local/metadata (`169.254.0.0/16`, `fe80::/10`), and multicast/unspecified IPs.
- Disables automatic HTTP redirects (`CheckRedirect` returns `http.ErrUseLastResponse`) so an attacker cannot pass validation with a public URL that `302` redirects to `169.254.169.254`.
- **Safe Local Dev Opt-In**: Only an explicit `WEBHOOK_ALLOW_LOCAL_DEMO_URL` environment variable permits a specific local demo receiver during development tests.

## Where It Lives in EventForge
- Validator: `backend/internal/webhooks/service.go` (`ValidateTargetURL`)
- Tests: `backend/internal/webhooks/webhooks_test.go` (`TestValidateTargetURLBlocksSSRF`)

## Common Mistakes
- Checking only string prefixes like `strings.HasPrefix(url, "http://127.")` (trivially bypassed via `http://localhost`, `http://0.0.0.0`, IPv6 `[::1]`, or DNS rebinding).
- Following HTTP 302 redirects blindly.

## Hands-On Experiment
Try registering `http://169.254.169.254/latest/meta-data` on `/developers` -> Webhooks and observe the immediate `400 Bad Request` rejection.

## Interview Check
- What is a DNS rebinding attack against webhook SSRF filters, and how does validating the resolved IP inside a custom `net.Dialer` `Control` function mitigate it?
