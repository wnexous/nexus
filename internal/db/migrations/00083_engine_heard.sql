-- +goose Up

-- An engine in the motor keeps the conversation itself, and what Nexus wrote
-- in the session may not have reached it: a restart, or a motor that is out,
-- comes between the two, and the message was lost. engine_heard is the last
-- message of the session that the engine is known to have read; a turn that
-- goes on tells it again what came after.
ALTER TABLE agent_sessions ADD COLUMN engine_heard integer NOT NULL DEFAULT 0;
UPDATE agent_sessions s SET engine_heard = coalesce((SELECT max(m.seq) FROM session_messages m WHERE m.session_id = s.id), 0)
WHERE s.closed_at IS NULL;

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN engine_heard;
