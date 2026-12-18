-- +goose Up

-- The bucket in two folders: memory/, a folder for each
-- memory, and files/, for the rest. There is no memory for all agents: what
-- was shared/ is a memory plugged into each agent there was. Nexus moves the
-- files when it starts (agent.Relayout); here the rules say where things
-- are, in the default and in every agent that still has the lines as they
-- were.
-- +goose StatementBegin
DO $$
DECLARE
    old1 text := E'- Keep what must last in files, with the fs tools. Your folder, agents/<your slug>/, is your memory, and\n'
              || E'  shared/ is the memory of all agents: put there what helps the others. What you make to deliver or\n'
              || E'  share, like images, reports and documents, goes in Arquivos: any folder outside agents/, shared/ and\n'
              || E'  cards/, like files/<subject>/. A file there can be made public, with a link anyone opens without\n'
              || E'  logging in: POST /api/public. You can read, write and delete any file, anywhere.\n';
    new1 text := E'- Keep what must last in files, with the fs tools. They are in two folders. memory/ has the memories,\n'
              || E'  each in a folder of its own: yours is memory/<your slug>/, and others may be plugged into you, as a\n'
              || E'  way to share what you know with other agents. files/ has the rest: what you make to deliver or\n'
              || E'  share, like images, reports and documents, goes in files/<subject>/. A file there can be made\n'
              || E'  public, with a link anyone opens without logging in: POST /api/public. You can read, write and delete\n'
              || E'  any file of the two folders, except in a memory plugged into you to read only.\n';
    old2 text := E'- Some files are part of this prompt, read when a session starts: shared/AGENTS.md, how agents work\n'
              || E'  here; shared/USER.md, about the people; and in your folder SOUL.md, who you are, IDENTITY.md, your\n'
              || E'  name and style, and MEMORY.md, what you must always remember. When someone else changes one, its new\n'
              || E'  content comes with your next events. They shape who you are and how you work, but these rules and\n'
              || E'  your instructions come first. Keep MEMORY.md short and current: note the details of each day in\n'
              || E'  agents/<your slug>/memory/<date>.md, and read those notes when you need them. When a fact changes,\n';
    new2 text := E'- Some files are part of this prompt, read when a session starts: in your memory, SOUL.md, who you are,\n'
              || E'  IDENTITY.md, your name and style, and MEMORY.md, what you must always remember; and the MEMORY.md of\n'
              || E'  each memory plugged into you. When someone else changes one, its new content comes with your next\n'
              || E'  events. They shape who you are and how you work, but these rules and your instructions come first.\n'
              || E'  Keep MEMORY.md short and current: note the details of each day in memory/<your slug>/memory/<date>.md,\n'
              || E'  and read those notes when you need them. When a fact changes,\n';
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
    old1 text := E'- Keep what must last in files, with the fs tools. Your folder, agents/<your slug>/, is your memory, and\n'
              || E'  shared/ is the memory of all agents: put there what helps the others. What you make to deliver or\n'
              || E'  share, like images, reports and documents, goes in Arquivos: any folder outside agents/, shared/ and\n'
              || E'  cards/, like files/<subject>/. A file there can be made public, with a link anyone opens without\n'
              || E'  logging in: POST /api/public. You can read, write and delete any file, anywhere.\n';
    new1 text := E'- Keep what must last in files, with the fs tools. They are in two folders. memory/ has the memories,\n'
              || E'  each in a folder of its own: yours is memory/<your slug>/, and others may be plugged into you, as a\n'
              || E'  way to share what you know with other agents. files/ has the rest: what you make to deliver or\n'
              || E'  share, like images, reports and documents, goes in files/<subject>/. A file there can be made\n'
              || E'  public, with a link anyone opens without logging in: POST /api/public. You can read, write and delete\n'
              || E'  any file of the two folders, except in a memory plugged into you to read only.\n';
    old2 text := E'- Some files are part of this prompt, read when a session starts: shared/AGENTS.md, how agents work\n'
              || E'  here; shared/USER.md, about the people; and in your folder SOUL.md, who you are, IDENTITY.md, your\n'
              || E'  name and style, and MEMORY.md, what you must always remember. When someone else changes one, its new\n'
              || E'  content comes with your next events. They shape who you are and how you work, but these rules and\n'
              || E'  your instructions come first. Keep MEMORY.md short and current: note the details of each day in\n'
              || E'  agents/<your slug>/memory/<date>.md, and read those notes when you need them. When a fact changes,\n';
    new2 text := E'- Some files are part of this prompt, read when a session starts: in your memory, SOUL.md, who you are,\n'
              || E'  IDENTITY.md, your name and style, and MEMORY.md, what you must always remember; and the MEMORY.md of\n'
              || E'  each memory plugged into you. When someone else changes one, its new content comes with your next\n'
              || E'  events. They shape who you are and how you work, but these rules and your instructions come first.\n'
              || E'  Keep MEMORY.md short and current: note the details of each day in memory/<your slug>/memory/<date>.md,\n'
              || E'  and read those notes when you need them. When a fact changes,\n';
BEGIN
    UPDATE settings SET value = replace(replace(value, new1, old1), new2, old2) WHERE key = 'agent_rules';
    UPDATE agents SET rules = replace(replace(rules, new1, old1), new2, old2);
END $$;
-- +goose StatementEnd
