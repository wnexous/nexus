-- name: ListInstagrams :many
SELECT * FROM instagrams ORDER BY slug;

-- name: GetInstagram :one
SELECT * FROM instagrams WHERE slug = @slug;

-- name: InstagramByAccount :one
-- The account a webhook of the integration is about, by its id.
SELECT * FROM instagrams WHERE integration = @integration AND account_id = @account_id;

-- name: CreateInstagram :one
INSERT INTO instagrams (slug, integration, name, account_id, username, token, token_expires_at, kinds)
VALUES (@slug, @integration, @name, @account_id, @username, @token, @token_expires_at, @kinds)
RETURNING *;

-- name: UpdateInstagram :one
UPDATE instagrams SET name = @name, kinds = @kinds, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: SetInstagramToken :exec
-- A token given again, or refreshed: it lasts from now.
UPDATE instagrams SET token = @token, token_at = now(), token_expires_at = @token_expires_at,
    account_id = @account_id, username = @username, updated_at = now()
WHERE slug = @slug;

-- name: InstagramSubscribed :exec
-- Whether Meta sends the account's events to the app, the kinds it wouldn't,
-- and why.
UPDATE instagrams SET subscribed = @subscribed, refused = @refused::text[], last_error = @last_error WHERE slug = @slug;

-- name: InstagramProblem :exec
UPDATE instagrams SET last_error = @last_error WHERE slug = @slug;

-- name: InstagramHeard :exec
UPDATE instagrams SET last_event_at = now() WHERE slug = @slug;

-- name: DeleteInstagram :execrows
DELETE FROM instagrams WHERE slug = @slug;

-- name: InstagramsToRefresh :many
-- The tokens to refresh before they expire: a week old or more, since Meta
-- refreshes one only a day after it was made, and lasts 60 days from then.
-- Only Instagram Login's expire: a system user's, of Unified Login, doesn't.
SELECT i.*, g.url FROM instagrams i JOIN integrations g ON g.slug = i.integration
WHERE i.enabled AND g.login = 'instagram' AND i.token_at < now() - interval '7 days'
ORDER BY i.token_at;

-- name: DueInstagramSends :many
-- Events to send, with their account and its app, oldest first.
SELECT d.event_id, d.attempts, e.context, e.parent_ids, e.source, a.slug, a.token, a.account_id, g.url, g.login
FROM instagram_deliveries d
JOIN events e ON e.id = d.event_id
JOIN instagrams a ON a.slug = d.instagram_slug
JOIN integrations g ON g.slug = a.integration
WHERE d.status = 'new' AND (d.retry_at IS NULL OR d.retry_at <= now())
ORDER BY e.seq
LIMIT 20;

-- name: InstagramSent :exec
UPDATE instagram_deliveries SET status = 'done', reason = @reason, retry_at = NULL, updated_at = now()
WHERE event_id = @event_id AND instagram_slug = @instagram_slug;

-- name: InstagramSendFailed :one
-- After 3 failures, or one that trying again can't fix, the event is pending,
-- to be tried again by hand. It returns how the delivery is now.
UPDATE instagram_deliveries SET attempts = attempts + 1, reason = @reason, updated_at = now(),
    status = CASE WHEN @final::bool OR attempts + 1 >= 3 THEN 'pending' ELSE 'new' END,
    retry_at = CASE WHEN @final::bool OR attempts + 1 >= 3 THEN NULL ELSE now() + (attempts + 1) * interval '1 minute' END
WHERE event_id = @event_id AND instagram_slug = @instagram_slug
RETURNING status;

-- name: RetryInstagramSend :execrows
UPDATE instagram_deliveries SET status = 'new', attempts = 0, retry_at = NULL, reason = NULL, updated_at = now()
WHERE event_id = @event_id AND instagram_slug = @instagram_slug;
