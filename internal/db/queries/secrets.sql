-- name: ListSecrets :many
-- Without the values, which are never listed.
SELECT key FROM secrets ORDER BY key;

-- name: SaveSecret :exec
INSERT INTO secrets (key, value) VALUES (@key, @value)
ON CONFLICT (key) DO UPDATE SET value = excluded.value;

-- name: DeleteSecret :execrows
DELETE FROM secrets WHERE key = @key;
