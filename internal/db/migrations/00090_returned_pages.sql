-- +goose Up

-- Until 0.42.7 the event that gave a browser's tab back to an agent had the
-- page in it, with what the person had typed in its fields. The event stays,
-- with who gave it back, the note and what they did; the page goes. One that
-- isn't JSON is left as it is: it must not keep Nexus from starting.
-- +goose StatementBegin
DO $$
DECLARE
    e record;
BEGIN
    FOR e IN SELECT id, context FROM events
        WHERE event_type LIKE 'browser.%.returned' AND context LIKE '%"page"%'
    LOOP
        BEGIN
            -- jsonb has no \u0000, which a page may have.
            UPDATE events SET context = (replace(e.context, '\u0000', '\ufffd')::jsonb - 'page')::text
            WHERE id = e.id;
        EXCEPTION WHEN data_exception THEN
            RAISE NOTICE 'event % is not JSON', e.id;
        END;
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- What was in the pages is gone.
SELECT 1;
