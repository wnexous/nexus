-- +goose Up
-- An agent says what it is doing while it works, as text, and who watches it
-- sees that as it goes, so that an agent doesn't work for ten minutes
-- without a word. The rules said that text is discarded, so
-- models wrote none: the rule changes, in the default and in every agent
-- that still has it as it was.

-- A turn's messages are read by its turn: its journal, and what the agent
-- said while it worked, which the pages ask for again and again.
CREATE INDEX session_messages_turn ON session_messages (turn_id, session_id, seq) WHERE turn_id IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE
    old text := E'- Nobody sees the text you write: it is discarded. The only way to say or answer anything is to emit\n'
             || E'  events. To stay silent, end your turn without emitting.\n';
    new text := E'- The text you write is no message: it reaches no one. The only way to say or answer anything is to emit\n'
             || E'  events. To stay silent, end your turn without emitting.\n'
             || E'- While you work on something that takes several steps, say what you are doing: before each step, write\n'
             || E'  one short line of text, in the language of who asked, on what you are about to do or what you just\n'
             || E'  found. Who watches you work sees those lines as you go. Don''t write them for a quick answer.\n';
BEGIN
    UPDATE settings SET value = replace(value, old, new), updated_at = now() WHERE key = 'agent_rules' AND position(old in value) > 0;
    UPDATE agents SET rules = replace(rules, old, new) WHERE position(old in rules) > 0;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
    old text := E'- Nobody sees the text you write: it is discarded. The only way to say or answer anything is to emit\n'
             || E'  events. To stay silent, end your turn without emitting.\n';
    new text := E'- The text you write is no message: it reaches no one. The only way to say or answer anything is to emit\n'
             || E'  events. To stay silent, end your turn without emitting.\n'
             || E'- While you work on something that takes several steps, say what you are doing: before each step, write\n'
             || E'  one short line of text, in the language of who asked, on what you are about to do or what you just\n'
             || E'  found. Who watches you work sees those lines as you go. Don''t write them for a quick answer.\n';
BEGIN
    UPDATE settings SET value = replace(value, new, old) WHERE key = 'agent_rules';
    UPDATE agents SET rules = replace(rules, new, old);
END $$;
-- +goose StatementEnd
DROP INDEX session_messages_turn;
