-- +goose Up

-- The canvas: the one board that everyone in Nexus shares, the desk of the
-- web app. On it are windows, each showing a page of Nexus, and notes of
-- text, each where someone put it, at x and y, w wide and h high, in the
-- canvas's own units. z is the order in which they cover each other: the
-- highest is in front.
CREATE TABLE canvas_items (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind        text NOT NULL CHECK (kind IN ('window', 'note')),
    path        text NOT NULL DEFAULT '' CHECK (length(path) <= 2000), -- what a window shows, like /agents/heitor
    text        text NOT NULL DEFAULT '' CHECK (length(text) <= 20000), -- what a note says
    color       text NOT NULL DEFAULT '' CHECK (color ~ '^[a-z]{0,20}$'), -- of a note: a name the web app knows
    x           double precision NOT NULL CHECK (x BETWEEN -1e7 AND 1e7),
    y           double precision NOT NULL CHECK (y BETWEEN -1e7 AND 1e7),
    w           double precision NOT NULL CHECK (w BETWEEN 40 AND 20000),
    h           double precision NOT NULL CHECK (h BETWEEN 40 AND 20000),
    z           bigint NOT NULL DEFAULT 0,
    created_by  text NOT NULL, -- a person's handle, or agent:<slug>
    updated_by  text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT canvas_items_window CHECK (kind <> 'window' OR path LIKE '/%')
);

-- The agents that may see the canvas, and of them those that may also
-- change it: open, move and close what is on it.
CREATE TABLE canvas_agents (
    agent_slug text PRIMARY KEY REFERENCES agents(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    can_change boolean NOT NULL DEFAULT false
);

-- +goose Down
DROP TABLE canvas_agents;
DROP TABLE canvas_items;
