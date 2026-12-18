-- +goose Up

-- Numbers are instances that already exist: Nexus no longer
-- creates them, and an instance is one number in Nexus.
ALTER TABLE whatsapps ADD CONSTRAINT whatsapps_instance UNIQUE (instance_id);

-- +goose Down
ALTER TABLE whatsapps DROP CONSTRAINT whatsapps_instance;
