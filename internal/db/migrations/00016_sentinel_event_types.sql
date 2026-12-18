-- +goose Up

-- The type of the events a sentinel creates can be chosen; it was
-- always sentinel.<slug>, which is still what one gets without choosing.
ALTER TABLE sentinels ADD COLUMN event_type text CHECK (event_type ~ '^[a-z0-9][a-z0-9._-]*$');
UPDATE sentinels SET event_type = 'sentinel.' || slug;
ALTER TABLE sentinels ALTER COLUMN event_type SET NOT NULL;

-- +goose Down
ALTER TABLE sentinels DROP COLUMN event_type;
