-- +goose Up

-- Whether Nexus asked the turn, once, to check what it delivered. It is kept
-- on the turn, and not read from the conversation: a summary in the middle
-- of a turn takes the question out of it.
ALTER TABLE turns ADD COLUMN reviewed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE turns DROP COLUMN reviewed;
