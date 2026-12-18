-- name: ListSettings :many
SELECT key, value FROM settings ORDER BY key;

-- name: SetSetting :execrows
-- Only those that exist: each is created by a migration.
UPDATE settings SET value = @value, updated_at = now() WHERE key = @key;
