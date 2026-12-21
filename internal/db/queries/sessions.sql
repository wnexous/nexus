-- name: OpenSession :one
-- The agent's current session; no rows if it has none.
SELECT * FROM agent_sessions WHERE agent_slug = @agent_slug AND closed_at IS NULL;

-- name: GetSession :one
SELECT * FROM agent_sessions WHERE id = @id;

-- name: CreateSession :one
INSERT INTO agent_sessions (agent_slug, system, tools, provider_slug, model, effort, files, tools_seen, engine_kind)
VALUES (@agent_slug, @system, @tools, @provider_slug, @model, @effort, coalesce(@files::jsonb, '{}'),
        coalesce(@tools_seen::jsonb, '{}'), coalesce(nullif(@engine_kind::text, ''), 'nexus'))
RETURNING *;

-- name: SetEngineSession :exec
-- The id by which the session's engine knows the conversation.
UPDATE agent_sessions SET engine_session = @engine_session WHERE id = @id;

-- name: SetEnginePrompt :exec
-- The sum of what Nexus said at the start of the engine's conversation, as
-- the conversation has it.
UPDATE agent_sessions SET engine_prompt = @engine_prompt WHERE id = @id;

-- name: SetEngineHeard :exec
-- The last message of the session that its engine is known to have read.
UPDATE agent_sessions SET engine_heard = @engine_heard WHERE id = @id AND engine_heard < @engine_heard;

-- name: CloseSession :exec
-- The agent's next turn starts a new session.
UPDATE agent_sessions SET closed_at = now() WHERE agent_slug = @agent_slug AND closed_at IS NULL;

-- name: CloseSessionByID :exec
UPDATE agent_sessions SET closed_at = now() WHERE id = @id;

-- name: SetSessionFiles :exec
UPDATE agent_sessions SET files = @files WHERE id = @id;

-- name: SetSessionTools :exec
-- The tools the session last saw: each one's name and the hash of its definition.
UPDATE agent_sessions SET tools_seen = @tools_seen WHERE id = @id;

-- name: LockSession :one
-- Keeps the session open until the transaction ends; no rows if it was closed.
SELECT id FROM agent_sessions WHERE id = @id AND closed_at IS NULL FOR UPDATE;

-- name: SessionMessages :many
SELECT seq, body, tokens_in, tokens_out FROM session_messages WHERE session_id = @session_id ORDER BY seq;

-- name: AddMessage :exec
-- seq is the next of the session: if two wrote the same, one fails.
INSERT INTO session_messages (session_id, seq, body, turn_id, took_ms, tokens_in, tokens_out, tokens_cached)
VALUES (@session_id, @seq, @body, sqlc.narg(turn_id), sqlc.narg(took_ms), sqlc.narg(tokens_in), sqlc.narg(tokens_out),
        sqlc.narg(tokens_cached));

-- name: RetuneSession :one
-- Brings the session to the agent as it is now. With another model, the
-- messages there are become plain: the new one can't read the old one's own.
UPDATE agent_sessions s SET system = @system, provider_slug = @provider_slug, model = @model, effort = @effort,
    plain_until = CASE WHEN @plain::boolean
        THEN (SELECT coalesce(max(seq), 0) FROM session_messages m WHERE m.session_id = s.id)
        ELSE plain_until END
WHERE id = @id
RETURNING *;

-- name: TurnStart :one
-- The seq of the first message a turn has in a session; 0 if it has none.
SELECT coalesce(min(seq), 0)::int FROM session_messages WHERE session_id = @session_id AND turn_id = @turn_id::text;

-- name: AddMessageWritten :exec
-- More that the model wrote in a turn than its calls told, kept with one of
-- them.
UPDATE session_messages SET tokens_out = coalesce(tokens_out, 0) + @more::integer
WHERE session_id = @session_id AND seq = @seq;

-- name: SetMessageTokens :exec
-- The tokens of a call to the model that told them only after what it wrote
-- was kept.
UPDATE session_messages SET tokens_in = @tokens_in, tokens_out = @tokens_out, tokens_cached = @tokens_cached
WHERE session_id = @session_id AND seq = @seq;
