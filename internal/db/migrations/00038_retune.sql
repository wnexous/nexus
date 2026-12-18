-- +goose Up
-- A change to an agent's rules, instructions, provider, model or effort
-- counts at its next turn, in the same session. The messages another model
-- wrote go to the new one without that model's own fields (its reasoning):
-- those up to plain_until.
ALTER TABLE agent_sessions ADD COLUMN plain_until integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN plain_until;
