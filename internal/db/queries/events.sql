-- name: CreateEvent :one
-- Delivers the event to the agents it is directed to (even if disabled: it
-- waits), to every enabled agent subscribed to its type and to every enabled
-- sentinel too, and returns its id. whatsapp.<slug>.send goes to that
-- WhatsApp number, to be sent, and instagram.<slug>.send to that Instagram
-- account, and chatwoot.<slug>.send to the bot of that inbox of Chatwoot. It
-- also goes to the enabled webhooks that listen to its type. An agent's or sentinel's own event only
-- comes back to it if directed. With nobody to receive it, it is done at once.
WITH receivers AS (
    SELECT slug, bool_or(directed) AS directed
    FROM (
        SELECT unnest(@agents::text[]) AS slug, true AS directed
        UNION ALL
        SELECT a.slug, false FROM subscriptions s
        JOIN agents a ON a.slug = s.agent_slug
        WHERE hears(s.event_type, @event_type, @source::text, @person::text) AND a.enabled AND 'agent:' || a.slug <> @source::text
    ) AS r
    GROUP BY slug
), sentinels AS (
    SELECT DISTINCT s.slug FROM sentinel_subscriptions t
    JOIN sentinels s ON s.slug = t.sentinel_slug
    WHERE hears(t.event_type, @event_type, @source::text, @person::text) AND s.enabled AND 'sentinel:' || s.slug <> @source::text
), numbers AS (
    -- whatsapp.<slug>.send is sent by that number.
    SELECT slug FROM whatsapps WHERE @event_type = 'whatsapp.' || slug || '.send'
), accounts AS (
    -- instagram.<slug>.send is sent by that account.
    SELECT slug FROM instagrams WHERE @event_type = 'instagram.' || slug || '.send'
), inboxes AS (
    -- chatwoot.<slug>.send is done by that inbox's bot.
    SELECT slug FROM chatwoots WHERE @event_type = 'chatwoot.' || slug || '.send'
), event AS (
    INSERT INTO events (event_type, context, status, status_context, source, person, parent_ids, hops, dedupe)
    SELECT @event_type, @context,
           CASE WHEN delivers THEN 'new' ELSE 'done' END,
           CASE WHEN NOT delivers THEN 'no agent to receive it' END,
           @source::text, @person::text, coalesce(@parent_ids::text[], '{}'), -- a nil slice is null
           coalesce((SELECT max(p.hops) + 1 FROM events p WHERE p.id = ANY (@parent_ids::text[])), 0),
           sqlc.narg(dedupe)::text
    FROM (SELECT EXISTS (SELECT FROM receivers) OR EXISTS (SELECT FROM sentinels)
                 OR EXISTS (SELECT FROM numbers) OR EXISTS (SELECT FROM accounts)
                 OR EXISTS (SELECT FROM inboxes) AS delivers) AS r
    -- The same call again creates nothing: no row comes back, and EventByDedupe finds the first.
    ON CONFLICT (dedupe) WHERE dedupe IS NOT NULL DO NOTHING
    RETURNING id
), delivered AS (
    -- Not joined with agents, so that one that doesn't exist is an error.
    INSERT INTO event_deliveries (event_id, agent_slug, directed)
    SELECT event.id, receivers.slug, receivers.directed FROM event, receivers
), watched AS (
    INSERT INTO sentinel_deliveries (event_id, sentinel_slug)
    SELECT event.id, sentinels.slug FROM event, sentinels
), sending AS (
    INSERT INTO whatsapp_deliveries (event_id, whatsapp_slug)
    SELECT event.id, numbers.slug FROM event, numbers
), posting AS (
    INSERT INTO instagram_deliveries (event_id, instagram_slug)
    SELECT event.id, accounts.slug FROM event, accounts
), answering AS (
    INSERT INTO chatwoot_deliveries (event_id, chatwoot_slug)
    SELECT event.id, inboxes.slug FROM event, inboxes
), hooked AS (
    -- Webhooks don't make an event delivered: they only send it.
    INSERT INTO webhook_deliveries (event_id, webhook_slug)
    SELECT DISTINCT event.id, w.slug FROM event, webhook_subscriptions t
    JOIN webhooks w ON w.slug = t.webhook_slug
    WHERE hears(t.event_type, @event_type, @source::text, @person::text) AND w.enabled
)
SELECT id FROM event;

-- name: GetEvent :one
SELECT * FROM event_feed WHERE id = @id;

-- name: SetEventContext :exec
-- Only for what Nexus learns later of an event that arrived: where its media is.
UPDATE events SET context = @context, updated_at = now() WHERE id = @id;

-- name: ListEvents :many
-- The newest events first, of types that match any of the patterns if there
-- are some, and older than an event if there is one.
SELECT * FROM event_feed e
WHERE (coalesce(cardinality(@event_types::text[]), 0) = 0 OR EXISTS (SELECT FROM unnest(@event_types::text[]) AS pattern WHERE type_matches(e.event_type, pattern)))
  AND (sqlc.narg(status)::text IS NULL OR e.status = sqlc.narg(status))
  AND (sqlc.narg(agent)::text IS NULL OR e.source = 'agent:' || sqlc.narg(agent)::text
       OR EXISTS (SELECT FROM event_deliveries d WHERE d.event_id = e.id AND d.agent_slug = sqlc.narg(agent)::text))
  AND (sqlc.narg(before)::text IS NULL
       OR e.seq < (SELECT b.seq FROM events b WHERE b.id = sqlc.narg(before)::text))
  AND (sqlc.narg(since)::timestamptz IS NULL OR e.created_at >= sqlc.narg(since))
  AND (sqlc.narg(until)::timestamptz IS NULL OR e.created_at < sqlc.narg(until))
ORDER BY e.seq DESC
LIMIT @max_events;

-- name: SearchEvents :many
-- The same, of those that say some words. words is a tsquery; the words are
-- looked for first, by their index.
WITH said AS MATERIALIZED (
    SELECT id FROM events
    WHERE to_tsvector('pt', replace(left(context, 100000), '\n', ' ')) @@ to_tsquery('pt', @words::text)
)
SELECT e.* FROM event_feed e
WHERE e.id IN (SELECT id FROM said)
  AND (coalesce(cardinality(@event_types::text[]), 0) = 0 OR EXISTS (SELECT FROM unnest(@event_types::text[]) AS pattern WHERE type_matches(e.event_type, pattern)))
  AND (sqlc.narg(status)::text IS NULL OR e.status = sqlc.narg(status))
  AND (sqlc.narg(agent)::text IS NULL OR e.source = 'agent:' || sqlc.narg(agent)::text
       OR EXISTS (SELECT FROM event_deliveries d WHERE d.event_id = e.id AND d.agent_slug = sqlc.narg(agent)::text))
  AND (sqlc.narg(before)::text IS NULL
       OR e.seq < (SELECT b.seq FROM events b WHERE b.id = sqlc.narg(before)::text))
  AND (sqlc.narg(since)::timestamptz IS NULL OR e.created_at >= sqlc.narg(since))
  AND (sqlc.narg(until)::timestamptz IS NULL OR e.created_at < sqlc.narg(until))
ORDER BY e.seq DESC
LIMIT @max_events;

-- name: EventByDedupe :one
-- The event a call of an agent already created.
SELECT id FROM events WHERE dedupe = @dedupe::text;

-- name: Inbox :many
-- The events an agent has not read yet, oldest first: those that no open
-- turn has.
SELECT e.* FROM event_deliveries d
JOIN events e ON e.id = d.event_id
WHERE d.agent_slug = @agent AND d.status = 'new' AND (d.retry_at IS NULL OR d.retry_at <= now())
  AND NOT EXISTS (SELECT FROM turns t WHERE t.id = d.turn_id AND t.status IN ('running', 'waiting'))
ORDER BY e.seq
LIMIT @max_events;

-- name: TakeEvents :exec
-- Gives events to a turn.
UPDATE event_deliveries SET turn_id = @turn_id, updated_at = now()
WHERE agent_slug = @agent AND event_id = ANY(@ids::text[]);

-- name: TurnEvents :many
-- The events a turn has and is not done with, oldest first.
SELECT e.* FROM event_deliveries d
JOIN events e ON e.id = d.event_id
WHERE d.turn_id = @turn_id AND d.status = 'new'
ORDER BY e.seq;

-- name: TriedBefore :many
-- How the last turns that had these events ended, if they failed or were
-- stopped: the agent is told, since the same events come again.
SELECT DISTINCT t.id, t.status, coalesce(t.reason, '') AS reason, t.ended_at FROM event_deliveries d
JOIN turns t ON t.id = d.turn_id
WHERE d.agent_slug = @agent AND d.event_id = ANY(@ids::text[]) AND t.status IN ('failed', 'stopped')
  AND t.id <> @this_turn::text
ORDER BY t.ended_at;

-- name: FinishEvents :exec
-- A turn ended well: the events it still had are done.
UPDATE event_deliveries
SET status = 'done', reason = NULL, attempts = 0, retry_at = NULL, updated_at = now()
WHERE turn_id = @turn_id AND status = 'new';

-- name: SetAsideEvents :exec
-- A turn failed or was stopped: its events wait, with the reason, for
-- someone to give them again.
UPDATE event_deliveries
SET status = @status, reason = @reason::text, attempts = attempts + 1, retry_at = NULL, updated_at = now()
WHERE turn_id = @turn_id AND status = 'new';

-- name: ReleaseEvents :exec
-- A turn gives its events back, for the agent's next turn.
UPDATE event_deliveries SET turn_id = NULL, updated_at = now()
WHERE turn_id = @turn_id AND status = 'new';

-- name: HasDelivery :one
SELECT EXISTS (SELECT FROM event_deliveries WHERE event_id = @event_id AND agent_slug = @agent);

-- name: SetDelivery :execrows
UPDATE event_deliveries
SET status = @status, reason = sqlc.narg(reason), attempts = 0, retry_at = NULL, updated_at = now()
WHERE event_id = @event_id AND agent_slug = @agent;

-- name: RetryDelivery :execrows
-- Gives the event to the agent again, now and with no failures counted,
-- unless it is done with it. If a turn that is still going had set it
-- aside, it leaves that turn, to arrive again as new.
UPDATE event_deliveries d
SET status = 'new', reason = NULL, attempts = 0, retry_at = NULL, updated_at = now(),
    turn_id = CASE WHEN d.status = 'pending' AND EXISTS (
                  SELECT FROM turns t WHERE t.id = d.turn_id AND t.status IN ('running', 'waiting')
              ) THEN NULL ELSE d.turn_id END
WHERE d.event_id = @event_id AND d.agent_slug = @agent AND d.status <> 'done';

-- name: FailDelivery :one
-- A turn about the event could not even begin. It is tried again after
-- 1m, 2m, 4m... and after 8 failures it waits as pending, with the reason.
-- It answers how many times it failed.
UPDATE event_deliveries
SET attempts = attempts + 1,
    reason = @error::text,
    status = CASE WHEN attempts + 1 >= 8 THEN 'pending' ELSE 'new' END,
    retry_at = CASE WHEN attempts + 1 < 8 THEN now() + interval '1 minute' * power(2, attempts) END,
    updated_at = now()
WHERE event_id = @event_id AND agent_slug = @agent
RETURNING attempts;

-- name: TouchEvents :exec
-- A turn began to wait, or goes on: whoever watches its events sees it.
UPDATE event_deliveries SET updated_at = now() WHERE turn_id = @turn_id AND status = 'new';

-- name: ListEventTypes :many
-- Every type that has events, and every subscription (maybe a pattern).
SELECT event_type FROM events
UNION
SELECT split_part(event_type, '@', 1) FROM subscriptions
ORDER BY event_type;


-- name: EmittedSince :many
-- The last events a source created since a moment, the newest first.
SELECT event_type, context, created_at FROM events
WHERE source = @source AND created_at >= @since
ORDER BY seq DESC
LIMIT @max_events;
