-- +goose Up

-- How many tokens an agent's conversation has when Nexus has it summed up
-- and starts another with the summary. 0 is Nexus's own number.
ALTER TABLE agents
    ADD COLUMN summary_at integer NOT NULL DEFAULT 0
        CONSTRAINT agents_summary_at CHECK (summary_at = 0 OR summary_at BETWEEN 20000 AND 2000000);

-- +goose Down
ALTER TABLE agents DROP COLUMN summary_at;
