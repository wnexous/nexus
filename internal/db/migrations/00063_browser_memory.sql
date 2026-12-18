-- +goose Up
-- How much memory the browsers used, every two minutes, for a week, to see
-- what each browser takes: one kept open once grew to 1.1 GB of the
-- container's 2 GB with nobody using it. slug is the
-- browser, '' the whole container; a browser that is closed has no rows.
CREATE TABLE browser_memory (
    at timestamptz NOT NULL DEFAULT now(),
    slug text NOT NULL,
    memory bigint NOT NULL,
    PRIMARY KEY (slug, at)
);
CREATE INDEX browser_memory_at ON browser_memory (at);

-- +goose Down
DROP TABLE browser_memory;
