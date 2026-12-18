-- +goose Up

-- A connection may be for every agent, even the ones created later.
ALTER TABLE connections ADD COLUMN all_agents boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE connections DROP COLUMN all_agents;
