-- name: OpenTurn :one
-- The agent's turn that hasn't ended; no rows if it has none.
SELECT * FROM turns WHERE agent_slug = @agent AND status IN ('running', 'waiting');

-- name: CreateTurn :one
INSERT INTO turns (agent_slug, session_id) VALUES (@agent, @session_id) RETURNING *;

-- name: GetTurn :one
SELECT * FROM turns WHERE id = @id;

-- name: StartTurn :one
-- A worker takes the turn up, at first or again. stalled counts the starts
-- since its last message.
UPDATE turns SET status = 'running', retry_at = NULL, stalled = stalled + 1 WHERE id = @id RETURNING *;

-- name: TurnCalled :exec
-- The model answered: the turn is alive, and whatever it waited for passed.
UPDATE turns SET calls = calls + 1, stalled = 0, waits = 0, reason = NULL WHERE id = @id;

-- name: TurnReviewed :exec
-- Nexus asked the turn to check what it delivered: a turn is asked once.
UPDATE turns SET reviewed = true WHERE id = @id;

-- name: TurnDoing :exec
-- What the turn is at now, for whoever watches; null when at nothing.
UPDATE turns SET doing = sqlc.narg(doing), doing_since = CASE WHEN sqlc.narg(doing)::text IS NULL THEN NULL ELSE now() END
WHERE id = @id;

-- name: MoveTurn :exec
-- The turn goes on in another session, after the old one was summed up.
UPDATE turns SET session_id = @session_id WHERE id = @id;

-- name: WaitTurn :one
-- The provider is out: the turn waits and goes on by itself, in 5 minutes
-- the first time and every 15 after that; at once if it was asked to stop.
-- To wait is not to stall: a long outage doesn't fail a turn.
UPDATE turns
SET status = 'waiting', reason = @reason::text, waits = waits + 1, stalled = 0, doing = NULL, doing_since = NULL,
    retry_at = CASE WHEN stop IS NOT NULL THEN now()
                    WHEN waits = 0 THEN now() + interval '5 minutes'
                    ELSE now() + interval '15 minutes' END
WHERE id = @id
RETURNING *;

-- name: DelayTurn :exec
-- The turn can't be taken up now, for a reason that may pass, like the
-- files being out: it is tried again in a minute. It counts as a stall.
UPDATE turns
SET status = 'waiting', reason = @reason::text, doing = NULL, doing_since = NULL, retry_at = now() + interval '1 minute'
WHERE id = @id;

-- name: UnstallTurn :exec
-- Nexus chose to stop while the turn ran: that is not the turn's fault.
UPDATE turns SET stalled = greatest(stalled - 1, 0) WHERE id = @id;

-- name: EndTurn :exec
UPDATE turns
SET status = @status, reason = sqlc.narg(reason), retry_at = NULL, doing = NULL, doing_since = NULL, ended_at = now()
WHERE id = @id;

-- name: StopTurn :execrows
-- Asks the agent's open turn to stop: it does between two steps. A waiting
-- one is taken up now, to stop.
UPDATE turns SET stop = @by::text, retry_at = CASE WHEN status = 'waiting' THEN now() ELSE retry_at END
WHERE agent_slug = @agent AND status IN ('running', 'waiting');

-- name: HurryTurn :execrows
-- A waiting turn tries again now.
UPDATE turns SET retry_at = now() WHERE agent_slug = @agent AND status = 'waiting';

-- name: WakeAgents :exec
-- Tells the runner that an agent may have something to do.
SELECT pg_notify('agents', @agent::text);

-- name: AgentTurns :many
-- An agent's latest turns, the newest first.
SELECT * FROM turns WHERE agent_slug = @agent ORDER BY started_at DESC LIMIT @max_turns;

-- name: LastTurns :many
-- Each agent's open turn, or else its last one.
SELECT DISTINCT ON (agent_slug) * FROM turns
ORDER BY agent_slug, (status IN ('running', 'waiting')) DESC, started_at DESC;

-- name: TurnMessages :many
-- A turn's messages, in order, after a seq: its journal.
SELECT m.session_id, m.seq, m.body, m.created_at, m.took_ms, m.tokens_in, m.tokens_out, m.tokens_cached
FROM session_messages m
WHERE m.turn_id = @turn_id AND (m.session_id, m.seq) > (@after_session::bigint, @after_seq::int)
ORDER BY m.session_id, m.seq
LIMIT @max_messages;

-- name: LastMessageAt :one
-- When a turn last wrote a message; no rows if it wrote none.
SELECT created_at FROM session_messages WHERE turn_id = @turn_id ORDER BY created_at DESC LIMIT 1;

-- name: TurnTold :many
-- What Nexus told the model in a turn, after a message of its session.
SELECT (m.body::jsonb->>'content')::text AS text
FROM session_messages m
WHERE m.turn_id = @turn_id AND m.seq > @after AND m.body::jsonb->>'role' = 'user' AND jsonb_typeof(m.body::jsonb->'content') = 'string'
ORDER BY m.seq;

-- name: TurnSaid :many
-- What the model wrote as text in a turn, the newest first: what the agent
-- says while it works, which who watches it sees.
SELECT m.created_at, (m.body::jsonb->>'content')::text AS text
FROM session_messages m
WHERE m.turn_id = @turn_id::text AND m.body::jsonb->>'role' = 'assistant' AND jsonb_typeof(m.body::jsonb->'content') = 'string'
  AND btrim(m.body::jsonb->>'content') NOT IN ('', '(end of turn)')
ORDER BY m.session_id DESC, m.seq DESC
LIMIT @max_lines;
