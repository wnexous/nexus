-- +goose Up
-- A command an agent runs on an SSH server is a job there: it runs by itself
-- in a folder of its own, ~/.nexus/jobs/<id>, and so outlives the turn that
-- started it and a restart of Nexus. This is what Nexus knows of each one.
CREATE TABLE jobs (
    id          text PRIMARY KEY DEFAULT nanoid(),  -- also the folder's name
    agent_slug  text NOT NULL REFERENCES agents (slug) ON DELETE CASCADE,
    turn_id     text REFERENCES turns ON DELETE SET NULL,
    call_key    text UNIQUE,                        -- the call that started it, so that it starts once
    connection  text NOT NULL REFERENCES connections (slug) ON DELETE CASCADE,
    command     text NOT NULL,
    -- starting: it may not be on the server yet. waited: its call waits for
    -- it. running: by itself; its result will be an event. The others are
    -- ends: done, lost (its process went away and left no exit code), killed.
    status      text NOT NULL DEFAULT 'starting'
                CHECK (status IN ('starting', 'waited', 'running', 'done', 'lost', 'killed')),
    exit_code   integer,
    last_line   text,                               -- the last it wrote, when last looked at
    parent_ids  text[] NOT NULL DEFAULT '{}',       -- the events its result follows from
    started_at  timestamptz NOT NULL DEFAULT now(),
    ended_at    timestamptz
);

CREATE INDEX jobs_open ON jobs (agent_slug) WHERE status IN ('starting', 'waited', 'running');

-- +goose Down
DROP TABLE jobs;
