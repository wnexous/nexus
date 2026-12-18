-- +goose Up

-- Sentinels are now scripts kept here, which Deno runs for each event of a
-- type they subscribe to, so that changing one needs no new build.
-- A script returns an output, and a sentinel creates an event with it every
-- time there is one, or when it changes.
ALTER TABLE sentinels
    ADD COLUMN code        text NOT NULL DEFAULT '',
    ADD COLUMN fires       text NOT NULL DEFAULT 'change' CHECK (fires IN ('change', 'output')),
    ADD COLUMN secrets     text[] NOT NULL DEFAULT '{}', -- the keys of those it may read
    ADD COLUMN last_output text, -- null if it never ran
    ADD COLUMN last_run_at timestamptz,
    ADD COLUMN last_error  text,
    ADD COLUMN last_log    text NOT NULL DEFAULT '', -- what it printed last time
    ADD COLUMN updated_at  timestamptz NOT NULL DEFAULT now(),
    ADD CONSTRAINT sentinels_name_check CHECK (name <> '');
ALTER TABLE sentinels ALTER COLUMN enabled SET DEFAULT true;

-- The types of events a sentinel runs for, which may be patterns, like an
-- agent's subscriptions.
CREATE TABLE sentinel_subscriptions (
    sentinel_slug text NOT NULL REFERENCES sentinels (slug) ON DELETE CASCADE,
    event_type    text NOT NULL CHECK (event_type ~ '^[a-z0-9._*-]+$' AND (event_type = '*' OR event_type ~ '[a-z0-9]')),
    PRIMARY KEY (sentinel_slug, event_type)
);

-- Like event_deliveries, for sentinels.
CREATE TABLE sentinel_deliveries (
    event_id      text NOT NULL REFERENCES events ON DELETE CASCADE,
    sentinel_slug text NOT NULL REFERENCES sentinels (slug) ON DELETE CASCADE,
    status        text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'pending', 'done')),
    reason        text,
    attempts      integer NOT NULL DEFAULT 0, -- runs about it that failed
    retry_at      timestamptz,                -- when to try again after a failure
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, sentinel_slug)
);
CREATE INDEX sentinel_deliveries_inbox ON sentinel_deliveries (sentinel_slug, status, retry_at) WHERE status <> 'done';

-- An event's status counts the deliveries to sentinels too. One that loses
-- all of them, when its sentinels are deleted, is done.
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
        ) AS d
    ) WHERE id = ev;
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER sentinel_deliveries_status AFTER UPDATE OR DELETE ON sentinel_deliveries
    FOR EACH ROW EXECUTE FUNCTION update_event_status();

-- Deliveries to sentinels are in the feed as "sentinel:<slug>".
CREATE OR REPLACE VIEW event_feed AS
SELECT e.*, coalesce((
    SELECT jsonb_object_agg(d.receiver, jsonb_strip_nulls(jsonb_build_object(
        'status', d.status, 'directed', d.directed, 'reason', d.reason,
        'attempts', nullif(d.attempts, 0), 'retry_at', extract(epoch FROM d.retry_at))))
    FROM (
        SELECT agent_slug AS receiver, status, directed, reason, attempts, retry_at
        FROM event_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'sentinel:' || sentinel_slug, status, false, reason, attempts, retry_at
        FROM sentinel_deliveries WHERE event_id = e.id
    ) AS d
), '{}')::jsonb AS deliveries
FROM events e;

-- The sentinel there was becomes a script, run by a cron every hour.
-- +goose StatementBegin
UPDATE sentinels SET code = $code$// A lista de modelos do OpenCode Go. Roda com o cron de hora em hora e avisa quando muda.
const url = "https://opencode.ai/inference/go/v1/models";

export default async function () {
  const res = await fetch(url);
  if (!res.ok) throw new Error(`GET ${url}: ${res.status}`);
  const { data } = await res.json();
  const models = data.map((m) => m.id).sort();
  return "Modelos do OpenCode Go:\n" + models.map((m) => "- " + m).join("\n");
}
$code$
WHERE slug = 'opencode-modelos';
-- +goose StatementEnd
INSERT INTO crons (slug, name, description, expression, event_type, enabled)
SELECT slug, name, 'Hora de olhar.', '0 * * * *', 'cron.' || slug, enabled
FROM sentinels WHERE slug = 'opencode-modelos'
ON CONFLICT DO NOTHING;
INSERT INTO sentinel_subscriptions (sentinel_slug, event_type)
SELECT slug, 'cron.' || slug FROM sentinels WHERE slug = 'opencode-modelos';

-- +goose Down
DELETE FROM crons WHERE slug = 'opencode-modelos' AND event_type = 'cron.opencode-modelos';

CREATE OR REPLACE VIEW event_feed AS
SELECT e.*, coalesce((
    SELECT jsonb_object_agg(d.agent_slug, jsonb_strip_nulls(jsonb_build_object(
        'status', d.status, 'directed', d.directed, 'reason', d.reason,
        'attempts', nullif(d.attempts, 0), 'retry_at', extract(epoch FROM d.retry_at))))
    FROM event_deliveries d WHERE d.event_id = e.id
), '{}')::jsonb AS deliveries
FROM events e;

DROP TABLE sentinel_deliveries, sentinel_subscriptions;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION update_event_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM FROM events WHERE id = NEW.event_id FOR NO KEY UPDATE;
    UPDATE events SET updated_at = now(), status = (
        SELECT CASE
            WHEN bool_and(status = 'done') THEN 'done'
            WHEN bool_and(status = 'new') THEN 'new'
            ELSE 'pending'
        END
        FROM event_deliveries WHERE event_id = NEW.event_id
    ) WHERE id = NEW.event_id;
    RETURN NULL;
END $$;
-- +goose StatementEnd

ALTER TABLE sentinels
    DROP COLUMN code, DROP COLUMN fires, DROP COLUMN secrets, DROP COLUMN last_output, DROP COLUMN last_run_at,
    DROP COLUMN last_error, DROP COLUMN last_log, DROP COLUMN updated_at,
    DROP CONSTRAINT sentinels_name_check;
ALTER TABLE sentinels ALTER COLUMN enabled SET DEFAULT false;
