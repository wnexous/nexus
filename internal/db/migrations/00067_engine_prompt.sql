-- +goose Up

-- Why the prompt cache was lost: Claude Code renders
-- its own system prompt again at each launch, and a launch of the same
-- conversation may get other words of Anthropic's: the whole conversation
-- was written to the cache again. Now Claude Code records the prompt once
-- per conversation, so what Nexus says at its start can't change there:
-- engine_prompt is a sum of what Nexus said when the conversation recorded
-- it, and a turn that finds it changed tells the agent so, in a message.
-- '' for a conversation that recorded nothing of it yet.
ALTER TABLE agent_sessions ADD COLUMN engine_prompt text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN engine_prompt;
