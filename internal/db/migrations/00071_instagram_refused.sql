-- +goose Up

-- The kinds of an Instagram account that Meta wouldn't subscribe it to, as a
-- field the token has no permission for: the others still come.
ALTER TABLE instagrams ADD COLUMN refused text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE instagrams DROP COLUMN refused;
