-- name: ListTokens :many
SELECT id, name, created_at, last_used_at FROM api_tokens ORDER BY id;

-- name: CreateToken :one
INSERT INTO api_tokens (name, token_hash) VALUES (@name, @token_hash) RETURNING id;

-- name: DeleteToken :execrows
DELETE FROM api_tokens WHERE id = @id;

-- name: UseToken :one
-- Finds a token and notes its use, at most once a minute.
WITH found AS (
    SELECT t.id FROM api_tokens t WHERE t.token_hash = @token_hash
), used AS (
    UPDATE api_tokens u SET last_used_at = now()
    WHERE u.id = (SELECT id FROM found) AND (u.last_used_at IS NULL OR u.last_used_at < now() - interval '1 minute')
)
SELECT id FROM found;
