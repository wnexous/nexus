-- +goose Up

-- Google and Microsoft accounts, as Instagram's are: an integration of the
-- kind google or microsoft is an OAuth app (its client id in app_id, its
-- secret in api_key, and in url where its people log in), and its accounts
-- are the ones that logged in to it, each giving the services chosen then:
-- mail, files, calendar, contacts. Nexus keeps their tokens, never shown,
-- calls the services for agents, and makes an event of each new email.
ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check
    CHECK (kind IN ('evolution', 'instagram', 'google', 'microsoft'));

CREATE TABLE accounts (
    slug          text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    integration   text NOT NULL REFERENCES integrations (slug) ON DELETE CASCADE,
    name          text NOT NULL CHECK (name <> ''),
    email         text NOT NULL,
    services      text[] NOT NULL,             -- that it gave: mail, mail_send, files, ...
    scopes        text NOT NULL DEFAULT '',    -- as the provider granted them
    refresh_token text NOT NULL CHECK (refresh_token <> ''), -- never shown
    access_token  text NOT NULL DEFAULT '',
    access_expires_at timestamptz,
    enabled       boolean NOT NULL DEFAULT true,
    mail_cursor   text NOT NULL DEFAULT '',    -- where the new emails start
    mail_checked_at timestamptz,
    last_event_at timestamptz,
    last_error    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT accounts_email UNIQUE (integration, email)
);

-- +goose Down
DROP TABLE accounts;
DELETE FROM integrations WHERE kind IN ('google', 'microsoft');
ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check CHECK (kind IN ('evolution', 'instagram'));
