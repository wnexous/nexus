-- +goose Up

-- A fifth kind of engine: Antigravity, Google's agy, which runs in the motor
-- as Codex does, on a Google AI plan that agy itself is signed in to.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus', 'claude', 'codex', 'opencode', 'antigravity'));

-- +goose Down
-- Agents can't stay on an engine that no longer exists: there is no going
-- back while one is of that kind.
ALTER TABLE engines
    DROP CONSTRAINT engines_kind_check,
    ADD CONSTRAINT engines_kind_check CHECK (kind IN ('nexus', 'claude', 'codex', 'opencode'));
