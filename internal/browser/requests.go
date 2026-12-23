package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"nexus/internal/caller"
	"nexus/internal/db"
)

// An agent that meets what it can't or mustn't do in a browser, a login, a
// code that arrives on a phone, a captcha, asks a person and ends its turn.
// Waiting costs nothing: when the person is done, an event wakes the agent.

// Ask asks a person to do something in a browser, for an agent. It returns
// what to tell the agent.
func (m *Manager) Ask(ctx context.Context, agent, slug, reason string, parents []string) (string, error) {
	if reason == "" {
		return "", Mistake("reason is required: what the owner must do")
	}
	answer := fmt.Sprintf("The owner was told. End your turn now: don't wait and don't try again. When they finish you get an event browser.%s.returned "+
		"directed to you, with the page as it is then; if they refuse, browser.%s.declined.", slug, slug)
	waits, err := m.q.OpenBrowserRequests(ctx, slug)
	if err != nil {
		return "", err
	}
	for _, old := range waits {
		if old.AgentSlug == agent {
			return "you already asked for something in this browser: " + old.Reason + ". " + answer, nil
		}
	}
	// Open, so that the person finds the page the agent stopped at.
	who := "agent:" + agent
	b, err := m.Open(ctx, slug, who)
	if err != nil {
		return "", err
	}
	t, err := b.mine(ctx, who, false)
	if err != nil {
		return "", err
	}
	// The tab is the agent's, unless the person is in it already: then what is
	// asked is asked there too.
	b.mu.Lock()
	taken := caller.IsPerson(t.driver)
	b.mu.Unlock()
	if !taken {
		if err := b.drive(ctx, t, who); err != nil {
			return "", err
		}
	}
	b.mu.Lock()
	at, target := t.url, t.target
	b.mu.Unlock()
	r, err := m.q.CreateBrowserRequest(ctx, db.CreateBrowserRequestParams{Browser: slug, Agent: agent, Reason: short(reason, 1000), Target: target, ParentIds: parents})
	if err != nil {
		return "", err
	}
	m.record(slug, who, "ask", at, reason)
	// An event that anything on the bus can take further: a WhatsApp number,
	// another agent, a webhook.
	told, _ := json.Marshal(map[string]string{"browser": slug, "reason": reason, "url": short(at, 300), "link": "/browsers/" + slug})
	if _, err := m.q.CreateEvent(ctx, db.CreateEventParams{EventType: "browser." + slug + ".help", Context: string(told), Source: "agent:" + agent, ParentIds: parents}); err != nil {
		return "", err
	}
	b.mu.Lock()
	t.asked, t.waiting = r.ID, agent
	if t.driver == who {
		t.driver = "" // it is the person's turn
	}
	b.mu.Unlock()
	b.tend(ctx, t, false)
	b.changed()
	m.changed(slug)
	if m.Notify != nil {
		why := short(reason, 300)
		m.Notify(ctx, agent, "navegador",
			fmt.Sprintf("%s asked for your help in the browser %s: %s. Open Questions in Nexus.", agent, b.name, why),
			fmt.Sprintf("%s pediu sua ajuda no navegador %s: %s. Abra as Perguntas do Nexus.", agent, b.name, why))
	}
	return "asked. " + answer, nil
}

// Request is what an agent asked of a person, and the tab where it is.
type Request struct {
	db.BrowserRequest
	Tab int `json:"tab"` // 0 if it isn't open
}

// Requests are the requests that wait for a person, by browser, the oldest
// first.
func (m *Manager) Requests(ctx context.Context) (map[string][]Request, error) {
	open, err := m.q.ListBrowserRequests(ctx, "open")
	if err != nil {
		return nil, err
	}
	out := map[string][]Request{}
	for _, r := range slices.Backward(open) {
		one := Request{BrowserRequest: r}
		if b := m.Get(r.BrowserSlug); b != nil {
			b.mu.Lock()
			for _, t := range b.tabs {
				if t.asked == r.ID {
					one.Tab = t.n
				}
			}
			b.mu.Unlock()
		}
		out[r.BrowserSlug] = append(out[r.BrowserSlug], one)
	}
	return out, nil
}

// settled frees the tab where a request waited, once it is closed, and tells
// which it was, nil if it isn't there any more, and what the person did there.
func (b *Browser) settled(id string) (*Tab, did) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, t := range b.tabs {
		if t.asked == id {
			what := t.did
			if caller.IsPerson(t.driver) {
				t.driver = ""
			}
			t.waiting, t.asked, t.did = "", "", did{}
			return t, what
		}
	}
	return nil, did{}
}

// Answer closes a request: who, a person, did what was asked, or declined.
// The agent is told, with the page as it is.
func (m *Manager) Answer(ctx context.Context, who, id string, done bool, note string) (db.BrowserRequest, error) {
	status := "declined"
	if done {
		status = "done"
	}
	r, err := m.q.CloseBrowserRequest(ctx, db.CloseBrowserRequestParams{ID: id, Status: status, Note: short(note, 1000)})
	if err != nil {
		return r, err
	}
	told := map[string]any{"browser": r.BrowserSlug, "asked": r.Reason}
	b := m.Get(r.BrowserSlug)
	if b != nil {
		t, what := b.settled(id)
		if t == nil { // it was closed: the page is where the agent is now
			t, _ = b.mine(ctx, "agent:"+r.AgentSlug, false)
		}
		if t != nil && done {
			told = b.handover(ctx, t, who, note, what)
			told["asked"] = r.Reason
		}
		if t != nil {
			b.tend(ctx, t, false)
		}
	}
	if !done {
		told["what"] = caller.Named(who) + " declined to do what you asked. Don't ask again for the same thing: tell whoever needs to know, or go another way."
	}
	if note != "" {
		told["note"] = note
	}
	what2 := map[bool]string{true: "returned", false: "declined"}[done]
	m.record(r.BrowserSlug, who, map[bool]string{true: "give", false: "decline"}[done], "", note)
	m.tell(r.AgentSlug, r.BrowserSlug, what2, r.ParentIds, told)
	if b != nil {
		b.changed()
	}
	m.changed(r.BrowserSlug)
	return r, nil
}
