-- name: ListIntegrations :many
SELECT * FROM integrations ORDER BY created_at, slug;

-- name: GetIntegration :one
SELECT * FROM integrations WHERE slug = @slug;

-- name: CreateIntegration :one
INSERT INTO integrations (slug, kind, name, url, api_key, app_id, verify_token, login)
VALUES (@slug, @kind, @name, @url, @api_key, @app_id, @verify_token, @login)
RETURNING *;

-- name: UpdateIntegration :one
UPDATE integrations SET name = @name, url = @url, api_key = @api_key, app_id = @app_id, updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: DeleteIntegration :execrows
-- Its numbers go with it, from Nexus only.
DELETE FROM integrations WHERE slug = @slug;

-- name: ListWhatsapps :many
SELECT * FROM whatsapps ORDER BY slug;

-- name: GetWhatsapp :one
SELECT * FROM whatsapps WHERE slug = @slug;

-- name: CreateWhatsapp :one
INSERT INTO whatsapps (slug, name, integration, instance_id, token, kinds)
VALUES (@slug, @name, @integration, @instance_id, @token, @kinds)
RETURNING *;

-- name: UpdateWhatsapp :one
UPDATE whatsapps SET name = @name, kinds = @kinds, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: DeleteWhatsapp :execrows
DELETE FROM whatsapps WHERE slug = @slug;

-- name: WhatsappListening :exec
-- Whether Nexus gets the number's events, and why not.
UPDATE whatsapps SET listening = @listening, last_error = @last_error WHERE slug = @slug;

-- name: WhatsappInstance :exec
-- The instance as the server says: its token, whether it is connected, and
-- its number.
UPDATE whatsapps SET token = @token, connected = @connected, phone = @phone WHERE slug = @slug;

-- name: WhatsappHeard :exec
UPDATE whatsapps SET last_event_at = now() WHERE slug = @slug;

-- name: WhatsappConnected :exec
-- Whether the number is connected, as an event of it says.
UPDATE whatsapps SET connected = @connected WHERE slug = @slug;

-- name: DueWhatsappSends :many
-- Events to send, with their number and its server, oldest first.
SELECT d.event_id, d.attempts, e.context, e.parent_ids, e.source, w.slug, w.token, w.kinds, i.url, i.api_key
FROM whatsapp_deliveries d
JOIN events e ON e.id = d.event_id
JOIN whatsapps w ON w.slug = d.whatsapp_slug
JOIN integrations i ON i.slug = w.integration
WHERE d.status = 'new' AND (d.retry_at IS NULL OR d.retry_at <= now())
ORDER BY e.seq
LIMIT 200;

-- name: WhatsappSent :exec
UPDATE whatsapp_deliveries SET status = 'done', reason = @reason, retry_at = NULL, updated_at = now()
WHERE event_id = @event_id AND whatsapp_slug = @whatsapp_slug;

-- name: WhatsappSendFailed :one
-- After 3 failures, or one that trying again can't fix, the event is pending,
-- to be tried again by hand. It returns how the delivery is now.
UPDATE whatsapp_deliveries SET attempts = attempts + 1, reason = @reason, updated_at = now(),
    status = CASE WHEN @final::bool OR attempts + 1 >= 3 THEN 'pending' ELSE 'new' END,
    retry_at = CASE WHEN @final::bool OR attempts + 1 >= 3 THEN NULL ELSE now() + (attempts + 1) * interval '1 minute' END
WHERE event_id = @event_id AND whatsapp_slug = @whatsapp_slug
RETURNING status;

-- name: ParentMessages :many
-- The messages of the number that a send follows from, the nearest first: its
-- parents, or what those follow from, and so on. So an answer finds its chat
-- also when it comes after a command's result, a wake-up or another agent's
-- event. It doesn't look past a message of the number.
WITH RECURSIVE up AS (
    SELECT e.id, e.source, e.parent_ids, 0 AS depth
    FROM events e WHERE e.id = ANY (@ids::text[])
  UNION
    SELECT e.id, e.source, e.parent_ids, up.depth + 1
    FROM up JOIN events e ON e.id = ANY (up.parent_ids)
    WHERE up.source <> @source::text AND up.depth < 8
)
SELECT e.id, e.event_type, e.context, min(up.depth)::int AS depth
FROM up JOIN events e ON e.id = up.id
WHERE up.source = @source::text
GROUP BY e.id, e.event_type, e.context, e.seq
ORDER BY depth, e.seq DESC;

-- name: RetryWhatsappSend :execrows
UPDATE whatsapp_deliveries SET status = 'new', attempts = 0, retry_at = NULL, reason = NULL, updated_at = now()
WHERE event_id = @event_id AND whatsapp_slug = @whatsapp_slug;
