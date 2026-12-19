-- +goose Up

-- An Instagram account's kinds are the fields of Meta's webhooks, as Meta
-- names them: its events are instagram.<slug>.<field>.
UPDATE instagrams SET kinds = array_replace(array_replace(kinds, 'message', 'messages'), 'comment', 'comments');

-- +goose Down
UPDATE instagrams SET kinds = array_remove(array_remove(array_remove(array_remove(array_remove(array_remove(
    array_remove(array_remove(array_remove(array_remove(
    array_replace(array_replace(kinds, 'messages', 'message'), 'comments', 'comment'),
    'live_comments'), 'mentions'), 'message_edit'), 'message_reactions'), 'messaging_handover'),
    'messaging_postbacks'), 'messaging_referral'), 'messaging_seen'), 'standby'), 'story_insights');
