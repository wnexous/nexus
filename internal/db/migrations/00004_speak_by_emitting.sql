-- +goose Up

-- Agents now speak only by emitting events: their text is discarded. Open
-- sessions go on, with the new rules and description.
UPDATE agent_sessions SET
    system = replace(system,
        E'- Your final text of the turn is recorded as an agent.reply event.\n'
        '- To create an event, or to talk to another agent, use emit. Don''t emit just to acknowledge or thank.\n',
        E'- Nobody sees the text you write: it is discarded. The only way to say or answer anything is to emit\n'
        '  events. To stay silent, end your turn without emitting.\n'
        '- People see every event, so to talk to them just emit one, without an agent. Answer with the same type\n'
        '  as the event, unless it or your instructions ask for another. Write only the message itself.\n'
        '- To talk to another agent, direct the event to it, but not just to acknowledge or thank.\n'),
    tools = replace(tools,
        '"description":"what happened or what you need, with everything the reader must know"',
        '"description":"the content: for a person, only the message itself; for an agent, what it needs to know"')
WHERE closed_at IS NULL;

-- +goose Down
-- Nothing: the old rules don't match any code that could run on this schema.
SELECT 1;
