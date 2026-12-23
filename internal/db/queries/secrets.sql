-- name: ListWallets :many
SELECT w.*,
    (SELECT coalesce(array_agg(agent_slug ORDER BY agent_slug), '{}')
     FROM wallet_agents a WHERE a.wallet_slug = w.slug)::text[] AS agents,
    -- The sentinels that read a key of it.
    (SELECT coalesce(array_agg(s.slug ORDER BY s.slug), '{}')
     FROM sentinels s WHERE EXISTS (SELECT FROM unnest(s.secrets) k WHERE split_part(k, '/', 1) = w.slug))::text[] AS sentinels
FROM wallets w ORDER BY lower(w.name), w.slug;

-- name: WalletAgents :many
SELECT agent_slug FROM wallet_agents WHERE wallet_slug = @slug ORDER BY agent_slug;

-- name: CreateWallet :exec
INSERT INTO wallets (slug, name, description) VALUES (@slug, @name, @description);

-- name: UpdateWallet :execrows
UPDATE wallets SET name = @name, description = @description, updated_at = now() WHERE slug = @slug;

-- name: DeleteWallet :execrows
DELETE FROM wallets WHERE slug = @slug;

-- name: RemoveOtherWalletAgents :exec
DELETE FROM wallet_agents
WHERE wallet_slug = @slug AND agent_slug <> ALL (coalesce(@agents::text[], '{}')); -- a nil slice is null

-- name: AddWalletAgents :exec
INSERT INTO wallet_agents (wallet_slug, agent_slug)
SELECT @slug, unnest(@agents::text[])
ON CONFLICT DO NOTHING;

-- name: AgentWallets :many
-- The wallets an agent may use the keys of.
SELECT w.* FROM wallets w JOIN wallet_agents a ON a.wallet_slug = w.slug
WHERE a.agent_slug = @agent ORDER BY w.slug;

-- name: ListSecrets :many
-- Without the values, which are never listed.
SELECT wallet_slug, key, updated_at, used_at, used_by FROM secrets ORDER BY wallet_slug, key;

-- name: SaveSecret :exec
INSERT INTO secrets (wallet_slug, key, value) VALUES (@wallet, @key, @value)
ON CONFLICT (wallet_slug, key) DO UPDATE SET value = excluded.value, updated_at = now();

-- name: DeleteSecret :execrows
DELETE FROM secrets WHERE wallet_slug = @wallet AND key = @key;

-- name: SecretValues :many
-- The values of the keys named, each as wallet/KEY.
SELECT wallet_slug, key, value FROM secrets WHERE wallet_slug || '/' || key = ANY (@names::text[]) ORDER BY wallet_slug, key;

-- name: AgentSecretValues :many
-- The same, only of the wallets an agent is in.
SELECT s.wallet_slug, s.key, s.value FROM secrets s
JOIN wallet_agents a ON a.wallet_slug = s.wallet_slug AND a.agent_slug = @agent
WHERE s.wallet_slug || '/' || s.key = ANY (@names::text[]) ORDER BY s.wallet_slug, s.key;

-- name: SecretsUsed :exec
UPDATE secrets SET used_at = now(), used_by = @by WHERE wallet_slug || '/' || key = ANY (@names::text[]);
