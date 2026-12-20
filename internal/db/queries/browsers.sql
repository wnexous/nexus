-- name: ListBrowsers :many
SELECT b.*,
    (SELECT coalesce(array_agg(agent_slug ORDER BY agent_slug), '{}')
     FROM browser_agents a WHERE a.browser_slug = b.slug)::text[] AS agents
FROM browsers b ORDER BY slug;

-- name: GetBrowser :one
SELECT * FROM browsers WHERE slug = @slug;

-- name: CreateBrowser :exec
INSERT INTO browsers (slug, name, description, all_agents, idle_minutes, keep_open, notifications)
VALUES (@slug, @name, @description, @all_agents, @idle_minutes, @keep_open, @notifications);

-- name: UpdateBrowser :execrows
UPDATE browsers
SET name = @name, description = @description, enabled = @enabled, all_agents = @all_agents,
    idle_minutes = @idle_minutes, keep_open = @keep_open, notifications = @notifications, updated_at = now()
WHERE slug = @slug;

-- name: SetBrowserTabs :exec
-- The URLs that are open, to open them again when it next starts.
UPDATE browsers SET tabs = @tabs WHERE slug = @slug;

-- name: SetBrowserNotified :exec
-- The time of the last notification of a service worker that became an event.
UPDATE browsers SET notified_at = greatest(notified_at, @notified_at) WHERE slug = @slug;

-- name: DeleteBrowser :execrows
DELETE FROM browsers WHERE slug = @slug;

-- name: RemoveOtherBrowserAgents :exec
DELETE FROM browser_agents
WHERE browser_slug = @slug AND agent_slug <> ALL (coalesce(@agents::text[], '{}')); -- a nil slice is null

-- name: AddBrowserAgents :exec
INSERT INTO browser_agents (browser_slug, agent_slug)
SELECT @slug, unnest(@agents::text[])
ON CONFLICT DO NOTHING;

-- name: AgentBrowsers :many
-- The browsers an agent may use now.
SELECT b.* FROM browsers b
WHERE b.enabled AND (b.all_agents OR EXISTS (
    SELECT 1 FROM browser_agents a WHERE a.browser_slug = b.slug AND a.agent_slug = @agent))
ORDER BY b.slug;

-- name: AddBrowserAction :exec
INSERT INTO browser_actions (browser_slug, actor, kind, url, detail)
VALUES (@browser, @actor, @kind, @url, @detail);

-- name: BrowserActions :many
-- The newest first; before is the id to go on from, 0 for the newest.
SELECT * FROM browser_actions
WHERE browser_slug = @browser AND (@before::bigint = 0 OR id < @before)
ORDER BY id DESC LIMIT @max_actions;

-- name: DeleteOldBrowserActions :exec
DELETE FROM browser_actions WHERE at < now() - interval '30 days';

-- name: OpenBrowserRequest :one
-- The request that waits for a person in a browser, if there is one.
SELECT * FROM browser_requests WHERE browser_slug = @browser AND status = 'open';

-- name: ListBrowserRequests :many
SELECT * FROM browser_requests
WHERE (@status::text = '' OR status = @status)
ORDER BY created_at DESC LIMIT 100;

-- name: CreateBrowserRequest :one
INSERT INTO browser_requests (browser_slug, agent_slug, reason, parent_ids)
VALUES (@browser, @agent, @reason, coalesce(@parent_ids::text[], '{}'))
RETURNING *;

-- name: CloseBrowserRequest :one
-- Only an open one closes: two answers at once are one.
UPDATE browser_requests SET status = @status, note = @note, closed_at = now()
WHERE id = @id AND status = 'open'
RETURNING *;

-- name: ExpireBrowserRequests :many
-- The requests nobody answered in a day.
UPDATE browser_requests SET status = 'expired', closed_at = now()
WHERE status = 'open' AND created_at < now() - interval '24 hours'
RETURNING *;

-- name: KeptOpenBrowsers :many
-- The browsers that stay open.
SELECT * FROM browsers WHERE enabled AND keep_open ORDER BY slug;

-- name: ListBrowserWatchers :many
SELECT * FROM browser_watchers ORDER BY browser_slug, slug;

-- name: BrowserWatchers :many
-- The watchers of a browser that are on.
SELECT * FROM browser_watchers WHERE browser_slug = @browser AND enabled ORDER BY slug;

-- name: CreateBrowserWatcher :exec
INSERT INTO browser_watchers (browser_slug, slug, name, url, script, agents, only_changes, max_per_hour)
VALUES (@browser, @slug, @name, @url, @script, coalesce(@agents::text[], '{}'), @only_changes, @max_per_hour);

-- name: UpdateBrowserWatcher :execrows
-- A script or a page that changes starts over: what it last told is forgotten.
UPDATE browser_watchers w
SET name = @name, url = @url, script = @script, agents = coalesce(@agents::text[], '{}'), only_changes = @only_changes,
    max_per_hour = @max_per_hour, enabled = @enabled, updated_at = now(), last_error = '',
    last_payload = CASE WHEN w.script = @script AND w.url = @url THEN w.last_payload END
WHERE browser_slug = @browser AND slug = @slug;

-- name: DeleteBrowserWatcher :execrows
DELETE FROM browser_watchers WHERE browser_slug = @browser AND slug = @slug;

-- name: BrowserWatcherTold :exec
-- What a watcher told, whether it became an event or not.
UPDATE browser_watchers
SET last_payload = @payload, last_error = '',
    last_event_at = CASE WHEN @emitted::boolean THEN now() ELSE last_event_at END
WHERE browser_slug = @browser AND slug = @slug;

-- name: BrowserWatcherFailed :exec
UPDATE browser_watchers SET last_error = @error WHERE browser_slug = @browser AND slug = @slug;

-- name: AddBrowserMemory :exec
-- What a browser uses now, or the whole container with slug ''.
INSERT INTO browser_memory (at, slug, memory) VALUES (@at, @slug, @memory) ON CONFLICT DO NOTHING;

-- name: BrowserMemorySince :many
-- The oldest first.
SELECT at, slug, memory FROM browser_memory WHERE at >= @since ORDER BY at;

-- name: DeleteOldBrowserMemory :exec
DELETE FROM browser_memory WHERE at < now() - interval '7 days';

-- name: RenameBrowser :execrows
-- Its agents, watchers, requests and actions follow by the foreign keys.
UPDATE browsers SET slug = @new::text, updated_at = now() WHERE slug = @old::text;

-- name: RenameBrowserMemory :exec
UPDATE browser_memory SET slug = @new::text WHERE slug = @old::text;

-- name: RenameBrowserSubscriptions :exec
-- What listens to browser.<old>.<something> listens to browser.<new>.<something>.
UPDATE subscriptions s SET event_type = 'browser.' || @new::text || substr(s.event_type, 9 + length(@old::text))
WHERE starts_with(s.event_type, 'browser.' || @old::text || '.') AND NOT EXISTS (
    SELECT 1 FROM subscriptions o WHERE o.agent_slug = s.agent_slug
    AND o.event_type = 'browser.' || @new::text || substr(s.event_type, 9 + length(@old::text)));

-- name: RenameBrowserSentinelSubscriptions :exec
UPDATE sentinel_subscriptions s SET event_type = 'browser.' || @new::text || substr(s.event_type, 9 + length(@old::text))
WHERE starts_with(s.event_type, 'browser.' || @old::text || '.') AND NOT EXISTS (
    SELECT 1 FROM sentinel_subscriptions o WHERE o.sentinel_slug = s.sentinel_slug
    AND o.event_type = 'browser.' || @new::text || substr(s.event_type, 9 + length(@old::text)));

-- name: RenameBrowserWebhookSubscriptions :exec
UPDATE webhook_subscriptions s SET event_type = 'browser.' || @new::text || substr(s.event_type, 9 + length(@old::text))
WHERE starts_with(s.event_type, 'browser.' || @old::text || '.') AND NOT EXISTS (
    SELECT 1 FROM webhook_subscriptions o WHERE o.webhook_slug = s.webhook_slug
    AND o.event_type = 'browser.' || @new::text || substr(s.event_type, 9 + length(@old::text)));

-- name: RenameBrowserPlace :exec
-- Where the map put it.
UPDATE map_places SET item = 'browser:' || @new::text WHERE item = 'browser:' || @old::text
    AND NOT EXISTS (SELECT 1 FROM map_places WHERE item = 'browser:' || @new::text);
