-- +goose Up

-- What a person's plan said last of each of its limits, as the engine that
-- runs on it heard: the part used, whether it is reached and when it starts
-- over. A plan that doesn't tell has no rows.
CREATE TABLE provider_limits (
    provider_slug text NOT NULL REFERENCES providers (slug) ON DELETE CASCADE ON UPDATE CASCADE,
    name          text NOT NULL CHECK (name <> ''), -- five_hour, seven_day, or of one model: model:<its name>
    used          double precision,                 -- 0 to 1; null if it wasn't told
    status        text NOT NULL DEFAULT '',         -- allowed, allowed_warning or rejected; empty if it wasn't told
    resets_at     timestamptz,
    seen_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider_slug, name)
);

-- What was spent since a moment is asked of the calls to models only.
CREATE INDEX session_messages_spent ON session_messages (created_at) WHERE tokens_in IS NOT NULL;

-- +goose Down
DROP INDEX session_messages_spent;
DROP TABLE provider_limits;
