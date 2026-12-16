-- name: InsertOutboxEvent :one
INSERT INTO outbox_events (
    job_id, event_type, routing_key, payload
) VALUES (
    $1, $2, $3, $4
)
RETURNING *;

-- name: FetchPendingOutboxEvents :many
SELECT * FROM outbox_events
WHERE status = 'pending'
ORDER BY id ASC
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxEventPublished :exec
UPDATE outbox_events
SET status       = 'published',
    published_at = NOW(),
    last_error   = NULL
WHERE id = $1;

-- name: RecordOutboxAttemptError :exec
UPDATE outbox_events
SET attempts   = attempts + 1,
    last_error = $2
WHERE id = $1;

-- name: CountPendingOutboxEvents :one
SELECT COUNT(*)::bigint
FROM outbox_events
WHERE status = 'pending';
