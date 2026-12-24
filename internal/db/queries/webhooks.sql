-- name: ListWebhooks :many
-- With the names of its headers, whose values are never listed.
SELECT w.slug, w.name, w.url, ARRAY(SELECT jsonb_object_keys(w.headers) ORDER BY 1)::text[] AS headers, w.enabled, w.last_sent_at, w.last_status, w.last_error, (
    SELECT coalesce(array_agg(event_type ORDER BY event_type), '{}')
    FROM webhook_subscriptions t WHERE t.webhook_slug = w.slug
)::text[] AS event_types, (
    SELECT count(*) FROM webhook_deliveries d WHERE d.webhook_slug = w.slug
) AS waiting
FROM webhooks w ORDER BY w.slug;

-- name: GetWebhook :one
SELECT * FROM webhooks WHERE slug = @slug;

-- name: CreateWebhook :exec
INSERT INTO webhooks (slug, name, url, headers) VALUES (@slug, @name, @url, @headers);

-- name: UpdateWebhook :execrows
UPDATE webhooks
SET name = @name, url = @url, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), headers = @headers, updated_at = now()
WHERE slug = @slug;

-- name: DeleteWebhook :execrows
DELETE FROM webhooks WHERE slug = @slug;

-- name: AddWebhookSubscriptions :exec
INSERT INTO webhook_subscriptions (webhook_slug, event_type)
SELECT @slug, unnest(@event_types::text[])
ON CONFLICT DO NOTHING;

-- name: RemoveOtherWebhookSubscriptions :exec
DELETE FROM webhook_subscriptions
WHERE webhook_slug = @slug AND event_type <> ALL (coalesce(@event_types::text[], '{}')); -- a nil slice is null

-- name: DueWebhookDeliveries :many
-- What to send now, oldest first, for enabled webhooks.
SELECT d.event_id, d.webhook_slug, d.attempts FROM webhook_deliveries d
JOIN webhooks w ON w.slug = d.webhook_slug
JOIN events e ON e.id = d.event_id
WHERE w.enabled AND (d.retry_at IS NULL OR d.retry_at <= now())
ORDER BY e.seq
LIMIT @max_deliveries;

-- name: WebhookSent :exec
WITH sent AS (
    DELETE FROM webhook_deliveries d WHERE d.event_id = @event_id AND d.webhook_slug = @slug
)
UPDATE webhooks SET last_sent_at = now(), last_status = sqlc.narg(status), last_error = NULL WHERE slug = @slug;

-- name: WebhookFailed :exec
-- Tries again after 1, 2, 4 and 8 minutes, and then gives up.
WITH failed AS (
    UPDATE webhook_deliveries d SET attempts = d.attempts + 1, retry_at = now() + interval '1 minute' * power(2, d.attempts)
    WHERE d.event_id = @event_id AND d.webhook_slug = @slug AND d.attempts + 1 < 5
), given_up AS (
    DELETE FROM webhook_deliveries g WHERE g.event_id = @event_id AND g.webhook_slug = @slug AND g.attempts + 1 >= 5
)
UPDATE webhooks SET last_sent_at = now(), last_status = sqlc.narg(status), last_error = @error::text WHERE slug = @slug;

-- name: WebhookTried :exec
-- A test, which isn't a delivery.
UPDATE webhooks SET last_sent_at = now(), last_status = sqlc.narg(status), last_error = sqlc.narg(error) WHERE slug = @slug;
