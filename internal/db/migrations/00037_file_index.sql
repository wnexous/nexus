-- +goose Up
-- An index of what the files say, beside them: the files stay the truth, and
-- the index can be made again from them. Text files are cut in passages;
-- each is found by its words, and by its meaning if a model makes vectors.

-- Words are compared without accents, if the server has the extension.
-- +goose StatementBegin
DO $$ BEGIN
    CREATE EXTENSION IF NOT EXISTS unaccent;
EXCEPTION WHEN OTHERS THEN
    RAISE NOTICE 'unaccent is not available, so accents will count: %', SQLERRM;
END $$;
-- +goose StatementEnd

CREATE TEXT SEARCH CONFIGURATION pt (COPY = portuguese);

-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM pg_extension WHERE extname = 'unaccent') THEN
        ALTER TEXT SEARCH CONFIGURATION pt ALTER MAPPING FOR hword, hword_part, word WITH unaccent, portuguese_stem;
    END IF;
END $$;
-- +goose StatementEnd

CREATE TABLE indexed_files (
    path       text PRIMARY KEY,
    seen       text NOT NULL,              -- the file as last seen in the bucket: its size and time
    version    text NOT NULL DEFAULT '',   -- the file as its passages were made from
    size       bigint NOT NULL DEFAULT 0,
    modified   timestamptz,
    author     text NOT NULL DEFAULT '',   -- who last wrote it
    title      text NOT NULL DEFAULT '',
    skipped    text,                       -- why it has no passages, if so
    indexed_at timestamptz
);
-- A file is stale while seen <> version.
CREATE INDEX indexed_files_stale ON indexed_files (path) WHERE seen <> version;

CREATE TABLE file_chunks (
    path       text NOT NULL REFERENCES indexed_files ON DELETE CASCADE,
    seq        integer NOT NULL,
    first_line integer NOT NULL,
    last_line  integer NOT NULL,
    header     text NOT NULL,              -- where it is: path, title and headings above it
    body       text NOT NULL,
    hash       bytea NOT NULL,             -- of header and body: finds its vector
    tsv        tsvector NOT NULL,          -- its words: in Portuguese, and as they are
    PRIMARY KEY (path, seq)
);
CREATE INDEX file_chunks_tsv ON file_chunks USING gin (tsv);
CREATE INDEX file_chunks_hash ON file_chunks (hash);

-- A passage's vector, by a model. The same text has the same vector
-- wherever it is, so a file that moves or grows keeps what it had.
CREATE TABLE chunk_vectors (
    hash  bytea NOT NULL,
    model text NOT NULL,
    vec   bytea NOT NULL,                  -- float32, little-endian, of unit length
    PRIMARY KEY (hash, model)
);

-- +goose Down
DROP TABLE chunk_vectors;
DROP TABLE file_chunks;
DROP TABLE indexed_files;
DROP TEXT SEARCH CONFIGURATION pt;
