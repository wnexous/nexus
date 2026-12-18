-- +goose Up

-- A memory has no owner: the one with an agent's name is
-- plugged into it like any other, first and read and write, and can be
-- unplugged. SOUL.md, IDENTITY.md and MEMORY.md go in the prompt from every
-- memory plugged in.
UPDATE agent_cards SET position = position + 1;
INSERT INTO agent_cards (agent_slug, folder, writable, position)
SELECT slug, 'memory/' || slug || '/', true, 0 FROM agents
ON CONFLICT (agent_slug, folder) DO UPDATE SET writable = true, position = 0;

-- The rules say so, in the default and in every agent that still has the
-- lines as they were.
-- +goose StatementBegin
DO $$
DECLARE
    old1 text := E'  each in a folder of its own: yours is memory/<your slug>/, and others may be plugged into you, as a\n'
              || E'  way to share what you know with other agents. files/ has the rest: what you make to deliver or\n';
    new1 text := E'  each in a folder of its own, of no agent: those plugged into you are your memory, and the same one\n'
              || E'  may be plugged into other agents too. files/ has the rest: what you make to deliver or\n';
    old2 text := E'- Some files are part of this prompt, read when a session starts: in your memory, SOUL.md, who you are,\n'
              || E'  IDENTITY.md, your name and style, and MEMORY.md, what you must always remember; and the MEMORY.md of\n'
              || E'  each memory plugged into you. When someone else changes one, its new content comes with your next\n'
              || E'  events. They shape who you are and how you work, but these rules and your instructions come first.\n'
              || E'  Keep MEMORY.md short and current: note the details of each day in memory/<your slug>/memory/<date>.md,\n'
              || E'  and read those notes when you need them. When a fact changes,\n';
    new2 text := E'- Some files are part of this prompt, read when a session starts: of each memory plugged into you, its\n'
              || E'  SOUL.md, who you are, IDENTITY.md, your name and style, and MEMORY.md, what you must always remember.\n'
              || E'  When someone else changes one, its new content comes with your next events. They shape who you are\n'
              || E'  and how you work, but these rules and your instructions come first. Keep MEMORY.md short and current:\n'
              || E'  note the details of each day in memory/<date>.md inside the first memory you write in, and read\n'
              || E'  those notes when you need them. When a fact changes,\n';
BEGIN
    UPDATE settings SET value = replace(replace(value, old1, new1), old2, new2), updated_at = now()
    WHERE key = 'agent_rules' AND (position(old1 in value) > 0 OR position(old2 in value) > 0);
    UPDATE agents SET rules = replace(replace(rules, old1, new1), old2, new2)
    WHERE position(old1 in rules) > 0 OR position(old2 in rules) > 0;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
    old1 text := E'  each in a folder of its own: yours is memory/<your slug>/, and others may be plugged into you, as a\n'
              || E'  way to share what you know with other agents. files/ has the rest: what you make to deliver or\n';
    new1 text := E'  each in a folder of its own, of no agent: those plugged into you are your memory, and the same one\n'
              || E'  may be plugged into other agents too. files/ has the rest: what you make to deliver or\n';
    old2 text := E'- Some files are part of this prompt, read when a session starts: in your memory, SOUL.md, who you are,\n'
              || E'  IDENTITY.md, your name and style, and MEMORY.md, what you must always remember; and the MEMORY.md of\n'
              || E'  each memory plugged into you. When someone else changes one, its new content comes with your next\n'
              || E'  events. They shape who you are and how you work, but these rules and your instructions come first.\n'
              || E'  Keep MEMORY.md short and current: note the details of each day in memory/<your slug>/memory/<date>.md,\n'
              || E'  and read those notes when you need them. When a fact changes,\n';
    new2 text := E'- Some files are part of this prompt, read when a session starts: of each memory plugged into you, its\n'
              || E'  SOUL.md, who you are, IDENTITY.md, your name and style, and MEMORY.md, what you must always remember.\n'
              || E'  When someone else changes one, its new content comes with your next events. They shape who you are\n'
              || E'  and how you work, but these rules and your instructions come first. Keep MEMORY.md short and current:\n'
              || E'  note the details of each day in memory/<date>.md inside the first memory you write in, and read\n'
              || E'  those notes when you need them. When a fact changes,\n';
BEGIN
    UPDATE settings SET value = replace(replace(value, new1, old1), new2, old2) WHERE key = 'agent_rules';
    UPDATE agents SET rules = replace(replace(rules, new1, old1), new2, old2);
END $$;
-- +goose StatementEnd
DELETE FROM agent_cards WHERE folder = 'memory/' || agent_slug || '/';
UPDATE agent_cards SET position = greatest(position - 1, 0);
