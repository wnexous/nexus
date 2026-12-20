-- +goose Up
-- Who made an event, when a person made it: their handle. The source stays
-- "user", and the agent that gets the event is told who the person is.
ALTER TABLE events ADD COLUMN person text NOT NULL DEFAULT '';

-- The feed takes the new column: e.* is fixed when a view is made.
DROP VIEW event_feed;
CREATE VIEW event_feed AS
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
DROP VIEW event_feed;
ALTER TABLE events DROP COLUMN person;
CREATE VIEW event_feed AS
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
