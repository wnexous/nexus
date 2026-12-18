-- +goose Up

-- A third kind of engine: OpenAI's Codex, which runs in the motor as the
-- Claude Agent SDK does, and keeps its conversations there too.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus', 'claude', 'codex'));

-- +goose Down
-- Agents can't stay on an engine that no longer exists: there is no going
-- back while one is of that kind.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus', 'claude'));
