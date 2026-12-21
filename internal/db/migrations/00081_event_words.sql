-- +goose Up

-- What was said is found by its words, in Portuguese and without accents, as
-- the files are. Only the start of a very long content counts, since a row
-- with too many words can't be indexed; and a line break inside JSON is \n,
-- which would stick to the word after it. The queries use this same
-- expression.
CREATE INDEX events_words ON events USING gin (to_tsvector('pt', replace(left(context, 100000), '\n', ' ')));

-- +goose Down
DROP INDEX events_words;
