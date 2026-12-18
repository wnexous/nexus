-- name: SeeFile :exec
-- A file as it is in the bucket now. It is stale if its passages were made
-- from another.
INSERT INTO indexed_files (path, seen, size, modified) VALUES (@path, @seen, @size, sqlc.narg(modified))
ON CONFLICT (path) DO UPDATE SET seen = excluded.seen, size = excluded.size, modified = coalesce(excluded.modified, indexed_files.modified);

-- name: StaleFiles :many
SELECT path FROM indexed_files WHERE seen <> version ORDER BY path LIMIT @max_files;

-- name: IndexedPaths :many
SELECT path, seen FROM indexed_files ORDER BY path;

-- name: SeenOf :one
SELECT seen FROM indexed_files WHERE path = @path;

-- name: ForgetFile :exec
DELETE FROM indexed_files WHERE path = @path;

-- name: FileIndexed :exec
-- Its passages were made from the file as it was seen then.
UPDATE indexed_files
SET version = @version, seen = CASE WHEN seen = @was THEN @version ELSE seen END, size = @size, modified = sqlc.narg(modified),
    author = @author, title = @title, skipped = sqlc.narg(skipped), indexed_at = now()
WHERE path = @path;

-- name: DeleteChunks :exec
DELETE FROM file_chunks WHERE path = @path;

-- name: AddChunk :exec
INSERT INTO file_chunks (path, seq, first_line, last_line, header, body, hash, tsv)
VALUES (@path, @seq, @first_line, @last_line, @header, @body, @hash,
        setweight(to_tsvector('pt', @header), 'A') || to_tsvector('pt', @body) || to_tsvector('simple', @body));

-- name: ChunksWithoutVector :many
-- Passages that a model has no vector for yet.
SELECT DISTINCT ON (c.hash) c.hash, c.header, c.body FROM file_chunks c
WHERE NOT EXISTS (SELECT FROM chunk_vectors v WHERE v.hash = c.hash AND v.model = @model)
LIMIT @max_chunks;

-- name: AddVector :exec
INSERT INTO chunk_vectors (hash, model, vec) VALUES (@hash, @model, @vec) ON CONFLICT DO NOTHING;

-- name: Vectors :many
-- Every passage that passes the filters, with its vector by a model.
SELECT c.path, c.seq, v.vec FROM file_chunks c
JOIN indexed_files f ON f.path = c.path
JOIN chunk_vectors v ON v.hash = c.hash AND v.model = @model
WHERE (@folder::text = '' OR starts_with(c.path, @folder))
  AND (@author::text = '' OR f.author = @author)
  AND (sqlc.narg(since)::timestamptz IS NULL OR f.modified >= sqlc.narg(since));

-- name: ChunksByAllWords :many
-- The passages that have every word of the query.
SELECT c.path, c.seq FROM file_chunks c
JOIN indexed_files f ON f.path = c.path
WHERE c.tsv @@ (plainto_tsquery('pt', @query) || plainto_tsquery('simple', @query))
  AND (@folder::text = '' OR starts_with(c.path, @folder))
  AND (@author::text = '' OR f.author = @author)
  AND (sqlc.narg(since)::timestamptz IS NULL OR f.modified >= sqlc.narg(since))
LIMIT 200;

-- name: ChunksByAnyWord :many
-- The passages that have some word of the query, the best first.
SELECT c.path, c.seq, ts_rank_cd(c.tsv, q.any)::real AS rank
FROM file_chunks c
JOIN indexed_files f ON f.path = c.path,
     (SELECT replace((plainto_tsquery('pt', @query) || plainto_tsquery('simple', @query))::text, '&', '|')::tsquery AS any) AS q
WHERE c.tsv @@ q.any
  AND (@folder::text = '' OR starts_with(c.path, @folder))
  AND (@author::text = '' OR f.author = @author)
  AND (sqlc.narg(since)::timestamptz IS NULL OR f.modified >= sqlc.narg(since))
ORDER BY rank DESC
LIMIT @max_chunks;

-- name: GetChunk :one
SELECT c.path, c.seq, c.first_line, c.last_line, c.header, c.body, f.author, f.modified, f.title, (f.seen <> f.version)::boolean AS stale
FROM file_chunks c JOIN indexed_files f ON f.path = c.path
WHERE c.path = @path AND c.seq = @seq;

-- name: IndexStatus :one
-- How the index is: files with passages, files left out, files waiting,
-- passages, and passages with a vector by a model.
SELECT
    (SELECT count(*) FROM indexed_files WHERE skipped IS NULL AND seen = version) AS files,
    (SELECT count(*) FROM indexed_files WHERE skipped IS NOT NULL AND seen = version) AS skipped,
    (SELECT count(*) FROM indexed_files WHERE seen <> version) AS waiting,
    (SELECT count(*) FROM file_chunks) AS chunks,
    (SELECT count(*) FROM file_chunks c WHERE EXISTS (SELECT FROM chunk_vectors v WHERE v.hash = c.hash AND v.model = @model)) AS with_vector;
