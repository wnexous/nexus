-- +goose Up
-- More than one person uses Nexus. They are all the same: each sees and
-- does what the others do, and that includes letting someone else in.
ALTER TABLE users
    ADD COLUMN enabled      boolean NOT NULL DEFAULT true,  -- a user is turned off, not deleted: what it did keeps its name
    ADD COLUMN must_change  boolean NOT NULL DEFAULT false, -- its password was given by someone else: it chooses one before anything
    ADD COLUMN totp_secret  text NOT NULL DEFAULT '',       -- of its authenticator app; '': it logs in with the password alone
    ADD COLUMN totp_pending text NOT NULL DEFAULT '',       -- one being set up, until a code of it is given
    ADD COLUMN totp_step    bigint NOT NULL DEFAULT 0;      -- the time step of the last code taken: a code works once

-- Each attempt to log in that was checked, for people to see who tried. The
-- ones refused for being too many aren't kept.
CREATE TABLE logins (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at      timestamptz NOT NULL DEFAULT now(),
    email   text NOT NULL,                                  -- as it was typed
    user_id bigint REFERENCES users ON DELETE SET NULL,     -- whose email it is, if anyone's
    ok      boolean NOT NULL,
    why     text NOT NULL DEFAULT '' CHECK (why IN ('', 'password', 'code', 'off')), -- what was wrong
    ip      text NOT NULL,
    agent   text NOT NULL DEFAULT ''                        -- the browser's User-Agent
);
CREATE INDEX logins_user ON logins (user_id, at DESC) WHERE ok;

-- +goose Down
DROP TABLE logins;
ALTER TABLE users DROP COLUMN enabled, DROP COLUMN must_change, DROP COLUMN totp_secret, DROP COLUMN totp_pending,
    DROP COLUMN totp_step;
