-- +goose Up

-- An agent is who it is: its name, rules, memory and skills. What makes it
-- think is an engine, which is set up apart and may serve several agents: a
-- loop (Nexus's own is the first kind) on a model of a provider. Where it
-- works is an environment: a Linux reached by SSH, which the connections of
-- kind ssh already are.
CREATE TABLE engines (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug          text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    kind          text NOT NULL CHECK (kind IN ('nexus')),
    name          text NOT NULL CHECK (name <> ''),
    provider_slug text NOT NULL REFERENCES providers (slug),
    model         text NOT NULL CHECK (model <> ''),
    effort        text NOT NULL DEFAULT '', -- empty: the model's default
    -- Tokens of a conversation when it is summed up; 0 is Nexus's own number.
    summary_at    integer NOT NULL DEFAULT 0
        CONSTRAINT engines_summary_at CHECK (summary_at = 0 OR summary_at BETWEEN 20000 AND 2000000),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- One engine for each way the agents were set up, named after its model.
WITH ways AS (
    SELECT DISTINCT provider_slug, model, effort, summary_at FROM agents
), named AS (
    SELECT *, trim(BOTH '-' FROM regexp_replace(
        lower(model || CASE WHEN effort <> '' THEN '-' || effort ELSE '' END), '[^a-z0-9]+', '-', 'g')) AS base
    FROM ways
), numbered AS (
    SELECT *, row_number() OVER (PARTITION BY base ORDER BY provider_slug, summary_at) AS n FROM named
)
INSERT INTO engines (slug, kind, name, provider_slug, model, effort, summary_at)
SELECT CASE WHEN base = '' THEN 'motor' ELSE base END || CASE WHEN n > 1 THEN '-' || n ELSE '' END,
    'nexus',
    model || CASE WHEN effort <> '' THEN ' · ' || effort ELSE '' END
        || CASE WHEN n > 1 THEN ' (' || provider_slug || ')' ELSE '' END,
    provider_slug, model, effort, summary_at
FROM numbered;

ALTER TABLE agents
    ADD COLUMN engine_slug text REFERENCES engines (slug),
    -- Where the agent works: its commands there start in workdir, as a
    -- program opened in a folder. Neither keeps it from going elsewhere.
    ADD COLUMN environment_slug text REFERENCES connections (slug) ON DELETE SET NULL,
    ADD COLUMN workdir text NOT NULL DEFAULT '';

UPDATE agents a SET engine_slug = e.slug
FROM engines e
WHERE (e.provider_slug, e.model, e.effort, e.summary_at) = (a.provider_slug, a.model, a.effort, a.summary_at);

ALTER TABLE agents
    ALTER COLUMN engine_slug SET NOT NULL,
    DROP COLUMN provider_slug,
    DROP COLUMN model,
    DROP COLUMN effort,
    DROP COLUMN summary_at;

-- +goose Down
ALTER TABLE agents
    ADD COLUMN provider_slug text REFERENCES providers (slug),
    ADD COLUMN model text CHECK (model <> ''),
    ADD COLUMN effort text NOT NULL DEFAULT '',
    ADD COLUMN summary_at integer NOT NULL DEFAULT 0
        CONSTRAINT agents_summary_at CHECK (summary_at = 0 OR summary_at BETWEEN 20000 AND 2000000);

UPDATE agents a SET provider_slug = e.provider_slug, model = e.model, effort = e.effort, summary_at = e.summary_at
FROM engines e WHERE e.slug = a.engine_slug;

ALTER TABLE agents
    ALTER COLUMN provider_slug SET NOT NULL,
    ALTER COLUMN model SET NOT NULL,
    DROP COLUMN engine_slug,
    DROP COLUMN environment_slug,
    DROP COLUMN workdir;

DROP TABLE engines;
