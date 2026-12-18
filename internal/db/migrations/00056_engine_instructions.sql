-- +goose Up

-- What an engine is told before anything, written by its owner: in the place
-- of its maker's own instructions (Claude Code's, Codex's), and before what
-- Nexus and the agent say. Empty: the maker's own, as before.
ALTER TABLE engines ADD COLUMN instructions text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE engines DROP COLUMN instructions;
