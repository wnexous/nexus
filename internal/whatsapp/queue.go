package whatsapp

import (
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"nexus/internal/db"
)

// sendAll sends the events whatsapp.<slug>.send, as they come. A number sends
// one text and one file at a time, and those of a chat go in order: a file
// that takes long, or that Evolution Go never answers about, holds the other
// files of its number and what comes after it in its chat, and nothing else.
func (r *Runner) sendAll(ctx context.Context) {
	q := db.New(r.Pool)
	var wg sync.WaitGroup
	defer wg.Wait()
	// What is going, by event. Only this loop changes it, and before it reads
	// what is due: one that ended after that read is still here, so it isn't
	// sent twice.
	going := map[string][]string{}
	ended := make(chan string)
	for {
		due, err := q.DueWhatsappSends(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("whatsapp: %v", err)
		}
		for _, d := range ready(due, going, func(d db.DueWhatsappSendsRow) []string { return lanes(ctx, q, d) }) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r.sendOne(ctx, q, d)
				select {
				case ended <- d.EventID:
				case <-ctx.Done():
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case id := <-ended:
			delete(going, id)
		case <-time.After(sendEvery):
		}
	}
}

// ready takes from the due ones, oldest first, those that can go now, and
// puts them in going with their lanes. An event goes when all its lanes are
// free; one that waits holds its first, the chat's, for those after it.
func ready(due []db.DueWhatsappSendsRow, going map[string][]string, lanes func(db.DueWhatsappSendsRow) []string) []db.DueWhatsappSendsRow {
	taken := map[string]bool{}
	for _, held := range going {
		for _, l := range held {
			taken[l] = true
		}
	}
	var out []db.DueWhatsappSendsRow
	for _, d := range due {
		if going[d.EventID] != nil {
			continue
		}
		its := lanes(d)
		if slices.ContainsFunc(its, func(l string) bool { return taken[l] }) {
			taken[its[0]] = true
			continue
		}
		for _, l := range its {
			taken[l] = true
		}
		going[d.EventID] = its
		out = append(out, d)
	}
	return out
}

// lanes are what an event needs free to be sent: its chat, and the number's
// lane for texts or for files. One that can't be addressed needs nothing of
// others: sending it says what is wrong.
func lanes(ctx context.Context, q *db.Queries, d db.DueWhatsappSendsRow) []string {
	out, to, err := Address(ctx, q, d.Slug, d.Context, d.ParentIds)
	if err != nil {
		return []string{"event " + d.EventID}
	}
	kind := "texts"
	if out.File != "" || out.URL != "" {
		kind = "files"
	}
	return []string{d.Slug + " chat " + chatKey(to), d.Slug + " " + kind}
}

// chatKey is the same for the ways to write a person's number: as people do,
// only the digits, or as WhatsApp does, with @s.whatsapp.net.
func chatKey(to string) string {
	to = strings.TrimSpace(to)
	if name, server, ok := strings.Cut(to, "@"); ok && server != "s.whatsapp.net" && server != "c.us" {
		return to // a group, or another kind of chat
	} else if ok {
		to = name
	}
	return strings.Map(func(c rune) rune {
		if c < '0' || c > '9' {
			return -1
		}
		return c
	}, to)
}
