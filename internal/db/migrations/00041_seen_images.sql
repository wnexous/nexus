-- +goose Up

-- The images an agent chose to see with fs_see, shrunk. A session's messages
-- only name them, so that the messages stay small; they go to the model with
-- the conversation, each time.
CREATE TABLE seen_images (
    id         text PRIMARY KEY, -- the sha256 of data, in hex
    data       bytea NOT NULL,   -- a JPEG
    width      integer NOT NULL,
    height     integer NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE seen_images;
