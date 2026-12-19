-- +goose Up

-- Instagram, as WhatsApp is: an integration of the kind instagram is a Meta
-- app (the Instagram API with Instagram Login), with its id, its secret (in
-- api_key) and the verify token its webhooks are set up with, which Nexus
-- makes. Its accounts are the Instagram professional accounts that logged in
-- to it, as the numbers of an Evolution Go server are.
ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check CHECK (kind IN ('evolution', 'instagram'));
ALTER TABLE integrations ADD COLUMN app_id text NOT NULL DEFAULT '';       -- of a Meta app
ALTER TABLE integrations ADD COLUMN verify_token text NOT NULL DEFAULT ''; -- that Meta's webhooks send

CREATE TABLE instagrams (
    slug          text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    integration   text NOT NULL REFERENCES integrations (slug) ON DELETE CASCADE,
    name          text NOT NULL CHECK (name <> ''),
    account_id    text NOT NULL,                 -- the professional account, as webhooks name it
    username      text NOT NULL DEFAULT '',
    token         text NOT NULL CHECK (token <> ''), -- long-lived, never shown
    token_at      timestamptz NOT NULL DEFAULT now(), -- when it was given or last refreshed
    token_expires_at timestamptz,
    kinds         text[] NOT NULL,               -- that become events: message, comment
    enabled       boolean NOT NULL DEFAULT true,
    subscribed    boolean NOT NULL DEFAULT false, -- Meta sends its events to the app
    last_event_at timestamptz,
    last_error    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT instagrams_account UNIQUE (integration, account_id)
);

-- An event instagram.<slug>.enviar is sent by that account: its delivery to
-- "instagram:<slug>" counts in the event's status, as a WhatsApp number's does.
CREATE TABLE instagram_deliveries (
    event_id       text NOT NULL REFERENCES events ON DELETE CASCADE,
    instagram_slug text NOT NULL REFERENCES instagrams (slug) ON DELETE CASCADE,
    status         text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'pending', 'done')),
    reason         text,
    attempts       integer NOT NULL DEFAULT 0, -- sends that failed
    retry_at       timestamptz,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, instagram_slug)
);
CREATE INDEX instagram_deliveries_due ON instagram_deliveries (status, retry_at) WHERE status = 'new';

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
CREATE TRIGGER instagram_deliveries_status AFTER UPDATE OR DELETE ON instagram_deliveries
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
        ) AS d
    ) WHERE id = ev;
    RETURN NULL;
END $$;
-- +goose StatementEnd
DROP TABLE instagram_deliveries;
DROP TABLE instagrams;
DELETE FROM integrations WHERE kind = 'instagram';
ALTER TABLE integrations DROP COLUMN verify_token;
ALTER TABLE integrations DROP COLUMN app_id;
ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check CHECK (kind IN ('evolution'));
