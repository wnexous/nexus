-- +goose Up
-- The plan an agent keeps of what it is doing: its steps, in order, each
-- {"text", "status": "done" | "doing" | "todo", "since"}. The agent replaces
-- it whole with its plan tool, and people see it on the agent's page.
ALTER TABLE agents
    ADD COLUMN plan    jsonb NOT NULL DEFAULT '[]',
    ADD COLUMN plan_at timestamptz;  -- when it last changed

-- +goose Down
ALTER TABLE agents DROP COLUMN plan, DROP COLUMN plan_at;
