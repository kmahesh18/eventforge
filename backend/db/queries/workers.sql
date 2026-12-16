-- name: UpsertWorker :one
INSERT INTO workers (
    id, hostname, runtime, version, concurrency, supported_types, status, current_jobs,
    memory_rss_bytes, cpu_percent, started_at, last_heartbeat_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, 'online', $7, $8, $9, NOW(), NOW(), NOW()
)
ON CONFLICT (id) DO UPDATE SET
    hostname          = EXCLUDED.hostname,
    runtime           = EXCLUDED.runtime,
    version           = EXCLUDED.version,
    concurrency       = EXCLUDED.concurrency,
    supported_types   = EXCLUDED.supported_types,
    status            = 'online',
    current_jobs      = EXCLUDED.current_jobs,
    memory_rss_bytes  = EXCLUDED.memory_rss_bytes,
    cpu_percent       = EXCLUDED.cpu_percent,
    last_heartbeat_at = NOW(),
    updated_at        = NOW()
RETURNING *;

-- name: HeartbeatWorker :exec
UPDATE workers
SET current_jobs      = $2,
    status            = $3,
    memory_rss_bytes  = $4,
    cpu_percent       = $5,
    last_heartbeat_at = NOW(),
    updated_at        = NOW()
WHERE id = $1;

-- name: MarkWorkerOffline :exec
UPDATE workers
SET status       = 'offline',
    current_jobs = 0,
    updated_at   = NOW()
WHERE id = $1;

-- name: IncrementWorkerCompleted :exec
UPDATE workers
SET jobs_completed = jobs_completed + 1,
    updated_at     = NOW()
WHERE id = $1;

-- name: IncrementWorkerFailed :exec
UPDATE workers
SET jobs_failed = jobs_failed + 1,
    updated_at  = NOW()
WHERE id = $1;

-- name: ListWorkers :many
SELECT * FROM workers
ORDER BY
    CASE WHEN status = 'online' AND last_heartbeat_at > NOW() - INTERVAL '30 seconds' THEN 0 ELSE 1 END,
    runtime ASC,
    last_heartbeat_at DESC;

-- name: MarkStaleWorkersOffline :execrows
UPDATE workers
SET status       = 'offline',
    current_jobs = 0,
    updated_at   = NOW()
WHERE status <> 'offline'
  AND last_heartbeat_at < NOW() - INTERVAL '30 seconds';
