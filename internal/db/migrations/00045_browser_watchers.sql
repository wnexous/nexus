-- +goose Up
-- A browser that stays open: it doesn't close by itself, and Nexus opens it
-- again when it finds it closed.
ALTER TABLE browsers ADD COLUMN keep_open boolean NOT NULL DEFAULT false;

-- A watcher: a script that runs in the pages of a site, in a browser, and
-- tells Nexus when something happens there. What it tells becomes an event
-- browser.<browser>.vigia.<slug>.
CREATE TABLE browser_watchers (
    browser_slug  text NOT NULL REFERENCES browsers(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    slug          text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
    name          text NOT NULL CHECK (name <> ''),
    url           text NOT NULL CHECK (url <> ''), -- the page to keep open; the script runs in the pages of its site
    script        text NOT NULL CHECK (script <> ''),
    agents        text[] NOT NULL DEFAULT '{}', -- to direct its events to, besides who subscribes
    only_changes  boolean NOT NULL DEFAULT true, -- tell only what differs from what it last told
    max_per_hour  integer NOT NULL DEFAULT 20 CHECK (max_per_hour BETWEEN 1 AND 600),
    enabled       boolean NOT NULL DEFAULT true,
    last_payload  text, -- what it last told; null before the first
    last_event_at timestamptz,
    last_error    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (browser_slug, slug)
);

-- +goose Down
DROP TABLE browser_watchers;
ALTER TABLE browsers DROP COLUMN keep_open;
