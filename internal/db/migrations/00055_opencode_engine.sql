-- +goose Up

-- A fourth kind of engine: OpenCode, the open agent, which runs in the motor
-- as the Claude Agent SDK and Codex do, and keeps its conversations there.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus', 'claude', 'codex', 'opencode'));

-- +goose Down
-- Agents can't stay on an engine that no longer exists: there is no going
-- back while one is of that kind.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus', 'claude', 'codex'));
