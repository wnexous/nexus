-- +goose Up

-- The event types Nexus creates are in English now. What points at the old
-- names moves to the new ones: subscriptions, the types of crons and
-- sentinels, the kinds of WhatsApp numbers, and the text of prompts, rules,
-- crons and engine instructions. Events that already happened keep the type
-- they had.

-- Each old type, whole or inside a text, becomes its new one.
-- +goose StatementBegin
CREATE FUNCTION nexus_english(s text) RETURNS text LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE
    r text[];
BEGIN
    FOREACH r SLICE 1 IN ARRAY ARRAY[
        ['whatsapp', 'nao-enviada', 'send_failed'], ['whatsapp', 'enviar', 'send'],
        ['whatsapp', 'mensagem', 'message'], ['whatsapp', 'enviada', 'sent'], ['whatsapp', 'leitura', 'read'],
        ['whatsapp', 'presenca', 'presence'], ['whatsapp', 'conversa', 'archive'], ['whatsapp', 'historico', 'history'],
        ['whatsapp', 'chamada', 'call'], ['whatsapp', 'conexao', 'connection'], ['whatsapp', 'etiqueta', 'label'],
        ['whatsapp', 'contato', 'contact'], ['whatsapp', 'perfil', 'profile'], ['whatsapp', 'grupo', 'group'],
        ['whatsapp', 'canal', 'channel'],
        ['instagram', 'nao-enviada', 'send_failed'], ['instagram', 'enviar', 'send'],
        ['browser', 'devolvido', 'returned'], ['browser', 'recusado', 'declined'], ['browser', 'sem_resposta', 'unanswered'],
        ['browser', 'caiu', 'crashed'], ['browser', 'ajuda', 'help'], ['browser', 'notificacao', 'notification'],
        ['browser', 'vigia', 'watch'],
        ['nexus\.agent', 'espera', 'waiting'], ['nexus\.agent', 'falha', 'failed'], ['nexus\.agent', 'aprovacao', 'approval'],
        ['task', 'nova', 'new'], ['task', 'mudou', 'changed'], ['task', 'nota', 'note'], ['task', 'feita', 'done'],
        ['ssh', 'resultado', 'result'],
        ['approval', 'aprovada', 'approved'], ['approval', 'negada', 'denied']
    ] LOOP
        s := regexp_replace(s, '(^|[^a-z0-9._-])(' || r[1] || '\.[a-z0-9_<>*-]+)\.' || r[2] || '(?![a-z0-9_-])',
            '\1\2.' || r[3], 'g');
    END LOOP;
    RETURN s;
END
$$;
-- +goose StatementEnd

DELETE FROM subscriptions s WHERE nexus_english(event_type) <> event_type AND EXISTS (
    SELECT 1 FROM subscriptions o WHERE o.agent_slug = s.agent_slug AND o.event_type = nexus_english(s.event_type));
UPDATE subscriptions SET event_type = nexus_english(event_type) WHERE nexus_english(event_type) <> event_type;

DELETE FROM sentinel_subscriptions s WHERE nexus_english(event_type) <> event_type AND EXISTS (
    SELECT 1 FROM sentinel_subscriptions o WHERE o.sentinel_slug = s.sentinel_slug AND o.event_type = nexus_english(s.event_type));
UPDATE sentinel_subscriptions SET event_type = nexus_english(event_type) WHERE nexus_english(event_type) <> event_type;

DELETE FROM webhook_subscriptions s WHERE nexus_english(event_type) <> event_type AND EXISTS (
    SELECT 1 FROM webhook_subscriptions o WHERE o.webhook_slug = s.webhook_slug AND o.event_type = nexus_english(s.event_type));
UPDATE webhook_subscriptions SET event_type = nexus_english(event_type) WHERE nexus_english(event_type) <> event_type;

UPDATE crons SET event_type = nexus_english(event_type) WHERE nexus_english(event_type) <> event_type;
UPDATE sentinels SET event_type = nexus_english(event_type) WHERE nexus_english(event_type) <> event_type;

UPDATE whatsapps SET kinds = ARRAY(
    SELECT substr(nexus_english('whatsapp.x.' || k), 12) FROM unnest(kinds) WITH ORDINALITY AS u(k, n) ORDER BY n);

UPDATE agents SET prompt = nexus_english(prompt), rules = nexus_english(rules)
    WHERE nexus_english(prompt) <> prompt OR nexus_english(rules) <> rules;
UPDATE crons SET description = nexus_english(description) WHERE nexus_english(description) <> description;
UPDATE engines SET instructions = nexus_english(instructions) WHERE nexus_english(instructions) <> instructions;
UPDATE settings SET value = nexus_english(value) WHERE key = 'agent_rules' AND nexus_english(value) <> value;

DROP FUNCTION nexus_english(text);

-- +goose Down
-- The old names are not brought back: the code of this version and before
-- it speaks of different types, and the text changed above can't be told
-- apart from text that was English already.
