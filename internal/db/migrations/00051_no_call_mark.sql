-- +goose Up

-- An agent's mark of model calls goes: at each multiple of it in a turn
-- Nexus told a person, and the turn went on. What it told is on the agent's
-- page as the turn goes, and what stops an agent that goes in circles is
-- another thing, which stays: the same call with the same result, six times.
ALTER TABLE agents DROP COLUMN max_calls;

-- +goose Down
ALTER TABLE agents
    ADD COLUMN max_calls integer NOT NULL DEFAULT 20 CONSTRAINT agents_max_calls CHECK (max_calls >= 0);
