-- name: ListChatwoots :many
SELECT * FROM chatwoots ORDER BY slug;

-- name: GetChatwoot :one
SELECT * FROM chatwoots WHERE slug = @slug;

-- name: CreateChatwoot :one
INSERT INTO chatwoots (slug, integration, name, inbox_id, inbox_name, channel, bot_id, bot_name, bot_token, bot_secret)
VALUES (@slug, @integration, @name, @inbox_id, @inbox_name, @channel, @bot_id, @bot_name, @bot_token, @bot_secret)
RETURNING *;

-- name: UpdateChatwoot :one
UPDATE chatwoots SET name = @name, bot_name = @bot_name, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), last_error = '', updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: ChatwootHeard :exec
UPDATE chatwoots SET last_event_at = now(), last_error = '' WHERE slug = @slug;

-- name: ChatwootProblem :exec
UPDATE chatwoots SET last_error = @last_error WHERE slug = @slug;

-- name: DeleteChatwoot :execrows
DELETE FROM chatwoots WHERE slug = @slug;

-- name: DueChatwootSends :many
-- Events to send, with their inbox and its account, oldest first.
SELECT d.event_id, d.attempts, d.steps, e.context, e.parent_ids, e.source, c.slug, c.bot_token, c.inbox_id, g.url, g.app_id
FROM chatwoot_deliveries d
JOIN events e ON e.id = d.event_id
JOIN chatwoots c ON c.slug = d.chatwoot_slug
JOIN integrations g ON g.slug = c.integration
WHERE d.status = 'new' AND (d.retry_at IS NULL OR d.retry_at <= now())
ORDER BY e.seq
LIMIT 20;

-- name: ChatwootStep :exec
-- Some of what the event asks is done: another try goes on from there.
UPDATE chatwoot_deliveries SET steps = @steps, updated_at = now()
WHERE event_id = @event_id AND chatwoot_slug = @chatwoot_slug;

-- name: ChatwootSent :exec
UPDATE chatwoot_deliveries SET status = 'done', reason = @reason, retry_at = NULL, updated_at = now()
WHERE event_id = @event_id AND chatwoot_slug = @chatwoot_slug;

-- name: ChatwootSendFailed :one
-- After 3 failures, or one that trying again can't fix, the event is pending,
-- to be tried again by hand. It returns how the delivery is now.
UPDATE chatwoot_deliveries SET attempts = attempts + 1, reason = @reason, updated_at = now(),
    status = CASE WHEN @final::bool OR attempts + 1 >= 3 THEN 'pending' ELSE 'new' END,
    retry_at = CASE WHEN @final::bool OR attempts + 1 >= 3 THEN NULL ELSE now() + (attempts + 1) * interval '1 minute' END
WHERE event_id = @event_id AND chatwoot_slug = @chatwoot_slug
RETURNING status;

-- name: RetryChatwootSend :execrows
UPDATE chatwoot_deliveries SET status = 'new', attempts = 0, retry_at = NULL, reason = NULL, updated_at = now()
WHERE event_id = @event_id AND chatwoot_slug = @chatwoot_slug;

-- name: HeardChatwoots :many
-- The inboxes that are on whose customers an agent listens to.
SELECT c.* FROM chatwoots c
WHERE c.enabled AND EXISTS (
    SELECT FROM subscriptions s
    WHERE s.agent_slug = @agent AND hears(s.event_type, 'chatwoot.' || c.slug || '.message', 'chatwoot:' || c.slug, '')
)
ORDER BY c.slug;
