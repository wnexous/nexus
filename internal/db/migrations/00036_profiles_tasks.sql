-- +goose Up
-- Everyone has a profile: each person and each agent, under a handle. An
-- agent's handle is its slug. A person's is made from the first name, and
-- never one an agent or another person has.
ALTER TABLE users ADD COLUMN handle text UNIQUE;

-- +goose StatementBegin
CREATE FUNCTION person_handle(name text, id bigint) RETURNS text LANGUAGE plpgsql AS $$
DECLARE
    h text := trim(both '-' from regexp_replace(lower(translate(split_part(trim(name), ' ', 1),
        'áàâãäéèêëíìîïóòôõöúùûüçñÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑ', 'aaaaaeeeeiiiiooooouuuucnaaaaaeeeeiiiiooooouuuucn')),
        '[^a-z0-9]+', '-', 'g'));
BEGIN
    IF h = '' THEN
        h := 'pessoa';
    END IF;
    IF EXISTS (SELECT FROM agents WHERE slug = h) OR EXISTS (SELECT FROM users u WHERE u.handle = h AND u.id <> person_handle.id) THEN
        h := h || '-' || id;
    END IF;
    RETURN h;
END $$;

CREATE FUNCTION set_person_handle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.handle IS NULL THEN
        NEW.handle := person_handle(NEW.name, NEW.id);
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER users_handle BEFORE INSERT ON users FOR EACH ROW EXECUTE FUNCTION set_person_handle();
UPDATE users SET handle = person_handle(name, id);
ALTER TABLE users ALTER COLUMN handle SET NOT NULL;

-- What a profile's owner chose for it. A profile without a row here is as
-- Nexus makes it: its mark and its colour come from its handle.
CREATE TABLE profile_looks (
    handle     text PRIMARY KEY,
    bio        text NOT NULL DEFAULT '',                   -- who it is, in a line or two
    color      integer CHECK (color BETWEEN 0 AND 7),      -- of its mark; null: by its handle
    mark       text NOT NULL DEFAULT '',                   -- what its mark is drawn from; '': its handle
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE VIEW profiles AS
SELECT a.slug AS handle, 'agent'::text AS kind, a.name, coalesce(l.bio, '') AS bio, l.color, coalesce(l.mark, '') AS mark
FROM agents a LEFT JOIN profile_looks l ON l.handle = a.slug
UNION ALL
SELECT u.handle, 'person'::text, u.name, coalesce(l.bio, ''), l.color, coalesce(l.mark, '')
FROM users u LEFT JOIN profile_looks l ON l.handle = u.handle;

-- Tasks: work that someone asked of a profile, a person's or an agent's.
CREATE TABLE tasks (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title       text NOT NULL CHECK (title <> ''),
    body        text NOT NULL DEFAULT '',     -- what is wanted, and how to know it is done
    status      text NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'doing', 'waiting', 'done')),
    waiting_for text NOT NULL DEFAULT '',     -- who or what, while it waits
    owner       text NOT NULL,                -- the handle of who does it
    requester   text NOT NULL,                -- the handle of who asked
    result      text NOT NULL DEFAULT '',     -- what came of it
    position    double precision NOT NULL DEFAULT 0,  -- its place in its column: the lowest first
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    done_at     timestamptz
);

CREATE INDEX tasks_owner ON tasks (owner) WHERE status <> 'done';

-- What was said about a task, and by whom.
CREATE TABLE task_notes (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id    bigint NOT NULL REFERENCES tasks ON DELETE CASCADE,
    author     text NOT NULL,   -- a handle
    text       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX task_notes_task ON task_notes (task_id, id);

-- Pages follow tasks on the "tasks" channel.
-- +goose StatementBegin
CREATE FUNCTION notify_task() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('tasks', coalesce(NEW.id, OLD.id)::text);
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER tasks_notify AFTER INSERT OR UPDATE OR DELETE ON tasks
    FOR EACH ROW EXECUTE FUNCTION notify_task();

-- +goose Down
DROP TABLE task_notes;
DROP TABLE tasks;
DROP FUNCTION notify_task;
DROP VIEW profiles;
DROP TABLE profile_looks;
DROP TRIGGER users_handle ON users;
DROP FUNCTION set_person_handle;
DROP FUNCTION person_handle;
ALTER TABLE users DROP COLUMN handle;
