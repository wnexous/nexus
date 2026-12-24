-- name: SaveUser :one
-- Creates the user, or changes the name and password of an existing one. It
-- is the way in when nobody can log in: the user is turned on, and logs in
-- with the password alone.
INSERT INTO users (email, name, password_hash) VALUES (lower(@email::text), @name, @password_hash)
ON CONFLICT (email) DO UPDATE SET name = excluded.name, password_hash = excluded.password_hash, enabled = true,
    must_change = false, totp_secret = '', totp_pending = '', totp_step = 0
RETURNING id;

-- name: CreateUser :one
-- A user that someone else lets in, with a password to change at the first login.
INSERT INTO users (email, name, password_hash, must_change) VALUES (lower(@email::text), @name, @password_hash, true)
RETURNING handle;

-- name: UserByEmail :one
SELECT * FROM users WHERE email = lower(@email::text);

-- name: UserByHandle :one
SELECT * FROM users WHERE handle = @handle;

-- name: ListUsers :many
SELECT u.id, u.handle, u.email, u.name, u.enabled, u.must_change, (u.totp_secret <> '')::boolean AS two_step, u.created_at,
    (SELECT count(*) FROM user_sessions s WHERE s.user_id = u.id AND s.expires_at > now()) AS sessions
FROM users u ORDER BY u.id;

-- name: LastLogins :many
-- When each user last logged in, of those who did.
SELECT l.user_id::bigint AS user_id, max(l.at)::timestamptz AS at FROM logins l
WHERE l.ok AND l.user_id IS NOT NULL GROUP BY l.user_id;

-- name: UpdateUser :execrows
UPDATE users SET email = lower(@email::text), name = @name, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled) WHERE handle = @handle;

-- name: EnabledUsers :one
SELECT count(*) FROM users WHERE enabled;

-- name: SetPassword :exec
UPDATE users SET password_hash = @password_hash, must_change = @must_change WHERE id = @id;

-- name: SetTotpPending :exec
UPDATE users SET totp_pending = @totp_pending WHERE id = @id;

-- name: TurnTotpOn :execrows
-- The secret being set up becomes the user's, with the step of the code that proved it.
UPDATE users SET totp_secret = totp_pending, totp_pending = '', totp_step = @totp_step
WHERE id = @id AND totp_pending <> '' AND totp_pending = @totp_pending;

-- name: TurnTotpOff :exec
UPDATE users SET totp_secret = '', totp_pending = '', totp_step = 0 WHERE id = @id;

-- name: TakeTotpStep :execrows
-- Notes the step of a code that was right, if no code of that step or a later one was taken: a code works once.
UPDATE users SET totp_step = @totp_step WHERE id = @id AND totp_step < @totp_step;

-- name: CreateUserSession :exec
INSERT INTO user_sessions (token_hash, user_id, expires_at) VALUES (@token_hash, @user_id, @expires_at);

-- name: UserBySession :one
-- The person logged in. A user that was turned off is logged in nowhere.
SELECT u.id, u.email, u.name, u.handle, u.must_change, (u.totp_secret <> '')::boolean AS two_step
FROM user_sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > now() AND u.enabled;

-- name: DeleteUserSession :exec
DELETE FROM user_sessions WHERE token_hash = @token_hash;

-- name: DeleteUserSessions :exec
-- Logs the user out everywhere.
DELETE FROM user_sessions WHERE user_id = @user_id;

-- name: DeleteOtherSessions :exec
-- Logs the user out everywhere but here.
DELETE FROM user_sessions WHERE user_id = @user_id AND token_hash <> @token_hash;

-- name: DeleteExpiredSessions :exec
DELETE FROM user_sessions WHERE expires_at <= now();

-- name: AddLogin :exec
INSERT INTO logins (email, user_id, ok, why, ip, agent) VALUES (@email, sqlc.narg(user_id), @ok, @why, @ip, @agent);

-- name: KnownAddress :one
-- Whether the user logged in from this address in the last 90 days.
SELECT EXISTS (SELECT FROM logins WHERE user_id = @user_id AND ok AND ip = @ip AND at > now() - interval '90 days');

-- name: ListLogins :many
-- The newest attempts first.
SELECT l.id, l.at, l.email, coalesce(u.handle, '') AS handle, l.ok, l.why, l.ip, l.agent
FROM logins l LEFT JOIN users u ON u.id = l.user_id
ORDER BY l.id DESC LIMIT @max_logins;

-- name: DeleteOldLogins :exec
DELETE FROM logins WHERE at < now() - interval '90 days';
