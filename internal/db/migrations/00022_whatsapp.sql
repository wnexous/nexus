-- +goose Up

-- WhatsApp numbers, through an Evolution Go server: each is
-- an instance there, whose events Nexus gets on a WebSocket and turns into
-- events whatsapp.<slug>.<kind>.
CREATE TABLE evolution_server (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id), -- only one
    url        text NOT NULL CHECK (url ~ '^https?://'),
    api_key    text NOT NULL CHECK (api_key <> ''),          -- the global key, never shown
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE whatsapps (
    slug        text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    name        text NOT NULL CHECK (name <> ''),
    instance_id text NOT NULL,           -- in Evolution Go
    token       text NOT NULL,           -- of the instance, never shown
    kinds       text[] NOT NULL,         -- that become events
    enabled     boolean NOT NULL DEFAULT true,
    connected   boolean NOT NULL DEFAULT false, -- the number, to WhatsApp
    listening   boolean NOT NULL DEFAULT false, -- Nexus, to its events
    phone       text NOT NULL DEFAULT '',
    last_event_at timestamptz,
    last_error  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE whatsapps;
DROP TABLE evolution_server;
