-- +goose Up

-- Secrets are kept in wallets: a wallet has a name, what it is for, its keys,
-- and the agents that may use them. An agent never sees a value: a command of
-- its gets it as an environment variable. A sentinel is given its keys one by
-- one, as wallet/KEY.
CREATE TABLE wallets (
    slug        text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9_-]*$'),
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE wallet_agents (
    wallet_slug text NOT NULL REFERENCES wallets (slug) ON DELETE CASCADE ON UPDATE CASCADE,
    agent_slug  text NOT NULL REFERENCES agents (slug) ON DELETE CASCADE ON UPDATE CASCADE,
    PRIMARY KEY (wallet_slug, agent_slug)
);

ALTER TABLE secrets
    ADD COLUMN wallet_slug text REFERENCES wallets (slug) ON DELETE CASCADE ON UPDATE CASCADE,
    ADD COLUMN updated_at  timestamptz NOT NULL DEFAULT now(), -- when its value last changed
    ADD COLUMN used_at     timestamptz,
    ADD COLUMN used_by     text NOT NULL DEFAULT '';           -- agent:<slug> or sentinel:<slug>

-- What there was goes to one wallet, which no agent uses yet.
INSERT INTO wallets (slug, name) SELECT 'general', 'General' WHERE EXISTS (SELECT FROM secrets);
UPDATE secrets SET wallet_slug = 'general';
UPDATE sentinels SET secrets = ARRAY(SELECT 'general/' || k FROM unnest(secrets) WITH ORDINALITY AS u (k, n) ORDER BY n)
WHERE secrets <> '{}';

-- Two wallets may each have a key of the same name.
ALTER TABLE secrets
    ALTER COLUMN wallet_slug SET NOT NULL,
    DROP CONSTRAINT secrets_key_key,
    ADD CONSTRAINT secrets_wallet_key UNIQUE (wallet_slug, key);

-- The keys a command got, as wallet/KEY: their values are hidden in what it wrote.
ALTER TABLE jobs ADD COLUMN secrets text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE jobs DROP COLUMN secrets;
UPDATE sentinels SET secrets = ARRAY(SELECT split_part(k, '/', 2) FROM unnest(secrets) WITH ORDINALITY AS u (k, n) ORDER BY n);
ALTER TABLE secrets DROP CONSTRAINT secrets_wallet_key;
UPDATE secrets s SET key = s.wallet_slug || '_' || s.key
WHERE EXISTS (SELECT FROM secrets o WHERE o.key = s.key AND o.id < s.id);
ALTER TABLE secrets ADD CONSTRAINT secrets_key_key UNIQUE (key),
    DROP COLUMN wallet_slug, DROP COLUMN updated_at, DROP COLUMN used_at, DROP COLUMN used_by;
DROP TABLE wallet_agents, wallets;
