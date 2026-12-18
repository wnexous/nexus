-- +goose Up
-- A few things an agent asks of the API wait for a person's tap: a new API
-- token, another agent's rules, a sentinel that reads secrets. The call is
-- kept as the agent wrote it, and runs as that if a person approves.
CREATE TABLE approvals (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agent_slug  text NOT NULL REFERENCES agents(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    what        text NOT NULL CHECK (what <> ''),          -- for a person, in a sentence
    method      text NOT NULL,
    path        text NOT NULL,
    body        text NOT NULL DEFAULT '',                  -- the JSON it sends
    status      text NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'approved', 'denied')),
    decided_by  text NOT NULL DEFAULT '',                  -- a person's handle
    decided_at  timestamptz,
    note        text NOT NULL DEFAULT '',                  -- why not, if the person said
    answer_code integer,                                   -- what the call answered, once it ran
    answer      text,                                      -- until who asked reads it
    created_at  timestamptz NOT NULL DEFAULT now()
);
-- The same call asked twice waits once.
CREATE UNIQUE INDEX approvals_waiting ON approvals (agent_slug, method, path, md5(body)) WHERE status = 'waiting';

-- +goose StatementBegin
CREATE FUNCTION notify_approval() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('approvals', coalesce(NEW.id, OLD.id)::text);
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER approvals_notify AFTER INSERT OR UPDATE OR DELETE ON approvals
    FOR EACH ROW EXECUTE FUNCTION notify_approval();

-- +goose Down
DROP TABLE approvals;
DROP FUNCTION notify_approval;
