-- name: CreateJob :one
INSERT INTO jobs (
    id, type, status, priority, payload, input_artifact_id, max_attempts,
    idempotency_key, request_hash, batch_id, retry_policy, timeout_seconds, replayed_from_job_id,
    requested_runtime
) VALUES (
    $1, $2, 'pending', $3, $4, $5, $6,
    $7, $8, $9, $10, $11, $12,
    $13
)
RETURNING *;

-- name: GetJob :one
SELECT * FROM jobs
WHERE id = $1;

-- name: GetJobByIdempotencyKey :one
SELECT * FROM jobs
WHERE idempotency_key = $1;

-- name: MarkJobQueued :one
-- Race-safe: only transitions pending -> queued; never overwrites running/terminal states.
UPDATE jobs
SET status     = 'queued',
    queued_at  = COALESCE(queued_at, NOW()),
    updated_at = NOW()
WHERE id = $1
  AND status = 'pending'
RETURNING *;

-- name: ClaimJob :one
-- Atomically claims a pending or queued job with a unique lease token and expiration.
-- Guards against stale delayed messages from earlier attempt generations when expected_generation > 0.
UPDATE jobs
SET status           = 'running',
    assigned_worker  = $2,
    executed_runtime = $6,
    lease_token      = $3,
    lease_expires_at = NOW() + ($4::bigint * INTERVAL '1 millisecond'),
    attempt_count    = attempt_count + 1,
    started_at       = COALESCE(started_at, NOW()),
    queued_at        = COALESCE(queued_at, NOW()),
    next_retry_at    = NULL,
    error_code       = NULL,
    error_message    = NULL,
    updated_at       = NOW()
WHERE id = $1
  AND status IN ('pending', 'queued')
  AND ($5::int = 0 OR attempt_generation = $5::int)
RETURNING *;

-- name: RenewJobLease :execrows
UPDATE jobs
SET lease_expires_at = NOW() + ($3::bigint * INTERVAL '1 millisecond'),
    updated_at       = NOW()
WHERE id = $1
  AND status = 'running'
  AND lease_token = $2;

-- name: CompleteJobSuccess :one
-- Fenced by lease_token so a stale or cancelled worker cannot overwrite newer state.
UPDATE jobs
SET status             = 'succeeded',
    result             = $3,
    output_artifact_id = $4,
    completed_at       = NOW(),
    lease_token        = NULL,
    lease_expires_at   = NULL,
    next_retry_at      = NULL,
    failure_class      = NULL,
    error_code         = NULL,
    error_message      = NULL,
    updated_at         = NOW()
WHERE id = $1
  AND status = 'running'
  AND lease_token = $2
RETURNING *;

-- name: CompleteJobFailure :one
-- Fenced by lease_token so a stale or cancelled worker cannot overwrite newer state.
UPDATE jobs
SET status           = 'failed',
    failure_class    = $3,
    error_code       = $4,
    error_message    = $5,
    completed_at     = NOW(),
    lease_token      = NULL,
    lease_expires_at = NULL,
    next_retry_at    = NULL,
    updated_at       = NOW()
WHERE id = $1
  AND status = 'running'
  AND lease_token = $2
RETURNING *;

-- name: ScheduleJobRetry :one
-- Fenced by lease_token: schedules a durable PostgreSQL retry without keeping workers asleep.
UPDATE jobs
SET status           = 'retry_wait',
    failure_class    = $3,
    error_code       = $4,
    error_message    = $5,
    next_retry_at    = $6,
    lease_token      = NULL,
    lease_expires_at = NULL,
    updated_at       = NOW()
WHERE id = $1
  AND status = 'running'
  AND lease_token = $2
RETURNING *;

-- name: DeadLetterJob :one
-- Fenced by lease_token: transitions an exhausted or dead-lettered job cleanly.
UPDATE jobs
SET status           = 'dead_lettered',
    failure_class    = $3,
    error_code       = $4,
    error_message    = $5,
    dead_lettered_at = NOW(),
    completed_at     = NOW(),
    lease_token      = NULL,
    lease_expires_at = NULL,
    next_retry_at    = NULL,
    updated_at       = NOW()
WHERE id = $1
  AND status = 'running'
  AND lease_token = $2
RETURNING *;

-- name: CancelJob :one
-- Race-safe cancellation: pending, queued, running, and retry_wait jobs can be cancelled.
UPDATE jobs
SET status           = 'cancelled',
    failure_class    = 'cancelled',
    completed_at     = NOW(),
    lease_token      = NULL,
    lease_expires_at = NULL,
    next_retry_at    = NULL,
    error_code       = 'JOB_CANCELLED',
    error_message    = 'Cancelled by user request',
    updated_at       = NOW()
WHERE id = $1
  AND status IN ('pending', 'queued', 'running', 'retry_wait')
RETURNING *;

-- name: RequeueJobForRetry :one
-- Failed, cancelled, or dead_lettered jobs may be manually retried.
UPDATE jobs
SET status             = 'pending',
    attempt_generation = attempt_generation + 1,
    result             = NULL,
    output_artifact_id = NULL,
    assigned_worker    = NULL,
    lease_token        = NULL,
    lease_expires_at   = NULL,
    next_retry_at      = NULL,
    failure_class      = NULL,
    error_code         = NULL,
    error_message      = NULL,
    dead_lettered_at   = NULL,
    queued_at          = NULL,
    started_at         = NULL,
    completed_at       = NULL,
    updated_at         = NOW()
WHERE id = $1
  AND status IN ('failed', 'cancelled', 'dead_lettered')
RETURNING *;

-- name: FindDueRetryJobs :many
SELECT * FROM jobs
WHERE status = 'retry_wait'
  AND next_retry_at IS NOT NULL
  AND next_retry_at <= NOW()
ORDER BY priority DESC, next_retry_at ASC
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: PromoteRetryJobToPending :one
UPDATE jobs
SET status             = 'pending',
    attempt_generation = attempt_generation + 1,
    next_retry_at      = NULL,
    updated_at         = NOW()
WHERE id = $1
  AND status = 'retry_wait'
RETURNING *;

-- name: FindExpiredRunningJobs :many
SELECT * FROM jobs
WHERE status = 'running'
  AND lease_expires_at IS NOT NULL
  AND lease_expires_at < NOW()
ORDER BY lease_expires_at ASC
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: ReclaimExpiredJob :one
UPDATE jobs
SET status             = 'pending',
    attempt_generation = attempt_generation + 1,
    assigned_worker    = NULL,
    lease_token        = NULL,
    lease_expires_at   = NULL,
    failure_class      = 'worker_loss',
    updated_at         = NOW()
WHERE id = $1
  AND status = 'running'
  AND lease_token = $2
RETURNING *;

-- name: DeadLetterExpiredJob :one
UPDATE jobs
SET status           = 'dead_lettered',
    failure_class    = 'worker_loss',
    error_code       = 'LEASE_EXPIRED_MAX_ATTEMPTS',
    error_message    = 'Worker lease expired after reaching maximum attempts',
    dead_lettered_at = NOW(),
    completed_at     = NOW(),
    lease_token      = NULL,
    lease_expires_at = NULL,
    updated_at       = NOW()
WHERE id = $1
  AND status = 'running'
  AND lease_token = $2
RETURNING *;

-- name: CreateJobAttempt :one
INSERT INTO job_attempts (
    job_id, attempt_number, worker_id, lease_token, status
) VALUES (
    $1, $2, $3, $4, 'running'
)
RETURNING *;

-- name: FinishJobAttempt :exec
UPDATE job_attempts
SET status        = $3,
    error_code    = $4,
    error_message = $5,
    finished_at   = NOW(),
    duration_ms   = GREATEST(0, EXTRACT(EPOCH FROM (NOW() - started_at))::bigint * 1000)
WHERE job_id = $1
  AND lease_token = $2;

-- name: ListJobAttempts :many
SELECT * FROM job_attempts
WHERE job_id = $1
ORDER BY attempt_number DESC;

-- name: GetJobStatistics :one
SELECT
    COUNT(*)::bigint AS total_jobs,
    COUNT(*) FILTER (WHERE status = 'pending')::bigint AS pending_jobs,
    COUNT(*) FILTER (WHERE status = 'queued')::bigint AS queued_jobs,
    COUNT(*) FILTER (WHERE status = 'running')::bigint AS running_jobs,
    COUNT(*) FILTER (WHERE status = 'retry_wait')::bigint AS retrying_jobs,
    COUNT(*) FILTER (WHERE status = 'succeeded')::bigint AS succeeded_jobs,
    COUNT(*) FILTER (WHERE status = 'failed')::bigint AS failed_jobs,
    COUNT(*) FILTER (WHERE status = 'dead_lettered')::bigint AS dead_lettered_jobs,
    COUNT(*) FILTER (WHERE status = 'cancelled')::bigint AS cancelled_jobs,
    COALESCE(AVG(GREATEST(0, EXTRACT(EPOCH FROM (completed_at - started_at)) * 1000)) FILTER (WHERE status = 'succeeded' AND started_at IS NOT NULL AND completed_at IS NOT NULL), 0)::double precision AS avg_exec_ms,
    COALESCE(AVG(GREATEST(0, EXTRACT(EPOCH FROM (started_at - created_at)) * 1000)) FILTER (WHERE started_at IS NOT NULL), 0)::double precision AS avg_queue_wait_ms
FROM jobs;

-- name: CountActiveBacklogJobs :one
SELECT COUNT(*)::bigint
FROM jobs
WHERE status IN ('pending', 'queued', 'retry_wait');
