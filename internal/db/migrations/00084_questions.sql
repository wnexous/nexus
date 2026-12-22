-- +goose Up

-- Questions: what someone needs of someone else to go on, a doubt, a choice
-- or an approval, each with a conversation of its own. Between two profiles,
-- people's or agents', whoever opens it.
CREATE TABLE questions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title       text NOT NULL CHECK (title <> ''),
    asker       text NOT NULL,                        -- the handle of who opened it
    asked       text NOT NULL CHECK (asked <> asker), -- the handle of who is asked
    status      text NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'resolved', 'cancelled')),
    waiting_for text NOT NULL DEFAULT '',             -- the handle of who speaks next, while it waits
    task_id     bigint REFERENCES tasks ON DELETE SET NULL,
    parent_ids  text[] NOT NULL DEFAULT '{}',         -- the events of the turn that opened it, which its answers follow from
    closed_by   text NOT NULL DEFAULT '',             -- a handle
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    closed_at   timestamptz
);

CREATE INDEX questions_open ON questions (waiting_for) WHERE status = 'waiting';
CREATE INDEX questions_task ON questions (task_id);

-- What was said in a question, its first text included.
CREATE TABLE question_messages (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    question_id bigint NOT NULL REFERENCES questions ON DELETE CASCADE,
    author      text NOT NULL,                -- a handle
    text        text NOT NULL DEFAULT '',
    files       jsonb NOT NULL DEFAULT '[]',  -- as a chat's message names them: file, name, file_type, ...
    options     text[] NOT NULL DEFAULT '{}', -- answers ready to be chosen
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX question_messages_question ON question_messages (question_id, id);

-- Pages follow questions on the "questions" channel.
-- +goose StatementBegin
CREATE FUNCTION notify_question() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('questions', coalesce(NEW.id, OLD.id)::text);
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER questions_notify AFTER INSERT OR UPDATE OR DELETE ON questions
    FOR EACH ROW EXECUTE FUNCTION notify_question();

-- +goose Down
DROP TABLE question_messages;
DROP TABLE questions;
DROP FUNCTION notify_question;
