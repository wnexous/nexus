-- +goose Up

-- How each agent is doing with each event: one row per agent that receives
-- it, fixed when the event is created. An agent with deliveries can't be
-- deleted (it can be disabled), so the history stays.
CREATE TABLE event_deliveries (
    event_id   text NOT NULL REFERENCES events ON DELETE CASCADE,
    agent_slug text NOT NULL REFERENCES agents (slug),
    directed   boolean NOT NULL, -- to this agent, not just by subscription
    status     text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'pending', 'done')),
    reason     text,
    attempts   integer NOT NULL DEFAULT 0, -- turns about it that failed
    retry_at   timestamptz,                -- when to try again after a failure
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, agent_slug)
);
CREATE INDEX event_deliveries_inbox ON event_deliveries (agent_slug, status, retry_at) WHERE status <> 'done';

INSERT INTO event_deliveries (event_id, agent_slug, directed, status, reason, attempts, retry_at, updated_at)
SELECT e.id, a.slug, a.slug IS NOT DISTINCT FROM e.agent, d.value ->> 'status', d.value ->> 'reason',
       coalesce((d.value ->> 'attempts')::int, 0), to_timestamp((d.value ->> 'retry_at')::float8), e.updated_at
FROM events e, jsonb_each(e.deliveries) d
JOIN agents a ON a.slug = d.key;

-- status is now an ordinary column, kept by the trigger below.
ALTER TABLE events ALTER COLUMN status DROP EXPRESSION;
ALTER TABLE events DROP COLUMN agent, DROP COLUMN targets, DROP COLUMN deliveries;

-- Any change to a delivery updates its event, which also announces it. The
-- event is locked first: the next statement then sees what other agents
-- finished meanwhile, so the last one to finish always makes the event done.
-- +goose StatementBegin
CREATE FUNCTION update_event_status() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER event_deliveries_status AFTER UPDATE ON event_deliveries
    FOR EACH ROW EXECUTE FUNCTION update_event_status();

-- Events with their deliveries: {"<agent>": {"status": ..., "directed": ...}}.
CREATE VIEW event_feed AS
SELECT e.*, coalesce((
    SELECT jsonb_object_agg(d.agent_slug, jsonb_strip_nulls(jsonb_build_object(
        'status', d.status, 'directed', d.directed, 'reason', d.reason,
        'attempts', nullif(d.attempts, 0), 'retry_at', extract(epoch FROM d.retry_at))))
    FROM event_deliveries d WHERE d.event_id = e.id
), '{}')::jsonb AS deliveries
FROM events e;

-- Open sessions go on, with emit's new parameter.
UPDATE agent_sessions SET tools = replace(replace(tools,
    'It goes to every agent subscribed to its type and, if you give one, to that agent.',
    'It goes to every agent subscribed to its type and to the agents you give.'),
    '"agent":{"type":"string","description":"slug of the agent to direct it to (optional)"}',
    '"agents":{"type":"array","items":{"type":"string"},"description":"slugs of the agents to direct it to (optional)"}')
WHERE closed_at IS NULL;

-- +goose Down
-- An event directed to several agents keeps only the first as its agent.
UPDATE agent_sessions SET tools = replace(replace(tools,
    'It goes to every agent subscribed to its type and to the agents you give.',
    'It goes to every agent subscribed to its type and, if you give one, to that agent.'),
    '"agents":{"type":"array","items":{"type":"string"},"description":"slugs of the agents to direct it to (optional)"}',
    '"agent":{"type":"string","description":"slug of the agent to direct it to (optional)"}')
WHERE closed_at IS NULL;

ALTER TABLE events
    ADD COLUMN agent text REFERENCES agents (slug) ON DELETE SET NULL,
    ADD COLUMN targets text[] NOT NULL DEFAULT '{}',
    ADD COLUMN deliveries jsonb NOT NULL DEFAULT '{}';
UPDATE events e SET
    agent = (SELECT min(d.agent_slug) FROM event_deliveries d WHERE d.event_id = e.id AND d.directed),
    targets = ARRAY(SELECT d.agent_slug FROM event_deliveries d WHERE d.event_id = e.id ORDER BY 1),
    deliveries = (SELECT f.deliveries FROM event_feed f WHERE f.id = e.id);
DROP VIEW event_feed;
DROP TABLE event_deliveries;
DROP FUNCTION update_event_status;
ALTER TABLE events ALTER COLUMN targets DROP DEFAULT, ALTER COLUMN deliveries DROP DEFAULT, DROP COLUMN status;
ALTER TABLE events ADD COLUMN status text NOT NULL GENERATED ALWAYS AS (
    CASE
        WHEN NOT jsonb_path_exists(deliveries, '$.* ? (@.status != "done")') THEN 'done'
        WHEN NOT jsonb_path_exists(deliveries, '$.* ? (@.status != "new")') THEN 'new'
        ELSE 'pending'
    END) STORED;
CREATE INDEX events_open ON events USING gin (targets) WHERE status <> 'done';
