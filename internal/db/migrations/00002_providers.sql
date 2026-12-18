-- +goose Up

-- Checked in the providers' docs on 2026-12-01: chat completions, tools and
-- reasoning_effort, with the assistant's messages sent back unchanged.
UPDATE providers SET base_url = 'https://opencode.ai/inference/go/openai/v1', available = true
WHERE slug = 'opencode';
UPDATE providers SET base_url = 'https://api.deepseek.com', available = true
WHERE slug = 'deepseek';

-- +goose Down
UPDATE providers SET base_url = '', available = false WHERE slug IN ('opencode', 'deepseek');
