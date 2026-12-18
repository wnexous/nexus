-- +goose Up
-- A profile may show a photo instead of its mark: the path of an image in
-- the files, which Nexus made square and small. '' is none.
ALTER TABLE profile_looks ADD COLUMN photo text NOT NULL DEFAULT '';

CREATE OR REPLACE VIEW profiles AS
SELECT a.slug AS handle, 'agent'::text AS kind, a.name, coalesce(l.bio, '') AS bio, l.color, coalesce(l.mark, '') AS mark,
    coalesce(l.photo, '') AS photo
FROM agents a LEFT JOIN profile_looks l ON l.handle = a.slug
UNION ALL
SELECT u.handle, 'person'::text, u.name, coalesce(l.bio, ''), l.color, coalesce(l.mark, ''), coalesce(l.photo, '')
FROM users u LEFT JOIN profile_looks l ON l.handle = u.handle;

-- +goose Down
DROP VIEW profiles;
CREATE VIEW profiles AS
SELECT a.slug AS handle, 'agent'::text AS kind, a.name, coalesce(l.bio, '') AS bio, l.color, coalesce(l.mark, '') AS mark
FROM agents a LEFT JOIN profile_looks l ON l.handle = a.slug
UNION ALL
SELECT u.handle, 'person'::text, u.name, coalesce(l.bio, ''), l.color, coalesce(l.mark, '')
FROM users u LEFT JOIN profile_looks l ON l.handle = u.handle;
ALTER TABLE profile_looks DROP COLUMN photo;
