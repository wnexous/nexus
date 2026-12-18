-- +goose Up
-- Where a piece of the map stands, when someone moved it there, so that it
-- stays where it was put. A piece is named as the map names
-- it: agent:<slug>, engine:<slug>, provider:<slug>, memory:<folder>,
-- browser:<slug> or env:<slug>; x and z are on the floor. Without a row the
-- map places the piece itself. A row of something that is gone does nothing.
CREATE TABLE map_places (
    item text PRIMARY KEY,
    x double precision NOT NULL,
    z double precision NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE map_places;
