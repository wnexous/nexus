-- +goose Up
-- reading: a turn of the agent has the event and has not finished. It is
-- still new until the turn ends, done or failed.
ALTER TABLE event_deliveries ADD COLUMN reading boolean NOT NULL DEFAULT false;

CREATE OR REPLACE VIEW event_feed AS
SELECT e.*, coalesce((
    SELECT jsonb_object_agg(d.receiver, jsonb_strip_nulls(jsonb_build_object(
        'status', d.status, 'directed', d.directed, 'reason', d.reason,
        'attempts', nullif(d.attempts, 0), 'retry_at', extract(epoch FROM d.retry_at),
        'reading', nullif(d.reading, false))))
    FROM (
        SELECT agent_slug AS receiver, status, directed, reason, attempts, retry_at, reading
        FROM event_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'sentinel:' || sentinel_slug, status, false, reason, attempts, retry_at, false
        FROM sentinel_deliveries WHERE event_id = e.id
        UNION ALL
        SELECT 'whatsapp:' || whatsapp_slug, status, false, reason, attempts, retry_at, false
        FROM whatsapp_deliveries WHERE event_id = e.id
    ) AS d
), '{}')::jsonb AS deliveries
FROM events e;

-- +goose Down
DROP VIEW event_feed;
CREATE VIEW event_feed AS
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

ALTER TABLE event_deliveries DROP COLUMN reading;
