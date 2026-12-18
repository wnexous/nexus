-- +goose Up

-- No limit on how long a chain of events goes, by design. hops still
-- counts it.
ALTER TABLE events DROP CONSTRAINT events_max_hops;

-- +goose Down
ALTER TABLE events ADD CONSTRAINT events_max_hops CHECK (hops <= 10) NOT VALID;
