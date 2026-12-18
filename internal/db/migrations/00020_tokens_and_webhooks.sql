-- +goose Up

-- Tokens to use the API from elsewhere, as a person. Only their hash is kept.
CREATE TABLE api_tokens (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         text NOT NULL CHECK (name <> ''),
    token_hash   bytea NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

-- Webhooks: each event of a type they listen to is POSTed to their URL.
CREATE TABLE webhooks (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug         text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    name         text NOT NULL CHECK (name <> ''),
    url          text NOT NULL CHECK (url ~ '^https?://'),
    secret       text NOT NULL DEFAULT '', -- signs the body, if not empty; never listed
    enabled      boolean NOT NULL DEFAULT true,
    last_sent_at timestamptz,
    last_status  integer, -- of the last answer, if any
    last_error   text,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE webhook_subscriptions (
    webhook_slug text NOT NULL REFERENCES webhooks (slug) ON DELETE CASCADE,
    event_type   text NOT NULL CHECK (event_type ~ '^[a-z0-9._*-]+$' AND (event_type = '*' OR event_type ~ '[a-z0-9]')),
    PRIMARY KEY (webhook_slug, event_type)
);

-- What is still to send. Sent ones go away; they don't count in an event's
-- status, which is about agents and sentinels.
CREATE TABLE webhook_deliveries (
    event_id     text NOT NULL REFERENCES events ON DELETE CASCADE,
    webhook_slug text NOT NULL REFERENCES webhooks (slug) ON DELETE CASCADE,
    attempts     integer NOT NULL DEFAULT 0,
    retry_at     timestamptz,
    PRIMARY KEY (event_id, webhook_slug)
);

-- +goose Down
DROP TABLE webhook_deliveries, webhook_subscriptions, webhooks, api_tokens;
