-- name: CreateArtifact :one
INSERT INTO artifacts (
    id, original_filename, content_type, byte_size, sha256, storage_key, kind, metadata, expires_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: GetArtifact :one
SELECT * FROM artifacts
WHERE id = $1;

-- name: ListExpiredArtifacts :many
SELECT * FROM artifacts
WHERE expires_at IS NOT NULL AND expires_at < NOW()
ORDER BY expires_at ASC
LIMIT $1;

-- name: DeleteArtifact :exec
DELETE FROM artifacts
WHERE id = $1;
