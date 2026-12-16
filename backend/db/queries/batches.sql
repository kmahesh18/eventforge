-- name: CreateBatch :one
INSERT INTO batches (
    id, name, type, priority, payload, status, total_jobs, idempotency_key, requested_runtime
) VALUES (
    $1, $2, $3, $4, $5, 'running', $6, $7, $8
)
RETURNING *;

-- name: GetBatch :one
SELECT * FROM batches
WHERE id = $1;

-- name: GetBatchByIdempotencyKey :one
SELECT * FROM batches
WHERE idempotency_key = $1;

-- name: ListBatches :many
SELECT * FROM batches
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountBatches :one
SELECT COUNT(*)::bigint FROM batches;

-- name: GetBatchProgress :one
SELECT
    COUNT(*)::bigint AS total_jobs,
    COUNT(*) FILTER (WHERE status = 'pending')::bigint AS pending_jobs,
    COUNT(*) FILTER (WHERE status = 'queued')::bigint AS queued_jobs,
    COUNT(*) FILTER (WHERE status = 'running')::bigint AS running_jobs,
    COUNT(*) FILTER (WHERE status = 'retry_wait')::bigint AS retrying_jobs,
    COUNT(*) FILTER (WHERE status = 'succeeded')::bigint AS succeeded_jobs,
    COUNT(*) FILTER (WHERE status = 'failed')::bigint AS failed_jobs,
    COUNT(*) FILTER (WHERE status = 'dead_lettered')::bigint AS dead_lettered_jobs,
    COUNT(*) FILTER (WHERE status = 'cancelled')::bigint AS cancelled_jobs
FROM jobs
WHERE batch_id = $1;

-- name: ListBatchJobs :many
SELECT * FROM jobs
WHERE batch_id = $1
ORDER BY created_at ASC;

-- name: UpdateBatchStatus :exec
UPDATE batches
SET status       = $2,
    completed_at = CASE WHEN $2 IN ('completed', 'partial_failure', 'failed', 'cancelled') THEN COALESCE(completed_at, NOW()) ELSE NULL END,
    updated_at   = NOW()
WHERE id = $1;
