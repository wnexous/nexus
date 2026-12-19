-- +goose Up

-- A Meta app logs its Instagram accounts in one of two ways, as Meta's app
-- dashboard calls them:
-- - instagram: the API setup with Instagram Login. Each account's token is
--   its own, on graph.instagram.com, and lasts 60 days unless refreshed.
-- - unified: the API setup with Unified Login (Facebook Login for Business),
--   which new Meta apps have instead. The token is a system user's, on
--   graph.facebook.com, of the accounts assigned to it, and doesn't expire.
-- The Meta apps there are already were of Instagram Login.
ALTER TABLE integrations ADD COLUMN login text NOT NULL DEFAULT '';
UPDATE integrations SET login = 'instagram' WHERE kind = 'instagram';
ALTER TABLE integrations ADD CONSTRAINT integrations_login
    CHECK (login IN ('', 'instagram', 'unified') AND (kind = 'instagram') = (login <> ''));

-- +goose Down
ALTER TABLE integrations DROP COLUMN login;
