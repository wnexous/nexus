-- +goose Up

-- Chatwoot, as WhatsApp and Instagram are: an integration of the kind
-- chatwoot is an account of a Chatwoot, with its address in url, its number
-- in app_id and an administrator's access token in api_key. What it has are
-- its inboxes, each with an agent bot that Nexus makes there.
ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check
    CHECK (kind IN ('evolution', 'instagram', 'google', 'microsoft', 'chatwoot'));

CREATE TABLE chatwoots (
    slug          text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    integration   text NOT NULL REFERENCES integrations (slug) ON DELETE CASCADE,
    name          text NOT NULL CHECK (name <> ''),
    inbox_id      bigint NOT NULL,
    inbox_name    text NOT NULL DEFAULT '',
    channel       text NOT NULL DEFAULT '',      -- of the inbox, like Channel::WebWidget
    bot_id        bigint NOT NULL,
    bot_name      text NOT NULL CHECK (bot_name <> ''), -- which customers see
    bot_token     text NOT NULL CHECK (bot_token <> ''),  -- never shown
    bot_secret    text NOT NULL CHECK (bot_secret <> ''), -- that signs its webhook, never shown
    enabled       boolean NOT NULL DEFAULT true, -- the bot is in the inbox
    last_event_at timestamptz,
    last_error    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chatwoots_inbox UNIQUE (integration, inbox_id)
);

-- An event chatwoot.<slug>.send is done by that inbox's bot: its delivery to
-- "chatwoot:<slug>" counts in the event's status, as a WhatsApp number's does.
CREATE TABLE chatwoot_deliveries (
    event_id      text NOT NULL REFERENCES events ON DELETE CASCADE,
    chatwoot_slug text NOT NULL REFERENCES chatwoots (slug) ON DELETE CASCADE,
    status        text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'pending', 'done')),
    reason        text,
    attempts      integer NOT NULL DEFAULT 0, -- that failed
    steps         integer NOT NULL DEFAULT 0, -- of what it asks, done already: a new try doesn't say them again
    retry_at      timestamptz,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, chatwoot_slug)
);
CREATE INDEX chatwoot_deliveries_due ON chatwoot_deliveries (status, retry_at) WHERE status = 'new';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION update_event_status() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    ev text := CASE WHEN TG_OP = 'DELETE' THEN OLD.event_id ELSE NEW.event_id END;
BEGIN
    PERFORM FROM events WHERE id = ev FOR NO KEY UPDATE;
    UPDATE events SET updated_at = now(), status = (
        SELECT CASE
            WHEN coalesce(bool_and(d.status = 'done'), true) THEN 'done'
            WHEN bool_and(d.status = 'new') THEN 'new'
            ELSE 'pending'
        END
        FROM (
            SELECT status FROM event_deliveries WHERE event_id = ev
            UNION ALL
            SELECT status FROM sentinel_deliveries WHERE event_id = ev
            UNION ALL
            SELECT status FROM whatsapp_deliveries WHERE event_id = ev
            UNION ALL
            SELECT status FROM instagram_deliveries WHERE event_id = ev
            UNION ALL
            SELECT status FROM chatwoot_deliveries WHERE event_id = ev
        ) AS d
    ) WHERE id = ev;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER chatwoot_deliveries_status AFTER UPDATE OR DELETE ON chatwoot_deliveries
    FOR EACH ROW EXECUTE FUNCTION update_event_status();

CREATE OR REPLACE VIEW event_feed AS
SELECT e.*, coalesce((
    SELECT jsonb_object_agg(d.receiver, jsonb_strip_nulls(jsonb_build_object(
        'status', d.status, 'directed', d.directed, 'reason', d.reason,
        'attempts', nullif(d.attempts, 0), 'retry_at', extract(epoch FROM d.retry_at),
        'reading', nullif(d.turn = 'running', false), 'waiting', nullif(d.turn = 'waiting', false))))
    FROM (
        SELECT d.agent_slug AS receiver, d.status, d.directed, d.reason, d.attempts, d.retry_at,
               CASE WHEN d.status = 'new' THEN
                   (SELECT t.status FROM turns t WHERE t.id = d.turn_id AND t.status IN ('running', 'waiting'))
               END AS turn
        FROM event_deliveries d WHERE d.event_id = e.id
        UNION ALL
        SELECT 'sentinel:' || sentinel_slug, status, false, reason, attempts, retry_at, NULL
        FROM sentinel_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'whatsapp:' || whatsapp_slug, status, false, reason, attempts, retry_at, NULL
        FROM whatsapp_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'instagram:' || instagram_slug, status, false, reason, attempts, retry_at, NULL
        FROM instagram_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'chatwoot:' || chatwoot_slug, status, false, reason, attempts, retry_at, NULL
        FROM chatwoot_deliveries WHERE event_id = e.id
    ) AS d
), '{}')::jsonb AS deliveries
FROM events e;

-- +goose Down
CREATE OR REPLACE VIEW event_feed AS
SELECT e.*, coalesce((
    SELECT jsonb_object_agg(d.receiver, jsonb_strip_nulls(jsonb_build_object(
        'status', d.status, 'directed', d.directed, 'reason', d.reason,
        'attempts', nullif(d.attempts, 0), 'retry_at', extract(epoch FROM d.retry_at),
        'reading', nullif(d.turn = 'running', false), 'waiting', nullif(d.turn = 'waiting', false))))
    FROM (
        SELECT d.agent_slug AS receiver, d.status, d.directed, d.reason, d.attempts, d.retry_at,
               CASE WHEN d.status = 'new' THEN
                   (SELECT t.status FROM turns t WHERE t.id = d.turn_id AND t.status IN ('running', 'waiting'))
               END AS turn
        FROM event_deliveries d WHERE d.event_id = e.id
        UNION ALL
        SELECT 'sentinel:' || sentinel_slug, status, false, reason, attempts, retry_at, NULL
        FROM sentinel_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'whatsapp:' || whatsapp_slug, status, false, reason, attempts, retry_at, NULL
        FROM whatsapp_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'instagram:' || instagram_slug, status, false, reason, attempts, retry_at, NULL
        FROM instagram_deliveries WHERE event_id = e.id
    ) AS d
), '{}')::jsonb AS deliveries
FROM events e;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION update_event_status() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    ev text := CASE WHEN TG_OP = 'DELETE' THEN OLD.event_id ELSE NEW.event_id END;
BEGIN
    PERFORM FROM events WHERE id = ev FOR NO KEY UPDATE;
    UPDATE events SET updated_at = now(), status = (
        SELECT CASE
            WHEN coalesce(bool_and(d.status = 'done'), true) THEN 'done'
            WHEN bool_and(d.status = 'new') THEN 'new'
            ELSE 'pending'
        END
        FROM (
            SELECT status FROM event_deliveries WHERE event_id = ev
            UNION ALL
            SELECT status FROM sentinel_deliveries WHERE event_id = ev
            UNION ALL
            SELECT status FROM whatsapp_deliveries WHERE event_id = ev
            UNION ALL
            SELECT status FROM instagram_deliveries WHERE event_id = ev
        ) AS d
    ) WHERE id = ev;
    RETURN NULL;
END $$;
-- +goose StatementEnd
DROP TABLE chatwoot_deliveries;
DROP TABLE chatwoots;
DELETE FROM integrations WHERE kind = 'chatwoot';
ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check
    CHECK (kind IN ('evolution', 'instagram', 'google', 'microsoft'));
