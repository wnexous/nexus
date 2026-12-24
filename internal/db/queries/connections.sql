-- name: ListConnections :many
-- Without the secrets, which are never listed. homes are the agents that
-- work there, each with the folder it starts in.
SELECT slug, kind, name, enabled, config, info, all_agents,
    (SELECT coalesce(array_agg(agent_slug ORDER BY agent_slug), '{}')
     FROM connection_agents a WHERE a.connection_slug = c.slug)::text[] AS agents,
    (SELECT coalesce(jsonb_agg(jsonb_build_object('agent', g.slug, 'dir', g.workdir) ORDER BY g.slug), '[]')
     FROM agents g WHERE g.environment_slug = c.slug)::jsonb AS homes
FROM connections c ORDER BY slug;

-- name: GetConnection :one
SELECT * FROM connections WHERE slug = @slug;

-- name: CreateConnection :exec
INSERT INTO connections (slug, kind, name, config, info, secret, all_agents)
VALUES (@slug, @kind, @name, @config, @info, @secret, @all_agents);

-- name: UpdateConnection :execrows
UPDATE connections
SET name = @name, enabled = coalesce(sqlc.narg(enabled)::boolean, enabled), config = @config, info = @info, secret = @secret, all_agents = @all_agents,
    updated_at = now()
WHERE slug = @slug;

-- name: SetConnectionInfo :exec
UPDATE connections SET info = @info WHERE slug = @slug;

-- name: DeleteConnection :execrows
DELETE FROM connections WHERE slug = @slug;

-- name: RemoveOtherConnectionAgents :exec
DELETE FROM connection_agents
WHERE connection_slug = @slug AND agent_slug <> ALL (coalesce(@agents::text[], '{}')); -- a nil slice is null

-- name: AddConnectionAgents :exec
INSERT INTO connection_agents (connection_slug, agent_slug)
SELECT @slug, unnest(@agents::text[])
ON CONFLICT DO NOTHING;

-- name: AgentConnections :many
-- The connections of a kind that an agent may use now: the ones it was
-- given, and the one it works in.
SELECT c.* FROM connections c
WHERE c.kind = @kind AND c.enabled AND (c.all_agents OR EXISTS (
    SELECT 1 FROM connection_agents a WHERE a.connection_slug = c.slug AND a.agent_slug = @agent
) OR EXISTS (
    SELECT 1 FROM agents g WHERE g.slug = @agent AND g.environment_slug = c.slug))
ORDER BY c.slug;
