-- +goose Up

-- An agent that serves customers, who are strangers: whatever they talk it
-- into, it reaches only the memories plugged into it, to read, and the
-- conversations it is in. See internal/agent/service.go.
ALTER TABLE agents ADD COLUMN service boolean NOT NULL DEFAULT false;

-- Where an agent works its engine runs commands: not one that serves.
ALTER TABLE agents ADD CONSTRAINT agents_service_nowhere CHECK (NOT service OR environment_slug IS NULL);

-- +goose Down
ALTER TABLE agents DROP CONSTRAINT agents_service_nowhere;
ALTER TABLE agents DROP COLUMN service;
