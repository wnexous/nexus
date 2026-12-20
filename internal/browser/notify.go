package browser

import (
	"context"
	"encoding/json"
	"log"
	"net/url"
	"time"

	"nexus/internal/browser/cdp"
	"nexus/internal/db"
)

// A browser with notifications on lets its sites show them, and each one
// becomes an event browser.<browser>.notification, which wakes whoever
// listens. Chrome tells Nexus itself of the ones a site's service worker
// shows, as a push that came with no tab of the site open; of the ones a
// page shows while it is open Chrome tells nobody, so a few lines in the page
// tell Nexus as they show. A browser with them off has neither.

const (
	noticeBinding = "__nexusNotice" // what the page's lines call to tell
	noticeKind    = "notification"  // in the type of its events
	maxNotices    = 60              // events of a browser's notifications in an hour
)

// noticeScript runs in each page's own world before the page's scripts: it
// takes the binding away from the page, and makes Notification tell, when
// the site may show one, what it shows. The page gets the same Notification
// it had, made by the one it had.
const noticeScript = `(() => {
	const tell = globalThis.` + noticeBinding + `;
	if (typeof tell !== "function") return;
	try { delete globalThis.` + noticeBinding + `; } catch {}
	const Original = globalThis.Notification;
	if (typeof Original !== "function") return;
	const text = (v) => (v === undefined || v === null ? "" : String(v));
	const Notification = function Notification(title, options) {
		if (!new.target) return Original(title, options);
		const shown = Reflect.construct(Original, [title, options], new.target);
		if (Original.permission === "granted") {
			try { tell(JSON.stringify({ title: text(title), body: text(options && options.body), tag: text(options && options.tag) })); } catch {}
		}
		return shown;
	};
	Object.setPrototypeOf(Notification, Original);
	Notification.prototype = Original.prototype;
	globalThis.Notification = Notification;
})()`

// hearNotices makes a tab tell of the notifications its sites show, in a
// browser that has them on.
func (b *Browser) hearNotices(ctx context.Context, t *Tab) {
	b.mu.Lock()
	on := b.notifications
	b.mu.Unlock()
	if !on {
		return
	}
	b.call(ctx, t.session, "Runtime.enable", nil, nil)
	b.call(ctx, t.session, "Runtime.addBinding", map[string]string{"name": noticeBinding}, nil)
	b.call(ctx, t.session, "Page.addScriptToEvaluateOnNewDocument", map[string]string{"source": noticeScript}, nil)
	b.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": noticeScript}, nil) // the page that is there
	// Chrome keeps what service workers show for three days once asked to,
	// even while Nexus is away, and tells all of it when it is observed.
	b.call(ctx, t.session, "BackgroundService.setRecording", map[string]any{"shouldRecord": true, "service": "notifications"}, nil)
	b.call(ctx, t.session, "BackgroundService.startObserving", map[string]string{"service": "notifications"}, nil)
}

// shown takes what a page told of a notification it showed.
func (b *Browser) shown(e cdp.Event, payload string) {
	var said struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		Tag   string `json:"tag"`
	}
	if json.Unmarshal([]byte(payload), &said) != nil {
		return
	}
	b.mu.Lock()
	t := b.bySession(e.Session)
	if t == nil {
		b.mu.Unlock()
		return
	}
	at := t.url
	b.mu.Unlock()
	b.notice(map[string]any{"from": "page", "site": site(at), "url": short(at, 300), "title": short(said.Title, 300), "body": short(said.Body, 2000), "tag": short(said.Tag, 200)})
}

// pushed takes what Chrome told of a service worker's notification.
func (b *Browser) pushed(e cdp.Event) {
	var p struct {
		Event struct {
			Timestamp float64 `json:"timestamp"`
			Origin    string  `json:"origin"`
			EventName string  `json:"eventName"`
			Instance  string  `json:"instanceId"`
			Metadata  []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			} `json:"eventMetadata"`
		} `json:"backgroundServiceEvent"`
	}
	if json.Unmarshal(e.Params, &p) != nil || p.Event.EventName != "Notification displayed" {
		return
	}
	// Every tab observes, and Chrome tells each of them, and tells again
	// what it kept: one event for each.
	b.mu.Lock()
	if p.Event.Timestamp <= b.notifiedAt {
		b.mu.Unlock()
		return
	}
	b.notifiedAt = p.Event.Timestamp
	b.mu.Unlock()
	if err := b.m.q.SetBrowserNotified(context.Background(), db.SetBrowserNotifiedParams{Slug: b.slug, NotifiedAt: p.Event.Timestamp}); err != nil {
		log.Printf("browser %s: notifications: %v", b.slug, err)
	}
	meta := map[string]string{}
	for _, m := range p.Event.Metadata {
		meta[m.Key] = m.Value
	}
	host := p.Event.Origin
	if u, err := url.Parse(p.Event.Origin); err == nil && u.Host != "" {
		host = site(p.Event.Origin)
	}
	b.notice(map[string]any{"from": "service worker", "site": host, "url": short(p.Event.Origin, 300), "title": short(meta["Title"], 300), "body": short(meta["Body"], 2000), "tag": short(p.Event.Instance, 200)})
}

// notice makes an event of a notification, unless the browser made too many
// in the last hour.
func (b *Browser) notice(told map[string]any) {
	hour := time.Now().Add(-time.Hour)
	b.mu.Lock()
	recent := b.noticed[:0]
	for _, when := range b.noticed {
		if when.After(hour) {
			recent = append(recent, when)
		}
	}
	over := len(recent) >= maxNotices
	if !over {
		recent = append(recent, time.Now())
	}
	b.noticed = recent
	b.mu.Unlock()
	if over {
		log.Printf("browser %s: more than %d notifications in an hour: the rest is left out until the hour passes", b.slug, maxNotices)
		return
	}
	told["browser"] = b.slug
	raw, _ := json.Marshal(told)
	_, err := b.m.q.CreateEvent(context.Background(), db.CreateEventParams{
		EventType: "browser." + b.slug + "." + noticeKind, Context: string(raw), Source: "browser:" + b.slug,
	})
	if err != nil {
		log.Printf("browser %s: a notification's event: %v", b.slug, err)
	}
}
