-- +goose Up

-- In a pattern, * is any text, even empty: order.* matches order.new and
-- order.new.urgent. Everything else is literal, also what LIKE treats as special.
-- +goose StatementBegin
CREATE FUNCTION type_matches(event_type text, pattern text) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT event_type LIKE
        replace(replace(replace(replace(pattern, '\', '\\'), '%', '\%'), '_', '\_'), '*', '%')
$$;
-- +goose StatementEnd

-- Subscriptions take patterns, but not just *: agents would wake each other
-- with everything they say.
ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_event_type_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_event_type_check
    CHECK (event_type ~ '^[a-z0-9._*-]+$' AND event_type ~ '[a-z0-9]');

-- +goose Down
DELETE FROM subscriptions WHERE event_type !~ '^[a-z0-9][a-z0-9._-]*$';
ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_event_type_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_event_type_check
    CHECK (event_type ~ '^[a-z0-9][a-z0-9._-]*$');
DROP FUNCTION type_matches;
