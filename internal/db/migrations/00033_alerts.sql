-- +goose Up
-- Where Nexus tells a person, by itself and through no agent, that an agent
-- waits for its provider, passed its mark of calls, failed or stopped:
-- "<whatsapp slug>:<number>", or "" for nowhere.
INSERT INTO settings (key, value) VALUES ('alerts_whatsapp', '');

-- +goose Down
DELETE FROM settings WHERE key = 'alerts_whatsapp';
