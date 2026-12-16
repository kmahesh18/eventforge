# 11 — Server-Sent Events (SSE) & PostgreSQL `LISTEN/NOTIFY`

## The Problem Being Solved
Users want live execution updates in the browser (`pending -> queued -> running -> succeeded`) without hammering the API with 100ms polling — and without losing events when a laptop wakes from sleep or the network blips.

## Why SSE Instead of WebSockets?
Job execution updates are strictly **server-to-browser (unidirectional)**; commands (`POST /jobs`, `POST /cancel`) are regular REST calls. SSE:
- Runs over standard HTTP (`Content-Type: text/event-stream`),
- Has built-in browser `EventSource` reconnection + `Last-Event-ID`,
- Works seamlessly through HTTP/2 multiplexing and standard reverse proxies.

## How EventForge Bridges Multiple Processes (`backend/internal/events/hub.go`)
Workers and the Outbox Publisher run in **separate OS processes** from the API server, so an in-memory Go channel alone wouldn't bridge them!
Instead, EventForge uses PostgreSQL's built-in pub/sub:
1. Every insert into `job_events` fires trigger `trg_job_events_notify`:
   `PERFORM pg_notify('eventforge_job_events', NEW.seq::text);`
2. The API's `events.Hub` holds a single `LISTEN eventforge_job_events` connection, fetches the full `JobEvent` row by `seq`, and fans it out to subscribed SSE clients.
3. **Missed-Event Recovery (`backend/internal/httpapi/server.go`)**:
   - Subscribe to `hub.Subscribe()` **first** (before replaying!) so no event is missed in the gap between replay and live streaming.
   - If `Last-Event-ID` (or `?last_event_id=`) is present, query `SELECT * FROM job_events WHERE seq > $1 ORDER BY seq ASC`.
   - Track `highestSent` to deduplicate any event that arrived on both replay and the live channel.
   - Send `: heartbeat <unix>` comments every 15s to keep connections alive.

## Practical Experiment
Run `curl -N -H "Last-Event-ID: 0" "http://127.0.0.1:8080/api/v1/events/stream"` in one terminal and `make demo` in another. Watch real `id:`, `event:`, and `data:` frames stream live!

## Interview Question
**Q: Why does `pg_notify` send only `NEW.seq::text` instead of the entire JSON event?**  
**A:** PostgreSQL `NOTIFY` payloads are capped at 8,000 bytes. Sending only the 8-byte sequence ID keeps notifications tiny and lets the hub fetch arbitrary-sized `data JSONB` cleanly.

## Exercise
Open `apps/web/src/lib/useEventStream.ts` and trace how `seenSeqRef` and `lastSeqRef` prevent duplicate UI updates on reconnection.
