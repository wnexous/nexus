-- name: AgentCards :many
-- The memories plugged into an agent, in the order they were given.
SELECT folder, writable FROM agent_cards WHERE agent_slug = @agent ORDER BY position, folder;

-- name: DeleteAgentCards :exec
DELETE FROM agent_cards WHERE agent_slug = @agent;

-- name: AddAgentCard :exec
INSERT INTO agent_cards (agent_slug, folder, writable, position) VALUES (@agent, @folder, @writable, @position);

-- name: CardAgents :many
-- The agents a folder is plugged into, with how.
SELECT agent_slug, writable FROM agent_cards WHERE folder = @folder ORDER BY agent_slug;

-- name: AllCards :many
-- Every memory plugged into any agent.
SELECT agent_slug, folder, writable FROM agent_cards ORDER BY folder, agent_slug;
