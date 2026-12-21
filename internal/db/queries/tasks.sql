-- name: ListTasks :many
-- Tasks, by column and place. Those done come the newest first, and only
-- the latest of them.
SELECT * FROM tasks t
WHERE (sqlc.narg(owner)::text IS NULL OR t.owner = sqlc.narg(owner))
  AND (sqlc.narg(status)::text IS NULL OR t.status = sqlc.narg(status))
  AND (t.status <> 'done' OR t.done_at > now() - interval '30 days')
ORDER BY t.status, CASE WHEN t.status = 'done' THEN -extract(epoch FROM t.done_at) ELSE t.position END, t.id
LIMIT @max_tasks;

-- name: SearchTasks :many
-- The tasks, of any time, that say some words, or whose notes do: the latest
-- to change first. words is a tsquery; id is the task's number, if that is
-- what was asked, or 0.
SELECT * FROM tasks t
WHERE (sqlc.narg(owner)::text IS NULL OR t.owner = sqlc.narg(owner))
  AND (sqlc.narg(status)::text IS NULL OR t.status = sqlc.narg(status))
  AND (t.id = @id::bigint
       OR to_tsvector('pt', concat_ws(' ', t.title, t.body, t.waiting_for, t.result)) @@ to_tsquery('pt', @words::text)
       OR EXISTS (SELECT FROM task_notes n WHERE n.task_id = t.id AND to_tsvector('pt', n.text) @@ to_tsquery('pt', @words::text)))
ORDER BY t.id = @id::bigint DESC, t.updated_at DESC
LIMIT @max_tasks;

-- name: OpenTasks :many
-- What a profile has to do: its tasks that are not done.
SELECT * FROM tasks WHERE owner = @owner AND status <> 'done' ORDER BY status, position, id;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = @id;

-- name: CreateTask :one
-- It goes to the end of its column.
INSERT INTO tasks (title, body, status, waiting_for, owner, requester, position)
VALUES (@title, @body, @status, @waiting_for, @owner, @requester,
        coalesce((SELECT max(position) FROM tasks WHERE status = @status), 0) + 1)
RETURNING *;

-- name: UpdateTask :one
UPDATE tasks
SET title = @title, body = @body, status = @status, waiting_for = @waiting_for, owner = @owner, result = @result,
    position = @position, updated_at = now(),
    done_at = CASE WHEN @status::text = 'done' THEN coalesce(done_at, now()) END
WHERE id = @id
RETURNING *;

-- name: LastPosition :one
-- The place after the last task of a column.
SELECT (coalesce(max(position), 0) + 1)::double precision FROM tasks WHERE status = @status;

-- name: DeleteTask :execrows
DELETE FROM tasks WHERE id = @id;

-- name: TaskNotes :many
SELECT * FROM task_notes WHERE task_id = @task_id ORDER BY id;

-- name: AddTaskNote :one
INSERT INTO task_notes (task_id, author, text) VALUES (@task_id, @author, @text) RETURNING *;

-- name: TouchTask :exec
-- Something was said about it: whoever watches it sees.
UPDATE tasks SET updated_at = now() WHERE id = @id;
