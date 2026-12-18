package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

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
	answer := fmt.Sprintf("The owner was told. End your turn now: don't wait and don't try again. When they finish you get an event browser.%s.devolvido "+
		"directed to you, with the page as it is then; if they refuse, browser.%s.recusado.", slug, slug)
	switch old, err := m.q.OpenBrowserRequest(ctx, slug); {
	case err == nil && old.AgentSlug == agent:
		return "you already asked for this browser: " + old.Reason + ". " + answer, nil
	case err == nil:
		return "", Mistake(fmt.Sprintf("agent %q already asked the owner for this browser, and one request waits at a time. Try later, or use another browser.", old.AgentSlug))
	case !errors.Is(err, pgx.ErrNoRows):
		return "", err
	}
	// Open, so that the person finds the page the agent stopped at.
	b, err := m.Open(ctx, slug, "agent:"+agent)
	if err != nil {
		return "", err
	}
	if _, err := m.q.CreateBrowserRequest(ctx, db.CreateBrowserRequestParams{Browser: slug, Agent: agent, Reason: short(reason, 1000), ParentIds: parents}); err != nil {
		return "", err
	}
	at := ""
	if t := b.tab(0); t != nil {
		at = t.url
	}
	m.record(slug, "agent:"+agent, "ask", at, reason)
	// An event that anything on the bus can take further: a WhatsApp number,
	// another agent, a webhook.
	told, _ := json.Marshal(map[string]string{"browser": slug, "reason": reason, "url": short(at, 300), "link": "/browsers/" + slug})
	if _, err := m.q.CreateEvent(ctx, db.CreateEventParams{EventType: "browser." + slug + ".ajuda", Context: string(told), Source: "agent:" + agent, ParentIds: parents}); err != nil {
		return "", err
	}
	b.mu.Lock()
	b.waiting = agent
	if b.driver == "agent:"+agent {
		b.driver = "" // it is the person's turn
	}
	b.mu.Unlock()
	b.changed()
	m.changed(slug)
	if m.Notify != nil {
		why := short(reason, 300)
		m.Notify(ctx, agent, "navegador",
			fmt.Sprintf("%s asked for your help in the browser %s: %s. Open the Browsers tab in Nexus.", agent, b.name, why),
			fmt.Sprintf("%s pediu sua ajuda no navegador %s: %s. Abra a aba Navegadores do Nexus.", agent, b.name, why))
	}
	return "asked. " + answer, nil
}

// Requests are the requests that wait for a person.
func (m *Manager) Requests(ctx context.Context) (map[string]db.BrowserRequest, error) {
	open, err := m.q.ListBrowserRequests(ctx, "open")
	if err != nil {
		return nil, err
	}
	out := make(map[string]db.BrowserRequest, len(open))
	for _, r := range open {
		out[r.BrowserSlug] = r
	}
	return out, nil
}

// Answer closes a request: the person did what was asked, or declined. The
// agent is told, with the page as it is.
func (m *Manager) Answer(ctx context.Context, id string, done bool, note string) (db.BrowserRequest, error) {
	status := "declined"
	if done {
		status = "done"
	}
	r, err := m.q.CloseBrowserRequest(ctx, db.CloseBrowserRequestParams{ID: id, Status: status, Note: short(note, 1000)})
	if err != nil {
		return r, err
	}
	var what did
	b := m.Get(r.BrowserSlug)
	if b != nil {
		b.mu.Lock()
		what = b.did
		if b.driver == User {
			b.driver = ""
		}
		b.waiting, b.did = "", did{}
		b.mu.Unlock()
	}
	told := map[string]any{"browser": r.BrowserSlug, "asked": r.Reason}
	if b != nil && done {
		told = b.handover(ctx, note, what)
		told["asked"] = r.Reason
	}
	if !done {
		told["what"] = "The owner declined to do what you asked. Don't ask again for the same thing: tell whoever needs to know, or go another way."
	}
	if note != "" {
		told["note"] = note
	}
	what2 := map[bool]string{true: "devolvido", false: "recusado"}[done]
	m.record(r.BrowserSlug, User, map[bool]string{true: "give", false: "decline"}[done], "", note)
	m.tell(r.AgentSlug, r.BrowserSlug, what2, r.ParentIds, told)
	if b != nil {
		b.changed()
	}
	m.changed(r.BrowserSlug)
	return r, nil
}
