-- +goose Up

-- An event whatsapp.<slug>.enviar is sent by that number, so that agents
-- answer on WhatsApp: its delivery to "whatsapp:<slug>" counts in
-- the event's status, as a sentinel's does.
CREATE TABLE whatsapp_deliveries (
    event_id      text NOT NULL REFERENCES events ON DELETE CASCADE,
    whatsapp_slug text NOT NULL REFERENCES whatsapps (slug) ON DELETE CASCADE,
    status        text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'pending', 'done')),
    reason        text,
    attempts      integer NOT NULL DEFAULT 0, -- sends that failed
    retry_at      timestamptz,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, whatsapp_slug)
);
CREATE INDEX whatsapp_deliveries_due ON whatsapp_deliveries (status, retry_at) WHERE status = 'new';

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

CREATE TRIGGER whatsapp_deliveries_status AFTER UPDATE OR DELETE ON whatsapp_deliveries
    FOR EACH ROW EXECUTE FUNCTION update_event_status();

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
        UNION ALL
        SELECT 'whatsapp:' || whatsapp_slug, status, false, reason, attempts, retry_at
        FROM whatsapp_deliveries WHERE event_id = e.id
    ) AS d
), '{}')::jsonb AS deliveries
FROM events e;

-- +goose Down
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

DROP TABLE whatsapp_deliveries;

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
