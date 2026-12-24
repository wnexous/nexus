-- name: CreateAgent :one
-- Without rules, it copies the default ones. An empty engine is none: the
-- agent is unplugged.
INSERT INTO agents (slug, name, prompt, engine_slug, rules, environment_slug, workdir, service)
VALUES (@slug, @name, @prompt, nullif(@engine_slug::text, ''), coalesce(
    nullif(@rules::text, ''), (SELECT value FROM settings WHERE key = 'agent_rules'), ''),
    nullif(sqlc.narg('environment_slug')::text, ''), coalesce(sqlc.narg('workdir')::text, ''), @service)
RETURNING *;

-- name: UpdateAgent :one
-- The slug never changes: other rows and old events refer to it. Where it
-- works stays as it is when not given: an empty environment takes it away.
-- An empty engine unplugs it.
UPDATE agents
SET name = @name, prompt = @prompt, engine_slug = nullif(@engine_slug::text, ''),
    enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), rules = coalesce(nullif(@rules::text, ''), rules),
    environment_slug = CASE WHEN sqlc.narg('environment_slug')::text IS NULL THEN environment_slug
        ELSE nullif(sqlc.narg('environment_slug')::text, '') END,
    workdir = coalesce(sqlc.narg('workdir')::text, workdir),
    service = coalesce(sqlc.narg('service')::boolean, service),
    updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: ListAgents :many
-- With what its engine is, to show it; null for an agent without one.
SELECT a.*, e.kind AS engine_kind, e.name AS engine_name, e.provider_slug, e.model, e.effort, ARRAY(
    SELECT s.event_type FROM subscriptions s WHERE s.agent_slug = a.slug ORDER BY 1
)::text[] AS event_types
FROM agents a LEFT JOIN engines e ON e.slug = a.engine_slug
ORDER BY a.slug;

-- name: AddSubscriptions :exec
INSERT INTO subscriptions (agent_slug, event_type)
SELECT @agent_slug, unnest(@event_types::text[])
ON CONFLICT DO NOTHING;

-- name: RemoveOtherSubscriptions :exec
DELETE FROM subscriptions
WHERE agent_slug = @agent_slug
  AND event_type <> ALL (coalesce(@event_types::text[], '{}')); -- a nil slice is null

-- name: StrangersOf :many
-- Of the profiles that listens name after an @, those that don't exist.
SELECT who::text FROM (SELECT DISTINCT split_part(unnest(@listens::text[]), '@', 2) AS who) AS w
WHERE who <> '' AND NOT EXISTS (SELECT FROM profiles p WHERE p.handle = who)
ORDER BY 1;

-- name: StopListeningTo :exec
-- Nobody listens to a profile that goes away.
WITH s AS (
    DELETE FROM subscriptions WHERE split_part(event_type, '@', 2) = @handle::text
), t AS (
    DELETE FROM sentinel_subscriptions WHERE split_part(event_type, '@', 2) = @handle::text
)
DELETE FROM webhook_subscriptions WHERE split_part(event_type, '@', 2) = @handle::text;

-- name: GetAgent :one
SELECT * FROM agents WHERE slug = @slug;

-- name: AgentsWithEvents :many
-- The enabled agents with something to do: events in their inbox (see
-- Inbox), or an open turn to go on with, now. An agent that is unplugged,
-- without an engine or on an engine without a provider, waits with them.
SELECT a.slug FROM agents a
WHERE EXISTS (
    -- Even of an agent that is off: a turn asked to stop is stopped.
    SELECT FROM turns t WHERE t.agent_slug = a.slug AND t.status IN ('running', 'waiting') AND t.stop IS NOT NULL
) OR a.enabled AND EXISTS (
    SELECT FROM engines e WHERE e.slug = a.engine_slug AND e.provider_slug IS NOT NULL
) AND (EXISTS (
    SELECT FROM event_deliveries d
    WHERE d.agent_slug = a.slug AND d.status = 'new' AND (d.retry_at IS NULL OR d.retry_at <= now())
      AND NOT EXISTS (SELECT FROM turns t WHERE t.id = d.turn_id AND t.status IN ('running', 'waiting'))
) OR EXISTS (
    SELECT FROM turns t
    WHERE t.agent_slug = a.slug AND (t.status = 'running' OR t.status = 'waiting' AND t.retry_at <= now())
))
ORDER BY a.slug;

-- name: SetPlan :exec
-- The agent's plan, whole.
UPDATE agents SET plan = @plan, plan_at = now() WHERE slug = @slug;

-- name: LockAgent :one
-- The agent, held until the end of the transaction: no turn of it starts in
-- between.
SELECT slug FROM agents WHERE slug = @slug FOR UPDATE;

-- name: AgentBusy :one
-- Whether an agent is at work: a turn of it is open, or a command of it runs.
SELECT (EXISTS (SELECT FROM turns t WHERE t.agent_slug = @slug::text AND t.status IN ('running', 'waiting'))
    OR EXISTS (SELECT FROM jobs j WHERE j.agent_slug = @slug::text AND j.status IN ('starting', 'waited', 'running')))::boolean AS busy;

-- name: DeleteAgentDeliveries :exec
-- What was delivered to an agent that goes away: the events stay.
DELETE FROM event_deliveries WHERE agent_slug = @slug;

-- name: ForgetAgentInWatchers :exec
UPDATE browser_watchers SET agents = array_remove(agents, @slug::text) WHERE @slug::text = ANY(agents);

-- name: DeleteProfileLook :exec
DELETE FROM profile_looks WHERE handle = @handle;

-- name: DeleteAgent :execrows
-- Its sessions, turns, commands, grants, wake-up and requests go with it.
DELETE FROM agents WHERE slug = @slug;
