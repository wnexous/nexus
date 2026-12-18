-- name: ListProfiles :many
-- Every profile, the people first.
SELECT * FROM profiles ORDER BY kind DESC, handle;

-- name: GetProfile :one
SELECT * FROM profiles WHERE handle = @handle;

-- name: SaveProfileLook :exec
-- What a profile's owner chose for it.
INSERT INTO profile_looks (handle, bio, color, mark, photo, language) VALUES (@handle, @bio, sqlc.narg(color), @mark, @photo, @language)
ON CONFLICT (handle) DO UPDATE SET bio = excluded.bio, color = excluded.color, mark = excluded.mark, photo = excluded.photo,
    language = excluded.language, updated_at = now();

-- name: RenameAgent :exec
-- An agent's name, which its profile shows.
UPDATE agents SET name = @name WHERE slug = @slug;

-- name: RenamePerson :exec
UPDATE users SET name = @name WHERE handle = @handle;

-- name: HandleBySession :one
-- The handle of the person logged in.
SELECT u.handle FROM user_sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > now() AND u.enabled;

-- name: FirstPerson :one
-- The person who has been here the longest: who an API token acts as.
SELECT handle FROM users WHERE enabled ORDER BY id LIMIT 1;

-- name: NexusLanguage :one
-- The language Nexus writes its own sentences in, for people: the one of the
-- first person's profile. English when there is nobody yet.
SELECT coalesce((SELECT l.language FROM users u LEFT JOIN profile_looks l ON l.handle = u.handle ORDER BY u.id LIMIT 1), 'en')::text AS language;
