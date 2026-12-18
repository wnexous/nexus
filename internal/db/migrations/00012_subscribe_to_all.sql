-- +goose Up

-- An agent may subscribe to * too, and receive every event.
-- Its own events still don't come back to it, and the limits on hops and on
-- events per hour keep agents from waking each other forever.
ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_event_type_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_event_type_check
    CHECK (event_type ~ '^[a-z0-9._*-]+$' AND (event_type = '*' OR event_type ~ '[a-z0-9]'));

-- +goose Down
DELETE FROM subscriptions WHERE event_type !~ '[a-z0-9]';
ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_event_type_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_event_type_check
    CHECK (event_type ~ '^[a-z0-9._*-]+$' AND event_type ~ '[a-z0-9]');
