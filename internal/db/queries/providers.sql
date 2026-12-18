-- name: ListProviders :many
-- Without api_key, which never leaves the server.
SELECT slug, kind, name, (api_key IS NOT NULL)::boolean AS connected
FROM providers
ORDER BY id;

-- name: GetProvider :one
-- With api_key: only to call the provider.
SELECT * FROM providers WHERE slug = @slug;

-- name: CreateProvider :exec
INSERT INTO providers (slug, kind, name, api_key) VALUES (@slug, @kind, @name, sqlc.narg(api_key));

-- name: UpdateProvider :execrows
-- A null key keeps the one it has.
UPDATE providers SET name = @name, api_key = coalesce(sqlc.narg(api_key), api_key), updated_at = now()
WHERE slug = @slug;

-- name: ProviderEngines :many
-- The engines that use a provider.
SELECT slug FROM engines WHERE provider_slug = @slug::text ORDER BY slug;

-- name: DeleteProvider :execrows
DELETE FROM providers WHERE slug = @slug;

-- name: CloseProviderSessions :exec
UPDATE agent_sessions SET closed_at = now() WHERE provider_slug = @slug AND closed_at IS NULL;

-- name: SetProviderKey :exec
-- What is kept as the key of a provider, or none: for one that is signed in
-- to, whether it is.
UPDATE providers SET api_key = sqlc.narg(api_key), updated_at = now() WHERE slug = @slug;
