-- +goose Up

-- Notifications on people's devices, by Web Push. Nexus signs what it sends
-- with a key of its own, made the first time; seen is the event
-- up to which it has told of all, so that a restart loses none.
CREATE TABLE push_state (
    one         boolean PRIMARY KEY DEFAULT true CHECK (one),
    private_key bytea NOT NULL,
    seen        bigint NOT NULL
);

-- A device that wants them: the address that its browser's maker gave it, and
-- the keys by which only it reads what is sent. It is of a login: when that
-- ends, by the person or by time, the device is told nothing more.
CREATE TABLE push_devices (
    endpoint   text PRIMARY KEY,
    session    bytea NOT NULL REFERENCES user_sessions (token_hash) ON DELETE CASCADE,
    p256dh     bytea NOT NULL,
    auth       bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX push_devices_session ON push_devices (session);

-- +goose Down
DROP TABLE push_devices, push_state;
