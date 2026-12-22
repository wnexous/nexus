-- +goose Up
-- Who listens to a type may do so to one profile only: chat@ana is what ana,
-- a person or an agent, says in the chat. Without @, it is of anyone.
-- +goose StatementBegin
CREATE FUNCTION hears(listens text, event_type text, source text, person text) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT type_matches(event_type, split_part(listens, '@', 1))
        AND CASE split_part(listens, '@', 2)
            WHEN '' THEN true
            ELSE source = 'agent:' || split_part(listens, '@', 2) OR source = 'user' AND person = split_part(listens, '@', 2)
        END
$$;
-- +goose StatementEnd

ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_event_type_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_event_type_check
    CHECK (event_type ~ '^([a-z0-9._*-]*[a-z0-9][a-z0-9._*-]*|\*)(@[a-z0-9][a-z0-9_-]*)?$');
ALTER TABLE sentinel_subscriptions DROP CONSTRAINT sentinel_subscriptions_event_type_check;
ALTER TABLE sentinel_subscriptions ADD CONSTRAINT sentinel_subscriptions_event_type_check
    CHECK (event_type ~ '^([a-z0-9._*-]*[a-z0-9][a-z0-9._*-]*|\*)(@[a-z0-9][a-z0-9_-]*)?$');
ALTER TABLE webhook_subscriptions DROP CONSTRAINT webhook_subscriptions_event_type_check;
ALTER TABLE webhook_subscriptions ADD CONSTRAINT webhook_subscriptions_event_type_check
    CHECK (event_type ~ '^([a-z0-9._*-]*[a-z0-9][a-z0-9._*-]*|\*)(@[a-z0-9][a-z0-9_-]*)?$');

-- +goose Down
DELETE FROM subscriptions WHERE position('@' in event_type) > 0;
DELETE FROM sentinel_subscriptions WHERE position('@' in event_type) > 0;
DELETE FROM webhook_subscriptions WHERE position('@' in event_type) > 0;
ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_event_type_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_event_type_check
    CHECK (event_type ~ '^[a-z0-9._*-]+$' AND (event_type = '*' OR event_type ~ '[a-z0-9]'));
ALTER TABLE sentinel_subscriptions DROP CONSTRAINT sentinel_subscriptions_event_type_check;
ALTER TABLE sentinel_subscriptions ADD CONSTRAINT sentinel_subscriptions_event_type_check
    CHECK (event_type ~ '^[a-z0-9._*-]+$' AND (event_type = '*' OR event_type ~ '[a-z0-9]'));
ALTER TABLE webhook_subscriptions DROP CONSTRAINT webhook_subscriptions_event_type_check;
ALTER TABLE webhook_subscriptions ADD CONSTRAINT webhook_subscriptions_event_type_check
    CHECK (event_type ~ '^[a-z0-9._*-]+$' AND (event_type = '*' OR event_type ~ '[a-z0-9]'));
DROP FUNCTION hears;
