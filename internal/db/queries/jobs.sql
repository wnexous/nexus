-- name: CreateJob :one
-- The job of a call. No rows if the call already has one, from before its
-- turn was interrupted: JobOfCall finds it.
INSERT INTO jobs (agent_slug, turn_id, call_key, connection, command, secrets, parent_ids)
VALUES (@agent, sqlc.narg(turn_id), sqlc.narg(call_key), @connection, @command, coalesce(@secrets::text[], '{}'), coalesce(@parent_ids::text[], '{}'))
ON CONFLICT (call_key) DO NOTHING
RETURNING *;

-- name: JobOfCall :one
SELECT * FROM jobs WHERE call_key = @call_key::text;

-- name: SetJob :exec
UPDATE jobs
SET status = @status, exit_code = sqlc.narg(exit_code), last_line = coalesce(sqlc.narg(last_line), last_line),
    ended_at = CASE WHEN @status::text IN ('done', 'lost', 'killed') THEN now() END
WHERE id = @id;

-- name: OpenJobs :many
-- The jobs to look after: those running by themselves, and those whose call
-- no longer waits for them, because its turn ended or was interrupted for good.
SELECT j.* FROM jobs j
WHERE j.status = 'running'
   OR j.status IN ('starting', 'waited') AND NOT EXISTS (
          SELECT FROM turns t WHERE t.id = j.turn_id AND t.status IN ('running', 'waiting'))
ORDER BY j.started_at;

-- name: TurnJobs :many
-- The jobs a turn started that haven't ended.
SELECT * FROM jobs WHERE turn_id = @turn_id AND status IN ('starting', 'waited', 'running');

-- name: RunningJobs :many
-- Every job that hasn't ended, the oldest first.
SELECT * FROM jobs WHERE status IN ('starting', 'waited', 'running') ORDER BY started_at;

-- name: AgentJobs :many
-- The jobs of an agent that haven't ended, the oldest first.
SELECT * FROM jobs WHERE agent_slug = @agent AND status IN ('starting', 'waited', 'running') ORDER BY started_at;
