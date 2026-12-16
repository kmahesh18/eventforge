-- name: InsertJobEvent :one
INSERT INTO job_events (
    job_id, event_type, status, worker_id, message, data
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING *;

-- name: ListJobEvents :many
SELECT * FROM job_events
WHERE job_id = $1
ORDER BY seq ASC;

-- name: ListEventsAfterSeq :many
SELECT * FROM job_events
WHERE seq > $1
ORDER BY seq ASC
LIMIT $2;

-- name: GetEventBySeq :one
SELECT * FROM job_events
WHERE seq = $1;

-- name: GetLatestEventSeq :one
SELECT COALESCE(MAX(seq), 0)::bigint AS max_seq
FROM job_events;
