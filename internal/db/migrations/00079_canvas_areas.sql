-- +goose Up

-- On the canvas there are also areas: a named, colored ground behind windows
-- and notes. What has its middle in one is of it, and goes along when it is
-- moved; that is only where things are, so nothing is kept of it. An area's
-- name is its text.
-- An item that is pinned stays where it is, with its size, until unpinned.
-- A window with fit is as high as what it shows.
ALTER TABLE canvas_items DROP CONSTRAINT canvas_items_kind_check;
ALTER TABLE canvas_items ADD CONSTRAINT canvas_items_kind_check CHECK (kind IN ('window', 'note', 'area'));
ALTER TABLE canvas_items ADD COLUMN pinned boolean NOT NULL DEFAULT false;
ALTER TABLE canvas_items ADD COLUMN fit boolean NOT NULL DEFAULT false;
ALTER TABLE canvas_items ADD CONSTRAINT canvas_items_fit CHECK (NOT fit OR kind = 'window');

-- +goose Down
DELETE FROM canvas_items WHERE kind = 'area';
ALTER TABLE canvas_items DROP COLUMN fit;
ALTER TABLE canvas_items DROP COLUMN pinned;
ALTER TABLE canvas_items DROP CONSTRAINT canvas_items_kind_check;
ALTER TABLE canvas_items ADD CONSTRAINT canvas_items_kind_check CHECK (kind IN ('window', 'note'));
