-- +goose Up

-- Each webhook sends headers of its own, name to
-- value, as the place it posts to wants (an Authorization, an API key); the
-- secret that signed the body goes. The values are never listed: they are
-- usually keys. There was no webhook when it went.
ALTER TABLE webhooks ADD COLUMN headers jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(headers) = 'object');
ALTER TABLE webhooks DROP COLUMN secret;

-- +goose Down
ALTER TABLE webhooks ADD COLUMN secret text NOT NULL DEFAULT '';
ALTER TABLE webhooks DROP COLUMN headers;
