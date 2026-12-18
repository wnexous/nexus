-- +goose Up
-- A turn is saved as it happens: each message when it exists, and the turn
-- itself here. A turn that was interrupted goes on from its last message.
CREATE TABLE turns (
    id          text PRIMARY KEY DEFAULT nanoid(),
    agent_slug  text NOT NULL REFERENCES agents (slug) ON DELETE CASCADE,
    session_id  bigint NOT NULL REFERENCES agent_sessions ON DELETE CASCADE,
    -- running: a worker has it, or will at the next start. waiting: for the
    -- provider, until retry_at. The others are ends.
    status      text NOT NULL DEFAULT 'running'
                CHECK (status IN ('running', 'waiting', 'done', 'failed', 'stopped')),
    reason      text,                        -- why it waits, failed or was stopped
    retry_at    timestamptz,                 -- when a waiting turn goes on by itself
    waits       integer NOT NULL DEFAULT 0,  -- times in a row it waited for the provider
    stalled     integer NOT NULL DEFAULT 0,  -- starts in a row that added no message
    calls       integer NOT NULL DEFAULT 0,  -- model calls so far
    doing       text,                        -- what it is at right now
    doing_since timestamptz,
    stop        text,                        -- who asked it to stop
    started_at  timestamptz NOT NULL DEFAULT now(),
    ended_at    timestamptz
);

-- One worker per agent: an agent has at most one open turn.
CREATE UNIQUE INDEX turns_open ON turns (agent_slug) WHERE status IN ('running', 'waiting');
CREATE INDEX turns_agent ON turns (agent_slug, started_at DESC);

-- Pages follow turns on the "turns" channel.
-- +goose StatementBegin
CREATE FUNCTION notify_turn() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('turns', NEW.id);
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER turns_notify AFTER INSERT OR UPDATE ON turns
    FOR EACH ROW EXECUTE FUNCTION notify_turn();

-- Which turn wrote a message (null: before turns were kept), how long the
-- model call or the tool took, and what the call cost.
ALTER TABLE session_messages
    ADD COLUMN turn_id       text REFERENCES turns ON DELETE SET NULL,
    ADD COLUMN took_ms       integer,
    ADD COLUMN tokens_in     integer,
    ADD COLUMN tokens_out    integer,
    ADD COLUMN tokens_cached integer;

-- The turn that has an event, or had it last. An event is being read while
-- its delivery is new and that turn is open; reading said so before.
ALTER TABLE event_deliveries ADD COLUMN turn_id text REFERENCES turns ON DELETE SET NULL;
CREATE INDEX event_deliveries_turn ON event_deliveries (turn_id) WHERE turn_id IS NOT NULL;

-- What an agent emits happens once: the event carries the call that made
-- it, and the same call again finds it.
ALTER TABLE events ADD COLUMN dedupe text;
CREATE UNIQUE INDEX events_dedupe ON events (dedupe) WHERE dedupe IS NOT NULL;

DROP VIEW event_feed;
ALTER TABLE event_deliveries DROP COLUMN reading;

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
    ) AS d
), '{}')::jsonb AS deliveries
FROM events e;

-- +goose Down
-- The code before can't go on in a session where a turn did not end well,
-- which may hold calls without results: those sessions are closed. And it
-- numbers a session's messages from 0, where turns number them from 1.
UPDATE agent_sessions SET closed_at = now()
WHERE closed_at IS NULL AND id IN (SELECT session_id FROM turns WHERE status <> 'done');
UPDATE session_messages SET seq = -seq
WHERE session_id IN (SELECT session_id FROM session_messages GROUP BY session_id HAVING min(seq) = 1);
UPDATE session_messages SET seq = -seq - 1 WHERE seq < 0;
DROP VIEW event_feed;
ALTER TABLE event_deliveries ADD COLUMN reading boolean NOT NULL DEFAULT false;
DROP INDEX events_dedupe;
ALTER TABLE events DROP COLUMN dedupe;
ALTER TABLE event_deliveries DROP COLUMN turn_id;
ALTER TABLE session_messages
    DROP COLUMN turn_id, DROP COLUMN took_ms, DROP COLUMN tokens_in, DROP COLUMN tokens_out, DROP COLUMN tokens_cached;
DROP TABLE turns;
DROP FUNCTION notify_turn;

CREATE VIEW event_feed AS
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
