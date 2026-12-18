-- +goose Up

-- A NanoID: 21 characters of 64, from secure random bytes. A UUID has 16, but
-- its byte 6 is partly fixed and is skipped (in byte 8, the fixed bits are the
-- two that don't count).
-- +goose StatementBegin
CREATE FUNCTION nanoid() RETURNS text LANGUAGE sql VOLATILE AS $$
    SELECT string_agg(substr('0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_-',
                             (get_byte(bytes, i) & 63) + 1, 1), '')
    FROM (SELECT uuid_send(gen_random_uuid()) || uuid_send(gen_random_uuid()) AS bytes) AS random,
         generate_series(0, 21) AS i
    WHERE i <> 6
$$;
-- +goose StatementEnd

-- Events get a NanoID, since agents took gaps in the numbers for lost events.
-- The old number becomes seq, which is only the order.
ALTER TABLE events DROP CONSTRAINT events_pkey;
ALTER TABLE events RENAME COLUMN id TO seq;
ALTER TABLE events ADD CONSTRAINT events_seq_key UNIQUE (seq);
ALTER TABLE events ADD COLUMN id text NOT NULL DEFAULT nanoid();
ALTER TABLE events ADD PRIMARY KEY (id);

-- The trigger's function is replaced with itself: connections that had used it
-- still expect the id's old type.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION notify_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('events', NEW.id::text);
    RETURN NULL;
END $$;
-- +goose StatementEnd

ALTER TABLE events RENAME COLUMN parent_ids TO parent_seqs;
ALTER TABLE events ADD COLUMN parent_ids text[] NOT NULL DEFAULT '{}';
UPDATE events e SET parent_ids = ARRAY(
    SELECT p.id FROM unnest(e.parent_seqs) WITH ORDINALITY AS parent (seq, n)
    JOIN events p ON p.seq = parent.seq
    ORDER BY n
) WHERE parent_seqs <> '{}';
ALTER TABLE events DROP COLUMN parent_seqs;

-- Open sessions go on: only the type of the id changes in their tools.
UPDATE agent_sessions SET tools = replace(tools, '"event_id":{"type":"integer"}', '"event_id":{"type":"string"}')
WHERE closed_at IS NULL;

-- +goose Down
UPDATE agent_sessions SET tools = replace(tools, '"event_id":{"type":"string"}', '"event_id":{"type":"integer"}')
WHERE closed_at IS NULL;

ALTER TABLE events RENAME COLUMN parent_ids TO parent_nanoids;
ALTER TABLE events ADD COLUMN parent_ids bigint[] NOT NULL DEFAULT '{}';
UPDATE events e SET parent_ids = ARRAY(
    SELECT p.seq FROM unnest(e.parent_nanoids) WITH ORDINALITY AS parent (id, n)
    JOIN events p ON p.id = parent.id
    ORDER BY n
) WHERE parent_nanoids <> '{}';
ALTER TABLE events DROP COLUMN parent_nanoids;

ALTER TABLE events DROP CONSTRAINT events_pkey;
ALTER TABLE events DROP COLUMN id;
ALTER TABLE events DROP CONSTRAINT events_seq_key;
ALTER TABLE events RENAME COLUMN seq TO id;
ALTER TABLE events ADD PRIMARY KEY (id);
DROP FUNCTION nanoid;

-- The trigger's function is replaced with itself: connections that had used it
-- still expect the id's old type.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION notify_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('events', NEW.id::text);
    RETURN NULL;
END $$;
-- +goose StatementEnd
