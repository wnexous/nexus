-- +goose Up
-- Each profile has a language: Nexus shows a
-- person everything in the language of their profile, and an agent writes in
-- the language of its own. English, or Brazilian Portuguese for now.
ALTER TABLE profile_looks ADD COLUMN language text NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'pt-BR'));

CREATE OR REPLACE VIEW profiles AS
SELECT a.slug AS handle, 'agent'::text AS kind, a.name, coalesce(l.bio, '') AS bio, l.color, coalesce(l.mark, '') AS mark,
    coalesce(l.photo, '') AS photo, coalesce(l.language, 'en') AS language
FROM agents a LEFT JOIN profile_looks l ON l.handle = a.slug
UNION ALL
SELECT u.handle, 'person'::text, u.name, coalesce(l.bio, ''), l.color, coalesce(l.mark, ''), coalesce(l.photo, ''),
    coalesce(l.language, 'en')
FROM users u LEFT JOIN profile_looks l ON l.handle = u.handle;

-- The agents that exist go on writing as they did, in Portuguese, and the
-- people see Nexus in English; each changes it in their
-- profile. Profiles made from now on start in English.
INSERT INTO profile_looks (handle, language) SELECT slug, 'pt-BR' FROM agents
ON CONFLICT (handle) DO UPDATE SET language = 'pt-BR';

-- An agent writes in its own language now, which Nexus tells it, and no
-- longer in the language of who asked: the rule changes, in the default and
-- in every agent that still has it as it was.
UPDATE settings SET value = replace(value, 'in the language of who asked', 'in your language'), updated_at = now()
WHERE key = 'agent_rules' AND position('in the language of who asked' in value) > 0;
UPDATE agents SET rules = replace(rules, 'in the language of who asked', 'in your language')
WHERE position('in the language of who asked' in rules) > 0;

-- +goose Down
UPDATE settings SET value = replace(value, 'in your language', 'in the language of who asked') WHERE key = 'agent_rules';
UPDATE agents SET rules = replace(rules, 'in your language', 'in the language of who asked');
DROP VIEW profiles;
CREATE VIEW profiles AS
SELECT a.slug AS handle, 'agent'::text AS kind, a.name, coalesce(l.bio, '') AS bio, l.color, coalesce(l.mark, '') AS mark,
    coalesce(l.photo, '') AS photo
FROM agents a LEFT JOIN profile_looks l ON l.handle = a.slug
UNION ALL
SELECT u.handle, 'person'::text, u.name, coalesce(l.bio, ''), l.color, coalesce(l.mark, ''), coalesce(l.photo, '')
FROM users u LEFT JOIN profile_looks l ON l.handle = u.handle;
ALTER TABLE profile_looks DROP COLUMN language;
