-- name: GetWake :one
SELECT * FROM wakes WHERE agent_slug = @agent_slug;

-- name: ListWakes :many
SELECT * FROM wakes ORDER BY agent_slug;

-- name: SetWake :one
-- The agent's wake-up: it replaces the one it had.
INSERT INTO wakes (agent_slug, at, note) VALUES (@agent_slug, now() + make_interval(mins => @minutes::int), @note)
ON CONFLICT (agent_slug) DO UPDATE SET at = excluded.at, note = excluded.note, created_at = now()
RETURNING *;

-- name: CancelWake :execrows
DELETE FROM wakes WHERE agent_slug = @agent_slug;

-- name: DueWakes :many
-- Takes the wake-ups whose time came: who calls creates their events in the
-- same transaction, so that none is lost or told twice.
DELETE FROM wakes WHERE at <= now() RETURNING *;

-- name: LastTurnEnd :one
-- When the agent's last turn ended; no rows if it had none.
SELECT ended_at::timestamptz FROM turns WHERE agent_slug = @agent_slug AND ended_at IS NOT NULL AND id <> @this_turn
ORDER BY ended_at DESC LIMIT 1;
