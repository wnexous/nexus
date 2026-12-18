-- name: ListSentinels :many
SELECT s.*, (
    SELECT coalesce(array_agg(event_type ORDER BY event_type), '{}')
    FROM sentinel_subscriptions t WHERE t.sentinel_slug = s.slug
)::text[] AS event_types
FROM sentinels s ORDER BY s.slug;

-- name: GetSentinel :one
SELECT * FROM sentinels WHERE slug = @slug;

-- name: CreateSentinel :exec
-- Its events are of the type sentinel.<slug> if none is given.
INSERT INTO sentinels (slug, name, description, code, fires, event_type, secrets)
VALUES (@slug, @name, @description, @code, @fires, coalesce(nullif(@event_type::text, ''), 'sentinel.' || @slug::text),
        coalesce(@secrets::text[], '{}'));

-- name: UpdateSentinel :execrows
UPDATE sentinels
SET name = @name, description = @description, code = @code, fires = @fires,
    event_type = coalesce(nullif(@event_type::text, ''), 'sentinel.' || slug), secrets = coalesce(@secrets::text[], '{}'),
    enabled = @enabled, updated_at = now()
WHERE slug = @slug;

-- name: DeleteSentinel :execrows
DELETE FROM sentinels WHERE slug = @slug;

-- name: ForgetSentinelOutput :execrows
UPDATE sentinels SET last_output = NULL WHERE slug = @slug;

-- name: AddSentinelSubscriptions :exec
INSERT INTO sentinel_subscriptions (sentinel_slug, event_type)
SELECT @slug, unnest(@event_types::text[])
ON CONFLICT DO NOTHING;

-- name: RemoveOtherSentinelSubscriptions :exec
DELETE FROM sentinel_subscriptions
WHERE sentinel_slug = @slug AND event_type <> ALL (coalesce(@event_types::text[], '{}')); -- a nil slice is null

-- name: SentinelsWithEvents :many
-- The enabled sentinels with events to run for.
SELECT s.slug FROM sentinels s
WHERE s.enabled AND EXISTS (
    SELECT FROM sentinel_deliveries d
    WHERE d.sentinel_slug = s.slug AND d.status = 'new' AND (d.retry_at IS NULL OR d.retry_at <= now())
)
ORDER BY s.slug;

-- name: NextSentinelEvent :one
-- The oldest event a sentinel has to run for.
SELECT e.* FROM sentinel_deliveries d
JOIN events e ON e.id = d.event_id
WHERE d.sentinel_slug = @slug AND d.status = 'new' AND (d.retry_at IS NULL OR d.retry_at <= now())
ORDER BY e.seq
LIMIT 1;

-- name: SentinelRan :exec
-- Keeps what a run returned and printed, and its delivery is done.
WITH ran AS (
    UPDATE sentinels SET last_output = @output, last_run_at = now(), last_error = NULL, last_log = @log
    WHERE slug = @slug
)
UPDATE sentinel_deliveries
SET status = 'done', reason = NULL, attempts = 0, retry_at = NULL, updated_at = now()
WHERE event_id = @event_id AND sentinel_slug = @slug;

-- name: SentinelFailed :exec
-- Counts a failed run. It is tried again after 1m and 2m, and after 3
-- failures the event waits as pending, with the error as its reason.
WITH failed AS (
    UPDATE sentinels SET last_run_at = now(), last_error = @error::text, last_log = @log
    WHERE slug = @slug
)
UPDATE sentinel_deliveries
SET attempts = attempts + 1,
    reason = @error::text,
    status = CASE WHEN attempts + 1 >= 3 THEN 'pending' ELSE 'new' END,
    retry_at = CASE WHEN attempts + 1 < 3 THEN now() + interval '1 minute' * power(2, attempts) END,
    updated_at = now()
WHERE event_id = @event_id AND sentinel_slug = @slug;

-- name: RetrySentinelDelivery :execrows
UPDATE sentinel_deliveries
SET status = 'new', reason = NULL, attempts = 0, retry_at = NULL, updated_at = now()
WHERE event_id = @event_id AND sentinel_slug = @slug AND status <> 'done';

-- name: SecretsByKey :many
SELECT key, value FROM secrets WHERE key = ANY (@keys::text[]) ORDER BY key;
