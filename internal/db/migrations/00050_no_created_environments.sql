-- +goose Up

-- Nexus doesn't create environments, for now: an environment is a machine
-- that was there, connected by SSH. What 00049 added for the ones it would
-- create goes.
ALTER TABLE connections DROP COLUMN origin, DROP COLUMN made;

-- +goose Down
ALTER TABLE connections
    ADD COLUMN origin text NOT NULL DEFAULT 'connected' CHECK (origin IN ('connected', 'created')),
    ADD COLUMN made jsonb NOT NULL DEFAULT '{}';
