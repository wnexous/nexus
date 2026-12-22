-- name: StartPush :exec
-- Keeps the key of this Nexus the first time, and from which event on people
-- are told. After that it changes nothing.
INSERT INTO push_state (private_key, seen) VALUES (@private_key, (SELECT coalesce(max(seq), 0) FROM events))
ON CONFLICT DO NOTHING;

-- name: PushState :one
SELECT private_key, seen FROM push_state;

-- name: SetPushSeen :exec
UPDATE push_state SET seen = @seen WHERE seen < @seen;

-- name: EventsToPush :many
-- What may be worth a notification, since the last event looked at: what an
-- agent said that no agent, number or account gets, which is for people,
-- what Nexus tells of its agents, and what is said in questions. Not what is old: after a long stop, people
-- have read it already.
SELECT * FROM event_feed
WHERE seq > @seen AND created_at > now() - interval '1 hour'
  AND ((source LIKE 'agent:%' AND deliveries = '{}') OR (source = 'nexus' AND event_type LIKE 'nexus.agent.%')
       OR event_type LIKE 'question.%')
ORDER BY seq LIMIT 50;

-- name: SettledEvent :one
-- The last event before which no other can still show up: one that is being
-- created has its place in the order already, and is seen after later ones.
SELECT coalesce(max(seq), 0)::bigint FROM events WHERE created_at < now() - interval '10 seconds';

-- name: WhoAsked :many
-- The people whose events of a type an event came from.
SELECT DISTINCT person FROM events WHERE id = ANY(@parents::text[]) AND event_type = @event_type AND person <> '';

-- name: SavePushDevice :exec
INSERT INTO push_devices (endpoint, session, p256dh, auth) VALUES (@endpoint, @session, @p256dh, @auth)
ON CONFLICT (endpoint) DO UPDATE SET session = excluded.session, p256dh = excluded.p256dh, auth = excluded.auth;

-- name: PushDevices :many
-- The devices of some people, or of all if none is named, that are logged in.
SELECT d.endpoint, d.p256dh, d.auth, u.handle FROM push_devices d
JOIN user_sessions s ON s.token_hash = d.session AND s.expires_at > now()
JOIN users u ON u.id = s.user_id AND u.enabled
WHERE coalesce(cardinality(@people::text[]), 0) = 0 OR u.handle = ANY(@people::text[]);

-- name: PushDevice :one
SELECT endpoint, p256dh, auth FROM push_devices WHERE endpoint = @endpoint AND session = @session;

-- name: ForgetPushDevice :exec
-- The person turned it off on it.
DELETE FROM push_devices WHERE endpoint = @endpoint AND session = @session;

-- name: DropPushDevice :exec
-- Its browser's maker says it is gone.
DELETE FROM push_devices WHERE endpoint = @endpoint;
