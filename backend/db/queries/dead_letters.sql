-- name: CreateDeadLetter :one
INSERT INTO dead_letters (
    id, job_id, job_type, failure_class, error_code, error_message, attempt_count, payload, input_artifact_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: GetDeadLetter :one
SELECT * FROM dead_letters
WHERE id = $1;

-- name: MarkDeadLetterReplayed :one
UPDATE dead_letters
SET replayed_job_id = $2,
    replayed_at     = NOW()
WHERE id = $1
RETURNING *;

-- name: CountDeadLetters :one
SELECT COUNT(*)::bigint FROM dead_letters;
