-- +goose Up

-- A provider is now one account of a kind, like OpenCode Go, and there can be
-- several of the same kind. The kind, known to the code, gives the address.
ALTER TABLE providers ADD COLUMN kind text;
UPDATE providers SET kind = slug;
ALTER TABLE providers ALTER COLUMN kind SET NOT NULL;

-- Those that were never connected nor used were only there to be connected.
DELETE FROM providers p
WHERE p.api_key IS NULL AND p.slug <> 'fake'
    AND NOT EXISTS (SELECT FROM agents a WHERE a.provider_slug = p.slug)
    AND NOT EXISTS (SELECT FROM agent_sessions s WHERE s.provider_slug = p.slug);

ALTER TABLE providers DROP COLUMN base_url, DROP COLUMN available;
ALTER TABLE providers ADD CONSTRAINT providers_name_check CHECK (name <> '');

-- Removing a provider closes the sessions that used it, and keeps them.
ALTER TABLE agent_sessions DROP CONSTRAINT agent_sessions_provider_slug_fkey;

-- +goose Down
ALTER TABLE providers DROP CONSTRAINT providers_name_check;
ALTER TABLE providers ADD COLUMN base_url text NOT NULL DEFAULT '',
    ADD COLUMN available boolean NOT NULL DEFAULT false;
UPDATE providers SET available = true WHERE kind IN ('fake', 'opencode', 'deepseek');
UPDATE providers SET base_url = 'https://opencode.ai/inference/go/openai/v1' WHERE kind = 'opencode';
UPDATE providers SET base_url = 'https://api.deepseek.com' WHERE kind = 'deepseek';
ALTER TABLE providers DROP COLUMN kind;
INSERT INTO providers (slug, name, available, base_url) VALUES
    ('opencode', 'OpenCode Go', true, 'https://opencode.ai/inference/go/openai/v1'), ('openai', 'OpenAI', false, ''),
    ('anthropic', 'Anthropic', false, ''), ('google', 'Google', false, ''),
    ('deepseek', 'DeepSeek', true, 'https://api.deepseek.com')
ON CONFLICT (slug) DO NOTHING;
ALTER TABLE agent_sessions ADD CONSTRAINT agent_sessions_provider_slug_fkey
    FOREIGN KEY (provider_slug) REFERENCES providers (slug);
