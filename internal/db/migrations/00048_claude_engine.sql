-- +goose Up

-- A second kind of engine: the Claude Agent SDK, which runs apart from
-- Nexus, in the motor. A session made by it is a conversation the SDK keeps,
-- which Nexus names by the SDK's own id; a session never changes kinds, so
-- an agent moved to an engine of another kind starts a new one.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus', 'claude'));

ALTER TABLE agent_sessions
    ADD COLUMN engine_kind text NOT NULL DEFAULT 'nexus',
    ADD COLUMN engine_session text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN engine_kind, DROP COLUMN engine_session;

-- Agents can't stay on an engine that no longer exists: there is no going
-- back while one is of the other kind.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus'));
