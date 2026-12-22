-- name: ListQuestions :many
-- Questions with the last thing said in each: those that wait first, and in
-- each part the latest to change first. Closed ones come for 30 days, or of
-- any time when words, a number or a task is asked for. words is a tsquery.
SELECT q.id, q.title, q.asker, q.asked, q.status, q.waiting_for, q.task_id, q.closed_by, q.created_at, q.updated_at, q.closed_at,
       m.author AS last_author, m.text AS last_text, m.files AS last_files
FROM questions q
JOIN LATERAL (SELECT * FROM question_messages x WHERE x.question_id = q.id ORDER BY x.id DESC LIMIT 1) m ON true
WHERE (sqlc.narg(status)::text IS NULL OR q.status = sqlc.narg(status))
  AND (sqlc.narg(task)::bigint IS NULL OR q.task_id = sqlc.narg(task))
  AND (sqlc.narg(words)::text IS NULL OR q.id = @id::bigint
       OR to_tsvector('pt', q.title) @@ to_tsquery('pt', sqlc.narg(words))
       OR EXISTS (SELECT FROM question_messages y WHERE y.question_id = q.id AND to_tsvector('pt', y.text) @@ to_tsquery('pt', sqlc.narg(words))))
  AND (q.status = 'waiting' OR q.closed_at > now() - interval '30 days' OR sqlc.narg(task)::bigint IS NOT NULL OR sqlc.narg(words)::text IS NOT NULL)
ORDER BY q.status = 'waiting' DESC, q.updated_at DESC, q.id DESC
LIMIT @max_questions;

-- name: OpenQuestions :many
-- The questions a profile is in that wait: those that wait for it first.
SELECT * FROM questions WHERE status = 'waiting' AND @handle::text IN (asker, asked)
ORDER BY waiting_for = @handle::text DESC, id;

-- name: GetQuestion :one
SELECT * FROM questions WHERE id = @id;

-- name: LockQuestion :one
SELECT * FROM questions WHERE id = @id FOR UPDATE;

-- name: CreateQuestion :one
INSERT INTO questions (title, asker, asked, waiting_for, task_id, parent_ids)
VALUES (@title, @asker, @asked, @asked, @task_id, coalesce(@parent_ids::text[], '{}'))
RETURNING *;

-- name: SetQuestion :one
-- Something was said in it, or it closed.
UPDATE questions SET status = @status, waiting_for = @waiting_for, closed_by = @closed_by, updated_at = now(),
    closed_at = CASE WHEN @status::text <> 'waiting' THEN now() END
WHERE id = @id
RETURNING *;

-- name: AddQuestionMessage :one
INSERT INTO question_messages (question_id, author, text, files, options)
VALUES (@question_id, @author, @text, @files, @options)
RETURNING *;

-- name: QuestionMessages :many
SELECT * FROM question_messages WHERE question_id = @question_id ORDER BY id;

-- name: QuestionHoldingTask :one
-- The oldest open question of a task that its asker needs answered to go on.
SELECT * FROM questions WHERE task_id = @task_id AND asker = @asker AND status = 'waiting' ORDER BY id LIMIT 1;

-- name: LastPersonOf :one
-- The person who wrote the latest of some events.
SELECT person FROM events WHERE id = ANY(@ids::text[]) AND person <> '' ORDER BY seq DESC LIMIT 1;

-- name: CancelQuestionsOf :many
-- The open questions of an agent that is going away.
UPDATE questions SET status = 'cancelled', waiting_for = '', closed_by = @by, closed_at = now(), updated_at = now()
WHERE status = 'waiting' AND @handle::text IN (asker, asked)
RETURNING *;
