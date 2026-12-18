-- name: AskApproval :one
-- What an agent asked waits for a person; the same call asked again is the
-- one that waits already.
INSERT INTO approvals (agent_slug, what, method, path, body)
VALUES (@agent_slug, @what, @method, @path, @body)
ON CONFLICT (agent_slug, method, path, md5(body)) WHERE status = 'waiting' DO UPDATE SET what = excluded.what
RETURNING id, (xmax = 0)::boolean AS created;

-- name: ListApprovals :many
-- Those that wait, the oldest first, and then the latest decided. The
-- answers stay out: they are for who asked.
SELECT id, agent_slug, what, method, path, body, status, decided_by, decided_at, note, answer_code, created_at
FROM approvals
WHERE status = 'waiting' OR id IN (SELECT d.id FROM approvals d WHERE d.status <> 'waiting' ORDER BY d.decided_at DESC LIMIT 30)
ORDER BY (status = 'waiting') DESC, CASE WHEN status = 'waiting' THEN created_at END, decided_at DESC;

-- name: GetApproval :one
SELECT * FROM approvals WHERE id = @id;

-- name: DecideApproval :one
-- No rows if it doesn't wait any more.
UPDATE approvals SET status = @status, decided_by = @decided_by, decided_at = now(), note = @note
WHERE id = @id AND status = 'waiting'
RETURNING *;

-- name: AnswerApproval :exec
UPDATE approvals SET answer_code = @answer_code, answer = @answer WHERE id = @id;

-- name: TakeApprovalAnswer :one
-- The answer goes once to who asked, and is then forgotten: it may be a key.
UPDATE approvals a SET answer = NULL
FROM (SELECT o.id, o.answer FROM approvals o WHERE o.id = @id AND o.agent_slug = @agent_slug FOR UPDATE) old
WHERE a.id = old.id
RETURNING old.answer;
