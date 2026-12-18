-- +goose Up

CREATE TABLE users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    name          text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Login cookies. Only the hash of the token is stored.
CREATE TABLE user_sessions (
    token_hash bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Where models come from. Connecting one is setting its api_key, which is
-- never sent back to the UI. Only an available provider can be used.
CREATE TABLE providers (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug       text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    name       text NOT NULL,
    base_url   text NOT NULL DEFAULT '',
    api_key    text,
    available  boolean NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO providers (slug, name) VALUES
    ('opencode', 'OpenCode Go'),
    ('openai', 'OpenAI'),
    ('anthropic', 'Anthropic'),
    ('google', 'Google'),
    ('deepseek', 'DeepSeek');

-- Answers with what it was sent, to try the system without calling anyone.
INSERT INTO providers (slug, name, available) VALUES ('fake', 'Fake (testing)', true);

CREATE TABLE agents (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug          text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    name          text NOT NULL,
    prompt        text NOT NULL,
    provider_slug text NOT NULL REFERENCES providers (slug),
    model         text NOT NULL CHECK (model <> ''),
    effort        text NOT NULL DEFAULT '', -- empty: the model's default
    enabled       boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE subscriptions (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agent_slug text NOT NULL REFERENCES agents (slug) ON DELETE CASCADE,
    event_type text NOT NULL CHECK (event_type ~ '^[a-z0-9][a-z0-9._-]*$'),
    UNIQUE (event_type, agent_slug)
);

-- targets is fixed when the event is created, and deliveries has one entry
-- per target: {"<agent>": {"status": "new|pending|done", "reason": "..."}}.
-- After a failed turn the entry is still new and also has attempts (how many
-- failed) and retry_at (a unix time).
-- status follows from deliveries: new while nobody has read the event, done
-- once every target is done, pending in between.
CREATE TABLE events (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_type     text NOT NULL CHECK (event_type ~ '^[a-z0-9][a-z0-9._-]*$'),
    context        text NOT NULL DEFAULT '',
    agent          text REFERENCES agents (slug) ON DELETE SET NULL, -- directed to
    targets        text[] NOT NULL,
    deliveries     jsonb NOT NULL,
    status         text NOT NULL GENERATED ALWAYS AS (
        CASE
            WHEN NOT jsonb_path_exists(deliveries, '$.* ? (@.status != "done")') THEN 'done'
            WHEN NOT jsonb_path_exists(deliveries, '$.* ? (@.status != "new")') THEN 'new'
            ELSE 'pending'
        END) STORED,
    status_context text,
    source         text NOT NULL, -- user, cron:<slug>, sentinel:<slug>, agent:<slug>
    parent_ids     bigint[] NOT NULL DEFAULT '{}', -- the events that caused this one
    hops           integer NOT NULL DEFAULT 0
                   CONSTRAINT events_max_hops CHECK (hops <= 10), -- stops agents looping
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX events_open ON events USING gin (targets) WHERE status <> 'done';
CREATE INDEX events_source ON events (source, created_at);

-- Every change to an event is announced on the "events" channel by its id.
-- +goose StatementBegin
CREATE FUNCTION notify_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('events', NEW.id::text);
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER events_notify AFTER INSERT OR UPDATE ON events
    FOR EACH ROW EXECUTE FUNCTION notify_event();

-- A new or changed agent may have events waiting.
-- +goose StatementBegin
CREATE FUNCTION notify_agent() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('agents', NEW.slug);
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER agents_notify AFTER INSERT OR UPDATE ON agents
    FOR EACH ROW EXECUTE FUNCTION notify_agent();

CREATE TABLE crons (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug        text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    expression  text NOT NULL,
    agent_slug  text NOT NULL REFERENCES agents (slug) ON DELETE CASCADE,
    enabled     boolean NOT NULL DEFAULT true,
    last_run_at timestamptz
);

-- The code of a sentinel is in the repo; this only turns it on or off.
CREATE TABLE sentinels (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug        text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    enabled     boolean NOT NULL DEFAULT false
);

CREATE TABLE secrets (
    id    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key   text NOT NULL UNIQUE CHECK (key <> ''),
    value text NOT NULL -- never listed or logged
);

-- An agent has one open session at a time. What starts every request (system
-- prompt, tools, model) is fixed for the session, so the provider's prompt
-- cache keeps working.
CREATE TABLE agent_sessions (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agent_slug    text NOT NULL REFERENCES agents (slug) ON DELETE CASCADE,
    system        text NOT NULL,
    tools         text NOT NULL,
    provider_slug text NOT NULL REFERENCES providers (slug),
    model         text NOT NULL,
    effort        text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    closed_at     timestamptz
);

CREATE UNIQUE INDEX agent_sessions_open ON agent_sessions (agent_slug) WHERE closed_at IS NULL;

-- Append-only. body is the message's exact JSON, as text: jsonb would reorder
-- its keys and break the prompt cache.
CREATE TABLE session_messages (
    session_id bigint NOT NULL REFERENCES agent_sessions ON DELETE CASCADE,
    seq        integer NOT NULL,
    body       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, seq)
);

-- +goose Down
DROP TABLE session_messages, agent_sessions, secrets, sentinels, crons, events,
    subscriptions, agents, providers, user_sessions, users;
DROP FUNCTION notify_event, notify_agent;
