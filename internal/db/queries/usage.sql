-- name: Spent :many
-- What each agent spent since a moment, by the provider and the model of the
-- session: turns, calls to the model and tokens. read has all that went in,
-- cached the part of it that came from the provider's cache.
SELECT s.agent_slug AS agent, s.provider_slug AS provider, s.model,
       count(DISTINCT m.turn_id)::bigint AS turns, count(*)::bigint AS calls,
       coalesce(sum(m.tokens_in), 0)::bigint AS read,
       coalesce(sum(m.tokens_cached), 0)::bigint AS cached,
       coalesce(sum(m.tokens_out), 0)::bigint AS written
FROM session_messages m JOIN agent_sessions s ON s.id = m.session_id
WHERE m.tokens_in IS NOT NULL AND m.created_at >= @since
GROUP BY s.agent_slug, s.provider_slug, s.model
ORDER BY read DESC, agent, provider, s.model;

-- name: ListLimits :many
SELECT * FROM provider_limits ORDER BY provider_slug, name;

-- name: SetLimit :exec
-- What a plan said of one of its limits. The part used isn't always told:
-- the one that was stays while the limit hasn't started over.
INSERT INTO provider_limits AS l (provider_slug, name, used, status, resets_at)
VALUES (@provider_slug, @name, sqlc.narg(used), @status, sqlc.narg(resets_at))
ON CONFLICT (provider_slug, name) DO UPDATE SET
    used = coalesce(excluded.used,
                    CASE WHEN abs(extract(epoch FROM excluded.resets_at - l.resets_at)) < 60 THEN l.used END),
    status = coalesce(nullif(excluded.status, ''), CASE WHEN abs(extract(epoch FROM excluded.resets_at - l.resets_at)) < 60 THEN l.status END, ''),
    resets_at = excluded.resets_at,
    seen_at = now();

-- name: DropOtherLimits :exec
-- The limits a plan no longer tells of, when it told all it has.
DELETE FROM provider_limits WHERE provider_slug = @provider_slug AND name <> ALL (@names::text[]);
