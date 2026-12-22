package whatsapp

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"nexus/internal/db"
)

// Group is a group the number is in.
type Group struct {
	JID          string `json:"jid"`
	Name         string `json:"name"`
	Participants int    `json:"participants"` // how many
}

// evolutionGroup is a group as Evolution Go sends it, of which Nexus takes
// only this: the rest is mostly who is in it.
type evolutionGroup struct {
	JID, Name        string
	ParticipantCount int
	Participants     []struct{}
}

func (g evolutionGroup) group() Group {
	return Group{g.JID, g.Name, max(g.ParticipantCount, len(g.Participants))}
}

// Groups are the groups the number is in.
func (e Evolution) Groups(ctx context.Context, token string) ([]Group, error) {
	var all []evolutionGroup
	if err := e.call(ctx, http.MethodGet, "/group/list", token, nil, &all); err != nil {
		return nil, err
	}
	out := make([]Group, len(all))
	for i, g := range all {
		out[i] = g.group()
	}
	return out, nil
}

// Group is one of them.
func (e Evolution) Group(ctx context.Context, token, jid string) (Group, error) {
	var g evolutionGroup
	err := e.call(ctx, http.MethodPost, "/group/info", token, map[string]string{"groupJid": jid}, &g)
	return g.group(), err
}

const (
	nameLasts   = time.Hour       // how long a group's name is good for
	noNameLasts = 5 * time.Minute // before asking again for one that didn't come
	nameTime    = 5 * time.Second // the other messages wait for it
)

// groupNames are the names of the groups that wrote lately, by the number
// and the group: a message says only the group's JID.
type groupNames struct {
	mu    sync.Mutex
	known map[[2]string]groupName
}

type groupName struct {
	name  string
	until time.Time
}

func (n *groupNames) get(slug, jid string) (string, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	g, ok := n.known[[2]string{slug, jid}]
	return g.name, ok && time.Now().Before(g.until)
}

func (n *groupNames) set(slug, jid, name string, lasts time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.known == nil {
		n.known = map[[2]string]groupName{}
	}
	n.known[[2]string{slug, jid}] = groupName{name, time.Now().Add(lasts)}
}

// forget is for when a group changed: its name may be another now.
func (n *groupNames) forget(slug, jid string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.known, [2]string{slug, jid})
}

// group puts the group's name in a message of a group. Without it the
// message goes as it is.
func (r *Runner) group(ctx context.Context, e Evolution, w db.Whatsapp, fields map[string]any) {
	jid, _ := fields["chat"].(string)
	if !strings.HasSuffix(jid, "@g.us") {
		return // a person's, or a status or a list, which have no name to ask for
	}
	name, known := r.groups.get(w.Slug, jid)
	if !known {
		ctx, cancel := context.WithTimeout(ctx, nameTime)
		defer cancel()
		g, err := e.Group(ctx, w.Token, jid)
		if name = clean(g.Name); err != nil {
			log.Printf("whatsapp %s: the name of a group: %v", w.Slug, err)
			r.groups.set(w.Slug, jid, "", noNameLasts)
		} else {
			r.groups.set(w.Slug, jid, name, nameLasts)
		}
	}
	if name != "" {
		fields["group_name"] = name
	}
}

// groupChanged forgets the name of the group a GroupInfo event is of.
func (r *Runner) groupChanged(w db.Whatsapp, data json.RawMessage) {
	var g struct{ JID string }
	if json.Unmarshal(data, &g) == nil && g.JID != "" {
		r.groups.forget(w.Slug, g.JID)
	}
}
