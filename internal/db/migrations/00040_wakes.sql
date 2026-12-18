-- +goose Up
-- A wake-up an agent set for itself: at that time it gets an event with its
-- note, instead of waiting or polling in a turn. One at a time for each.
CREATE TABLE wakes (
    agent_slug text PRIMARY KEY REFERENCES agents(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    at         timestamptz NOT NULL,
    note       text NOT NULL CHECK (note <> ''),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE wakes;
