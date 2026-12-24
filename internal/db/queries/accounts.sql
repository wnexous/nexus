-- name: ListAccounts :many
SELECT * FROM accounts ORDER BY slug;

-- name: GetAccount :one
SELECT * FROM accounts WHERE slug = @slug;

-- name: AccountByEmail :one
-- The account of the integration that logged in with that address, if any.
SELECT * FROM accounts WHERE integration = @integration AND email = @email;

-- name: CreateAccount :one
INSERT INTO accounts (slug, integration, name, email, services, scopes, refresh_token, access_token, access_expires_at)
VALUES (@slug, @integration, @name, @email, @services, @scopes, @refresh_token, @access_token, @access_expires_at)
RETURNING *;

-- name: ReconnectAccount :one
-- The account logged in again, maybe giving other services: its tokens are
-- new, and its emails start again from now.
UPDATE accounts SET services = @services, scopes = @scopes, refresh_token = @refresh_token,
    access_token = @access_token, access_expires_at = @access_expires_at, mail_cursor = '',
    last_error = '', updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: UpdateAccount :one
UPDATE accounts SET name = @name, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: SetAccountAccess :exec
-- A fresh access token; the provider may give a new refresh token with it.
UPDATE accounts SET access_token = @access_token, access_expires_at = @access_expires_at,
    refresh_token = CASE WHEN @refresh_token::text = '' THEN refresh_token ELSE @refresh_token::text END,
    last_error = CASE WHEN last_error LIKE 'token:%' THEN '' ELSE last_error END
WHERE slug = @slug;

-- name: AccountProblem :exec
UPDATE accounts SET last_error = @last_error WHERE slug = @slug;

-- name: AccountMailChecked :exec
-- Where the new emails start now, and that they were looked at.
UPDATE accounts SET mail_cursor = @mail_cursor, mail_checked_at = now(),
    last_error = CASE WHEN last_error LIKE 'mail:%' THEN '' ELSE last_error END
WHERE slug = @slug;

-- name: AccountHeard :exec
UPDATE accounts SET last_event_at = now() WHERE slug = @slug;

-- name: DeleteAccount :execrows
DELETE FROM accounts WHERE slug = @slug;

-- name: AccountsToWatch :many
-- The accounts whose new emails become events, with their app.
SELECT a.*, g.kind, g.url, g.app_id, g.api_key FROM accounts a JOIN integrations g ON g.slug = a.integration
WHERE a.enabled AND 'mail' = ANY (a.services)
ORDER BY a.slug;
