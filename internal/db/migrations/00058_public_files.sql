-- +goose Up

-- Files of Arquivos made public: anyone with the link opens
-- them, without logging in, until someone stops sharing. Memory is never
-- public: the folders agents/, shared/ and cards/ are refused.
CREATE TABLE public_files (
    token      text PRIMARY KEY CHECK (length(token) >= 20), -- in the link, random
    path       text NOT NULL UNIQUE,
    made_by    text NOT NULL, -- the agent, or the person's handle
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Memory and Arquivos apart: the rules say what goes where, in the default
-- and in every agent that still has the line as it was.
-- +goose StatementBegin
DO $$
DECLARE
    old text := E'- Keep what must last in files, with the fs tools. shared/ is for everyone: put there what helps the\n'
             || E'  others. agents/<your slug>/ is for your own notes. You can read, write and delete any file, anywhere.\n';
    new text := E'- Keep what must last in files, with the fs tools. Your folder, agents/<your slug>/, is your memory, and\n'
             || E'  shared/ is the memory of all agents: put there what helps the others. What you make to deliver or\n'
             || E'  share, like images, reports and documents, goes in Arquivos: any folder outside agents/, shared/ and\n'
             || E'  cards/, like files/<subject>/. A file there can be made public, with a link anyone opens without\n'
             || E'  logging in: POST /api/public. You can read, write and delete any file, anywhere.\n';
BEGIN
    UPDATE settings SET value = replace(value, old, new), updated_at = now() WHERE key = 'agent_rules' AND position(old in value) > 0;
    UPDATE agents SET rules = replace(rules, old, new) WHERE position(old in rules) > 0;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
    old text := E'- Keep what must last in files, with the fs tools. shared/ is for everyone: put there what helps the\n'
             || E'  others. agents/<your slug>/ is for your own notes. You can read, write and delete any file, anywhere.\n';
    new text := E'- Keep what must last in files, with the fs tools. Your folder, agents/<your slug>/, is your memory, and\n'
             || E'  shared/ is the memory of all agents: put there what helps the others. What you make to deliver or\n'
             || E'  share, like images, reports and documents, goes in Arquivos: any folder outside agents/, shared/ and\n'
             || E'  cards/, like files/<subject>/. A file there can be made public, with a link anyone opens without\n'
             || E'  logging in: POST /api/public. You can read, write and delete any file, anywhere.\n';
BEGIN
    UPDATE settings SET value = replace(value, new, old) WHERE key = 'agent_rules';
    UPDATE agents SET rules = replace(rules, new, old);
END $$;
-- +goose StatementEnd
DROP TABLE public_files;
