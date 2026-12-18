-- +goose Up

-- On the map every cable comes off, to undo a connection:
-- an agent may be without an engine, and an engine without a provider. Such
-- an agent is unplugged: it doesn't start a turn, and what comes for it waits
-- until it is plugged again. Deleting an engine or a provider unplugs what was
-- plugged into it, instead of being refused.
ALTER TABLE agents ALTER COLUMN engine_slug DROP NOT NULL;
ALTER TABLE agents DROP CONSTRAINT agents_engine_slug_fkey;
ALTER TABLE agents ADD CONSTRAINT agents_engine_slug_fkey
    FOREIGN KEY (engine_slug) REFERENCES engines (slug) ON DELETE SET NULL;
ALTER TABLE engines ALTER COLUMN provider_slug DROP NOT NULL;
ALTER TABLE engines DROP CONSTRAINT engines_provider_slug_fkey;
ALTER TABLE engines ADD CONSTRAINT engines_provider_slug_fkey
    FOREIGN KEY (provider_slug) REFERENCES providers (slug) ON DELETE SET NULL;

-- An engine plugged into a provider again, its agents may have events waiting.
-- +goose StatementBegin
CREATE FUNCTION notify_engine_agents() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('agents', a.slug) FROM agents a WHERE a.engine_slug = NEW.slug;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER engines_notify AFTER UPDATE OF provider_slug ON engines
    FOR EACH ROW EXECUTE FUNCTION notify_engine_agents();

-- +goose Down
DROP TRIGGER engines_notify ON engines;
DROP FUNCTION notify_engine_agents();
-- What was unplugged goes back to the first there is.
UPDATE engines SET provider_slug = (SELECT slug FROM providers ORDER BY slug LIMIT 1) WHERE provider_slug IS NULL;
UPDATE agents SET engine_slug = (SELECT slug FROM engines ORDER BY slug LIMIT 1) WHERE engine_slug IS NULL;
ALTER TABLE engines DROP CONSTRAINT engines_provider_slug_fkey;
ALTER TABLE engines ADD CONSTRAINT engines_provider_slug_fkey FOREIGN KEY (provider_slug) REFERENCES providers (slug);
ALTER TABLE engines ALTER COLUMN provider_slug SET NOT NULL;
ALTER TABLE agents DROP CONSTRAINT agents_engine_slug_fkey;
ALTER TABLE agents ADD CONSTRAINT agents_engine_slug_fkey FOREIGN KEY (engine_slug) REFERENCES engines (slug);
ALTER TABLE agents ALTER COLUMN engine_slug SET NOT NULL;
