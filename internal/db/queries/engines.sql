-- name: ListEngines :many
-- With the agents that run on each.
SELECT e.*, ARRAY(
    SELECT a.slug FROM agents a WHERE a.engine_slug = e.slug ORDER BY 1
)::text[] AS agents
FROM engines e
ORDER BY e.slug;

-- name: GetEngine :one
SELECT * FROM engines WHERE slug = @slug;

-- name: EngineOf :one
-- The engine an agent runs on.
SELECT e.* FROM engines e JOIN agents a ON a.engine_slug = e.slug WHERE a.slug = @agent;

-- name: CreateEngine :one
-- An empty provider is none: the engine is unplugged.
INSERT INTO engines (slug, kind, name, provider_slug, model, effort, summary_at, instructions)
VALUES (@slug, @kind, @name, nullif(@provider_slug::text, ''), @model, @effort, @summary_at, @instructions)
RETURNING *;

-- name: UpdateEngine :one
-- The slug and the kind never change: agents refer to the first, and their
-- sessions were made by the second. An empty provider unplugs it.
UPDATE engines
SET name = @name, provider_slug = nullif(@provider_slug::text, ''), model = @model, effort = @effort, summary_at = @summary_at,
    instructions = @instructions, updated_at = now()
WHERE slug = @slug
RETURNING *;

-- name: EngineAgents :many
-- The agents that run on an engine.
SELECT slug FROM agents WHERE engine_slug = @slug::text ORDER BY slug;

-- name: DeleteEngine :execrows
DELETE FROM engines WHERE slug = @slug;

-- name: HurryEngineTurns :many
-- The turns that wait for a provider, of the agents of an engine that was
-- moved to another, go on now. It answers whose they are.
UPDATE turns t SET retry_at = now()
FROM agents a
WHERE a.engine_slug = @slug::text AND t.agent_slug = a.slug AND t.status = 'waiting'
RETURNING a.slug;
