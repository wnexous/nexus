package whatsapp

import (
	"encoding/json"
	"strings"
	"testing"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
	"nexus/internal/whatsapp/evotest"
)

// A message of a group has the group's name, asked for once and again when
// the group changes. One of a group that doesn't answer goes without it, and
// a person's or a status asks for none.
func TestGroupName(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	evo := evotest.New(t)
	in := evo.Add("oraculo", "ALL", "")
	if _, err := q.CreateIntegration(ctx, db.CreateIntegrationParams{Slug: "evo", Kind: "evolution", Name: "Evo", Url: evo.URL, ApiKey: evotest.Key}); err != nil {
		t.Fatal(err)
	}
	w, err := q.CreateWhatsapp(ctx, db.CreateWhatsappParams{Slug: "zap", Name: "Zap", Integration: "evo", InstanceID: in.ID, Token: in.Token, Kinds: []string{"message"}})
	if err != nil {
		t.Fatal(err)
	}
	r, nums := &Runner{Pool: pool}, &numbers{}
	nums.set(map[string]db.Whatsapp{in.ID: w})
	arrive := func(event string, data any) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"event": event, "instanceId": in.ID, "data": data})
		b, _ := json.Marshal(map[string]string{"payload": string(payload)})
		if err := r.handle(ctx, q, Evolution{URL: evo.URL, Key: evotest.Key}, nums, b); err != nil {
			t.Fatal(err)
		}
	}
	// nameIn is the group_name of a message that arrives in a chat.
	nameIn := func(chat string) string {
		t.Helper()
		m := message(false, map[string]any{"conversation": "oi"})
		m["Info"].(map[string]any)["Chat"] = chat
		m["Info"].(map[string]any)["IsGroup"] = !strings.HasSuffix(chat, "@s.whatsapp.net")
		arrive("Message", m)
		events, err := q.ListEvents(ctx, db.ListEventsParams{EventTypes: []string{"whatsapp.zap.message"}, MaxEvents: 1})
		if err != nil || len(events) != 1 {
			t.Fatal(events, err)
		}
		var got struct {
			Chat, Text string
			GroupName  string `json:"group_name"`
		}
		json.Unmarshal([]byte(events[0].Context), &got)
		if got.Chat != chat || got.Text != "oi" {
			t.Errorf("the message of %s: %s", chat, events[0].Context)
		}
		return got.GroupName
	}
	asked := func() (n int) {
		for _, c := range evo.Calls() {
			if c.Path == "/group/info" {
				n++
			}
		}
		return n
	}
	for _, step := range []struct {
		do         func()
		chat, want string
		asked      int
	}{
		{func() { evo.NameGroup("Família") }, evotest.GroupJID, "Família", 1},
		{func() { evo.NameGroup("Família Silva") }, evotest.GroupJID, "Família", 1}, // it doesn't ask at each message
		{func() { arrive("GroupInfo", map[string]any{"JID": evotest.GroupJID}) }, evotest.GroupJID, "Família Silva", 2},
		{func() {}, "120363999999999999@g.us", "", 3}, // a group that doesn't answer
		{func() {}, "120363999999999999@g.us", "", 3}, // isn't asked for again at once
		{func() {}, "5511988887777@s.whatsapp.net", "", 3},
		{func() {}, "status@broadcast", "", 3},
	} {
		step.do()
		if got := nameIn(step.chat); got != step.want || asked() != step.asked {
			t.Errorf("in %s: %q, asked %d times; want %q, %d", step.chat, got, asked(), step.want, step.asked)
		}
	}
}
