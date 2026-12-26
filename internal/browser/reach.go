package browser

import (
	"context"
	"time"
)

// listen makes something to ask later whether what is done next reached the
// page: it sees the event come in, or the page become one that a person has
// just used, which is all that is told of what happens in a frame of it.
// Nothing of it is left where the page can see.
const listen = `(() => {
	const used = () => navigator.userActivation.isActive
	const told = {seen: false, before: used()}
	const see = (e) => { if (e.isTrusted) told.seen = true }
	const types = ['pointerdown', 'mousedown', 'keydown']
	for (const type of types) window.addEventListener(type, see, {capture: true, passive: true})
	const reached = () => told.seen || told.before || used()
	told.ask = async () => {
		for (let i = 0; i < 10 && !reached(); i++) await new Promise((done) => setTimeout(done, 50))
		for (const type of types) window.removeEventListener(type, see, {capture: true})
		return reached()
	}
	return told
})()`

// lost is told when Chrome took a click or a key and the page got nothing.
const lost = Mistake("the page didn't get it: something of Chrome's own, which the picture doesn't show, is probably over the page. Open the address in a new tab, and close this one.")

// reaching does a press of the mouse or of a key, and makes sure the page
// got it: Chrome drops what is done while a window of its own is over the
// page, and says nothing. When it can't be told, as when the page left, or
// was used just before, it is taken as done.
func (b *Browser) reaching(ctx context.Context, t *Tab, press func() error) error {
	var told struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	err := b.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": listen}, &told)
	if perr := press(); perr != nil || err != nil || told.Result.ObjectID == "" {
		return perr
	}
	var reached struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	ask, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = b.call(ask, t.session, "Runtime.callFunctionOn", map[string]any{"objectId": told.Result.ObjectID,
		"functionDeclaration": "function() { return this.ask() }", "awaitPromise": true, "returnByValue": true}, &reached)
	if err == nil && reached.Result.Value == false {
		return lost
	}
	return nil
}

// noApps runs in each page: an address that isn't of the web, as tiktok://,
// is of an app, which there is none of here. Chrome would ask whether to open
// it, in a window of its own that no picture shows, over the page. Chrome
// asks nothing of the apps policy.json names, wherever they are asked for:
// this is for the others.
const noApps = `(() => {
	const web = /^(https?|about|blob|data|file|filesystem|javascript|chrome|chrome-error|view-source|mailto):/i
	globalThis.navigation?.addEventListener('navigate', (e) => {
		if (e.cancelable && !web.test(e.destination.url)) e.preventDefault()
	})
})()`

// keepApps makes the pages of a tab stay when they would open an app.
func (b *Browser) keepApps(ctx context.Context, t *Tab) {
	b.call(ctx, t.session, "Page.addScriptToEvaluateOnNewDocument", map[string]string{"source": noApps}, nil)
	b.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": noApps}, nil) // the page that is there
}

// writes tells whether what has the focus in the page takes text. Of a frame
// of another site it can't tell, and says no.
const writes = `(() => {
	let e = document.activeElement
	for (let i = 0; e && i < 20; i++) {
		const inner = e.shadowRoot?.activeElement ?? e.contentDocument?.activeElement
		if (!inner) break
		e = inner
	}
	if (!e) return false
	if (e.isContentEditable || e.ownerDocument.designMode === 'on') return true
	if (e.disabled || e.readOnly) return false
	return e.localName === 'textarea' ||
		e.localName === 'input' && /^(text|search|email|password|tel|url|number)$/.test(e.type)
})()`

// tapped tells who watches a tab, once a person's click in it ended, whether
// the page waits for text now: a phone opens its keyboard only then.
func (b *Browser) tapped(ctx context.Context, t *Tab) {
	var told struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	ask, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err := b.call(ask, t.session, "Runtime.evaluate", map[string]any{"expression": writes, "returnByValue": true}, &told)
	b.mu.Lock()
	t.taps++
	t.field = err == nil && told.Result.Value == true
	b.mu.Unlock()
	b.changed()
}
