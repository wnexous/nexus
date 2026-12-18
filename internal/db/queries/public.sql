-- name: ListPublic :many
SELECT * FROM public_files ORDER BY created_at DESC;

-- name: PublicByToken :one
SELECT * FROM public_files WHERE token = @token;

-- name: MakePublic :one
-- A file already public keeps its link.
INSERT INTO public_files (token, path, made_by) VALUES (@token, @path, @made_by)
ON CONFLICT (path) DO UPDATE SET path = excluded.path
RETURNING *;

-- name: Unpublish :execrows
DELETE FROM public_files WHERE token = @token;

-- name: UnpublishPath :exec
-- A file that is deleted, or moved, stops being public.
DELETE FROM public_files WHERE path = @path;
