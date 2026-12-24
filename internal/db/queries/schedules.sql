-- name: ListCrons :many
SELECT * FROM crons ORDER BY slug;

-- name: GetCron :one
SELECT * FROM crons WHERE slug = @slug;

-- name: CreateCron :exec
INSERT INTO crons (slug, name, description, expression, event_type)
VALUES (@slug, @name, @description, @expression, @event_type);

-- name: UpdateCron :execrows
UPDATE crons
SET name = @name, description = @description, expression = @expression, event_type = @event_type, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled)
WHERE slug = @slug;

-- name: DeleteCron :execrows
DELETE FROM crons WHERE slug = @slug;

-- name: CronRan :exec
UPDATE crons SET last_run_at = now() WHERE slug = @slug;
