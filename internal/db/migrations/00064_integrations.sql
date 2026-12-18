-- +goose Up

-- More than one integration of a kind, each added from the list of the
-- kinds, and each removed. An integration is one outside server Nexus is
-- joined to; its
-- only kind for now is evolution, an Evolution Go server, whose instances are
-- the WhatsApp numbers. The one server there was becomes the first.
CREATE TABLE integrations (
    slug       text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    kind       text NOT NULL CHECK (kind IN ('evolution')),
    name       text NOT NULL CHECK (name <> ''),
    url        text NOT NULL CHECK (url ~ '^https?://'),
    api_key    text NOT NULL CHECK (api_key <> ''), -- never shown
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO integrations (slug, kind, name, url, api_key, updated_at)
SELECT 'evolution', 'evolution', 'Evolution Go', url, api_key, updated_at FROM evolution_server;

-- Each number is of an integration, and goes with it. Its slug stays unique
-- in all of Nexus: it is in the event types.
ALTER TABLE whatsapps ADD COLUMN integration text REFERENCES integrations (slug) ON DELETE CASCADE;
UPDATE whatsapps SET integration = 'evolution';
ALTER TABLE whatsapps ALTER COLUMN integration SET NOT NULL;
ALTER TABLE whatsapps DROP CONSTRAINT whatsapps_instance;
ALTER TABLE whatsapps ADD CONSTRAINT whatsapps_instance UNIQUE (integration, instance_id);
CREATE INDEX whatsapps_integration ON whatsapps (integration);

DROP TABLE evolution_server;

-- +goose Down
CREATE TABLE evolution_server (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    url        text NOT NULL CHECK (url ~ '^https?://'),
    api_key    text NOT NULL CHECK (api_key <> ''),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO evolution_server (url, api_key, updated_at)
SELECT url, api_key, updated_at FROM integrations WHERE kind = 'evolution' ORDER BY created_at, slug LIMIT 1;
DELETE FROM whatsapps WHERE integration IS DISTINCT FROM
    (SELECT slug FROM integrations WHERE kind = 'evolution' ORDER BY created_at, slug LIMIT 1);
ALTER TABLE whatsapps DROP CONSTRAINT whatsapps_instance;
ALTER TABLE whatsapps ADD CONSTRAINT whatsapps_instance UNIQUE (instance_id);
ALTER TABLE whatsapps DROP COLUMN integration;
DROP TABLE integrations;
