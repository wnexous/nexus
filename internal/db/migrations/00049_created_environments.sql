-- +goose Up

-- An environment is connected, a machine that was there, or created: a
-- container that Nexus asked the platform it runs on to start, on a network
-- that leads nowhere but through Nexus's gate. made is what Nexus keeps of
-- one it created: where it is on that platform, how big, and how it is
-- (creating, ready, failed, deleting).
ALTER TABLE connections
    ADD COLUMN origin text NOT NULL DEFAULT 'connected' CHECK (origin IN ('connected', 'created')),
    ADD COLUMN made jsonb NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE connections DROP COLUMN origin, DROP COLUMN made;
