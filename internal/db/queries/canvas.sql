-- name: ListCanvasItems :many
SELECT * FROM canvas_items ORDER BY z, id;

-- name: GetCanvasItem :one
SELECT * FROM canvas_items WHERE id = @id;

-- name: CreateCanvasItem :one
-- It goes in front of all the others.
INSERT INTO canvas_items (kind, path, text, color, x, y, w, h, pinned, fit, z, created_by, updated_by)
VALUES (@kind, @path, @text, @color, @x, @y, @w, @h, @pinned, @fit,
    (SELECT coalesce(max(z), 0) + 1 FROM canvas_items), @who, @who)
RETURNING *;

-- name: UpdateCanvasItem :one
-- With front, it goes in front of all the others.
UPDATE canvas_items AS c SET path = @path, text = @text, color = @color, x = @x, y = @y, w = @w, h = @h,
    pinned = @pinned, fit = @fit,
    z = CASE WHEN @front::boolean THEN (SELECT coalesce(max(o.z), 0) + 1 FROM canvas_items o) ELSE c.z END,
    updated_by = @who, updated_at = now()
WHERE c.id = @id
RETURNING *;

-- name: DeleteCanvasItem :execrows
DELETE FROM canvas_items WHERE id = @id;

-- name: ListCanvasAgents :many
SELECT * FROM canvas_agents ORDER BY agent_slug;

-- name: AgentCanvas :one
-- What an agent may do on the canvas: no row is nothing.
SELECT * FROM canvas_agents WHERE agent_slug = @agent;

-- name: ClearCanvasAgents :exec
DELETE FROM canvas_agents;

-- name: AddCanvasAgent :exec
INSERT INTO canvas_agents (agent_slug, can_change) VALUES (@agent, @can_change);
