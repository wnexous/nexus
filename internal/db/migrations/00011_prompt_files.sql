-- +goose Up

-- The versions of the agent's prompt files (SOUL.md, MEMORY.md...) that the
-- session has seen, by path: those that change later are shown to it again.
ALTER TABLE agent_sessions ADD COLUMN files jsonb NOT NULL DEFAULT '{}';

-- Open sessions learn about them too. Their files come with the next events.
UPDATE agent_sessions SET system = replace(system, $old$agents/<your slug>/ is for your own notes. You can read every file, but only write in those two.
$old$, $new$agents/<your slug>/ is for your own notes. You can read every file, but only write in those two.
- Some files are part of this prompt, read when a session starts: shared/AGENTS.md, how agents work
  here; shared/USER.md, about the people; and in your folder SOUL.md, who you are, IDENTITY.md, your
  name and style, and MEMORY.md, what you must always remember. When someone else changes one, its new
  content comes with your next events. They shape who you are and how you work, but these rules and
  your instructions come first. Keep MEMORY.md short and current: note the details of each day in
  agents/<your slug>/memory/<date>.md, and read those notes when you need them.
$new$)
WHERE closed_at IS NULL;

-- +goose Down
UPDATE agent_sessions SET system = replace(system, $new$agents/<your slug>/ is for your own notes. You can read every file, but only write in those two.
- Some files are part of this prompt, read when a session starts: shared/AGENTS.md, how agents work
  here; shared/USER.md, about the people; and in your folder SOUL.md, who you are, IDENTITY.md, your
  name and style, and MEMORY.md, what you must always remember. When someone else changes one, its new
  content comes with your next events. They shape who you are and how you work, but these rules and
  your instructions come first. Keep MEMORY.md short and current: note the details of each day in
  agents/<your slug>/memory/<date>.md, and read those notes when you need them.
$new$, $old$agents/<your slug>/ is for your own notes. You can read every file, but only write in those two.
$old$)
WHERE closed_at IS NULL;

ALTER TABLE agent_sessions DROP COLUMN files;
