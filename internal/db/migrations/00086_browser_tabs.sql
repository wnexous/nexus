-- +goose Up
-- Each agent works in a tab of its own, so each may ask for help in its own:
-- a request is of a tab, which Chrome names, and an agent has one at a time in
-- a browser, not the browser one in all.
ALTER TABLE browser_requests ADD COLUMN target text NOT NULL DEFAULT '';
-- Whose each tab is, as [{target, agent}], the last one used last: Nexus
-- restarts, Chrome doesn't, and each agent finds its own again.
ALTER TABLE browsers ADD COLUMN owners jsonb NOT NULL DEFAULT '[]';
DROP INDEX browser_requests_open;
CREATE UNIQUE INDEX browser_requests_open ON browser_requests (browser_slug, agent_slug) WHERE status = 'open';

-- +goose Down
DROP INDEX browser_requests_open;
CREATE UNIQUE INDEX browser_requests_open ON browser_requests (browser_slug) WHERE status = 'open';
ALTER TABLE browser_requests DROP COLUMN target;
ALTER TABLE browsers DROP COLUMN owners;
