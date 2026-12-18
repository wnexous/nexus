-- +goose Up

-- Memories plugged into an agent: memory cards. A
-- card is a folder of the files, and its MEMORY.md goes in the prompt of
-- every agent it is plugged into, as an agent's own MEMORY.md does; the rest
-- of the folder is read and searched when needed. The agent's own folder and
-- shared/ are always there, so they aren't listed. writable: the agent may
-- write in the folder; else it only reads it.
CREATE TABLE agent_cards (
    agent_slug text NOT NULL REFERENCES agents (slug) ON DELETE CASCADE ON UPDATE CASCADE,
    folder     text NOT NULL CHECK (folder LIKE '%/' AND length(folder) BETWEEN 2 AND 300 AND folder <> 'shared/'),
    writable   boolean NOT NULL DEFAULT false,
    position   integer NOT NULL DEFAULT 0, -- the order they were given in
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_slug, folder)
);

-- A fact that changes keeps its history: the rules say how, in the default
-- and in every agent that still has the line as it was.
-- +goose StatementBegin
DO $$
DECLARE
    old text := E'  agents/<your slug>/memory/<date>.md, and read those notes when you need them.\n';
    new text := E'  agents/<your slug>/memory/<date>.md, and read those notes when you need them. When a fact changes,\n'
             || E'  write its new value in MEMORY.md with the date it changed, and in that day''s notes "X changed from A\n'
             || E'  to B"; never delete the old notes. A memory plugged into you works the same way, in its own folder.\n';
BEGIN
    UPDATE settings SET value = replace(value, old, new), updated_at = now() WHERE key = 'agent_rules' AND position(old in value) > 0;
    UPDATE agents SET rules = replace(rules, old, new) WHERE position(old in rules) > 0;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
    old text := E'  agents/<your slug>/memory/<date>.md, and read those notes when you need them.\n';
    new text := E'  agents/<your slug>/memory/<date>.md, and read those notes when you need them. When a fact changes,\n'
             || E'  write its new value in MEMORY.md with the date it changed, and in that day''s notes "X changed from A\n'
             || E'  to B"; never delete the old notes. A memory plugged into you works the same way, in its own folder.\n';
BEGIN
    UPDATE settings SET value = replace(value, new, old) WHERE key = 'agent_rules';
    UPDATE agents SET rules = replace(rules, new, old);
END $$;
-- +goose StatementEnd
DROP TABLE agent_cards;
