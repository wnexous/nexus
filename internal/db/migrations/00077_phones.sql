-- +goose Up

-- A phone: a real Android, a container of redroid on an environment (an SSH
-- server with Docker, adb and the kernel's binder), which agents use as a
-- person uses a phone and people watch and take over. Nexus reaches it by
-- SSH: adb listens on the server's own address only, at port.
CREATE TABLE phones (
    slug         text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
    name         text NOT NULL CHECK (name <> ''),
    description  text NOT NULL DEFAULT '', -- for agents: what it is for, what is logged in
    environment  text NOT NULL REFERENCES connections(slug) ON DELETE RESTRICT ON UPDATE CASCADE,
    port         integer NOT NULL CHECK (port BETWEEN 1024 AND 65535),
    width        integer NOT NULL DEFAULT 720 CHECK (width BETWEEN 320 AND 2160),
    height       integer NOT NULL DEFAULT 1440 CHECK (height BETWEEN 480 AND 3840),
    dpi          integer NOT NULL DEFAULT 320 CHECK (dpi BETWEEN 120 AND 640),
    enabled      boolean NOT NULL DEFAULT true,
    all_agents   boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT phones_port UNIQUE (environment, port)
);

CREATE TABLE phone_agents (
    phone_slug text NOT NULL REFERENCES phones(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    agent_slug text NOT NULL REFERENCES agents(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    PRIMARY KEY (phone_slug, agent_slug)
);

-- +goose Down
DROP TABLE phone_agents;
DROP TABLE phones;
