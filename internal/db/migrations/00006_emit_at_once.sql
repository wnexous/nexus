-- +goose Up

-- Events are created as soon as they are emitted. Open sessions go on.
UPDATE agent_sessions SET tools = replace(tools,
    'Create an event when your turn ends. It goes', 'Create an event right away. It goes')
WHERE closed_at IS NULL;

-- +goose Down
UPDATE agent_sessions SET tools = replace(tools,
    'Create an event right away. It goes', 'Create an event when your turn ends. It goes')
WHERE closed_at IS NULL;
