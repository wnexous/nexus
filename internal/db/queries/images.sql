-- name: KeepImage :exec
-- The same image is kept once.
INSERT INTO seen_images (id, data, width, height) VALUES (@id, @data, @width, @height)
ON CONFLICT (id) DO NOTHING;

-- name: SeenImages :many
SELECT id, data FROM seen_images WHERE id = ANY (@ids::text[]);
