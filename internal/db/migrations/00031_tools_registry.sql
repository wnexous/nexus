-- +goose Up
-- The tools are no longer a copy in each session: they come from the code at
-- each call. A session only remembers which it last saw, by name and hash, so
-- that the agent is told when they change. tools stays, as history.
ALTER TABLE agent_sessions ADD COLUMN tools_seen jsonb NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN tools_seen;
