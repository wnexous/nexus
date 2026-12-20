-- +goose Up

-- Whether the sites of a browser may show notifications, and each one
-- becomes an event browser.<slug>.notificacao; and the time, in Chrome's
-- seconds, of the last one of a service worker that became one, so that
-- what Chrome kept while Nexus was away comes once.
ALTER TABLE browsers ADD COLUMN notifications boolean NOT NULL DEFAULT false;
ALTER TABLE browsers ADD COLUMN notified_at double precision NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE browsers DROP COLUMN notified_at;
ALTER TABLE browsers DROP COLUMN notifications;
