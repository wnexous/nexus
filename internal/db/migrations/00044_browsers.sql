-- +goose Up
-- A browser: a Chrome with its own saved data, which agents drive and people
-- watch and drive. Its data, the logins above all, is with the browsers'
-- host, not here.
CREATE TABLE browsers (
    slug         text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
    name         text NOT NULL CHECK (name <> ''),
    description  text NOT NULL DEFAULT '', -- for agents: what it is for, what is logged in
    enabled      boolean NOT NULL DEFAULT true,
    all_agents   boolean NOT NULL DEFAULT false,
    idle_minutes integer NOT NULL DEFAULT 15 CHECK (idle_minutes BETWEEN 1 AND 1440),
    tabs         jsonb NOT NULL DEFAULT '[]', -- the URLs that were open when it last closed
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE browser_agents (
    browser_slug text NOT NULL REFERENCES browsers(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    agent_slug   text NOT NULL REFERENCES agents(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    PRIMARY KEY (browser_slug, agent_slug)
);

-- What was done in a browser, and by whom. Never what a person typed.
CREATE TABLE browser_actions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    browser_slug text NOT NULL REFERENCES browsers(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    at           timestamptz NOT NULL DEFAULT now(),
    actor        text NOT NULL, -- agent:<slug>, user or nexus
    kind         text NOT NULL, -- open, click, type, key, see, ask, take, give, close, start, stop, crash
    url          text NOT NULL DEFAULT '',
    detail       text NOT NULL DEFAULT ''
);
CREATE INDEX browser_actions_browser ON browser_actions (browser_slug, id DESC);

-- An agent asking a person to do in a browser what it can't: log in, type a
-- code, solve a captcha. One open at a time for each browser.
CREATE TABLE browser_requests (
    id           text PRIMARY KEY DEFAULT nanoid(),
    browser_slug text NOT NULL REFERENCES browsers(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    agent_slug   text NOT NULL REFERENCES agents(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    reason       text NOT NULL CHECK (reason <> ''),
    parent_ids   text[] NOT NULL DEFAULT '{}',
    status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done', 'declined', 'expired')),
    note         text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    closed_at    timestamptz
);
CREATE UNIQUE INDEX browser_requests_open ON browser_requests (browser_slug) WHERE status = 'open';

-- +goose Down
DROP TABLE browser_requests;
DROP TABLE browser_actions;
DROP TABLE browser_agents;
DROP TABLE browsers;
