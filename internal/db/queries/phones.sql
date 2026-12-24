-- name: ListPhones :many
SELECT p.*,
    (SELECT coalesce(array_agg(agent_slug ORDER BY agent_slug), '{}')
     FROM phone_agents a WHERE a.phone_slug = p.slug)::text[] AS agents
FROM phones p ORDER BY slug;

-- name: GetPhone :one
SELECT * FROM phones WHERE slug = @slug;

-- name: CreatePhone :exec
INSERT INTO phones (slug, name, description, environment, port, width, height, dpi, all_agents)
VALUES (@slug, @name, @description, @environment, @port, @width, @height, @dpi, @all_agents);

-- name: UpdatePhone :execrows
UPDATE phones SET name = @name, description = @description, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), all_agents = @all_agents, updated_at = now()
WHERE slug = @slug;

-- name: DeletePhone :execrows
DELETE FROM phones WHERE slug = @slug;

-- name: PhonePorts :many
-- The ports the phones of an environment take.
SELECT port FROM phones WHERE environment = @environment ORDER BY port;

-- name: RemoveOtherPhoneAgents :exec
DELETE FROM phone_agents
WHERE phone_slug = @slug AND agent_slug <> ALL (coalesce(@agents::text[], '{}')); -- a nil slice is null

-- name: AddPhoneAgents :exec
INSERT INTO phone_agents (phone_slug, agent_slug)
SELECT @slug, unnest(@agents::text[])
ON CONFLICT DO NOTHING;

-- name: AgentPhones :many
-- The phones an agent may use now.
SELECT p.* FROM phones p
WHERE p.enabled AND (p.all_agents OR EXISTS (
    SELECT 1 FROM phone_agents a WHERE a.phone_slug = p.slug AND a.agent_slug = @agent))
ORDER BY p.slug;
