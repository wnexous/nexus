-- +goose Up

-- A cron creates an event of its type, which goes to the agents subscribed to
-- it, instead of to one agent. The agents of the crons there were subscribe to
-- their events, so nothing changes for them.
ALTER TABLE crons ADD COLUMN event_type text CHECK (event_type ~ '^[a-z0-9][a-z0-9._-]*$');
UPDATE crons SET event_type = 'cron.' || slug;
ALTER TABLE crons ALTER COLUMN event_type SET NOT NULL;
INSERT INTO subscriptions (agent_slug, event_type)
SELECT agent_slug, event_type FROM crons
ON CONFLICT DO NOTHING;
ALTER TABLE crons DROP COLUMN agent_slug;

-- +goose Down
ALTER TABLE crons ADD COLUMN agent_slug text REFERENCES agents (slug) ON DELETE CASCADE;
UPDATE crons c SET agent_slug = (
    SELECT min(s.agent_slug) FROM subscriptions s WHERE type_matches(c.event_type, s.event_type)
);
DELETE FROM crons WHERE agent_slug IS NULL;
ALTER TABLE crons ALTER COLUMN agent_slug SET NOT NULL;
ALTER TABLE crons DROP COLUMN event_type;
