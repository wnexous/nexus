package api

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

// What was said, and the tasks, are found by their words.
func TestFindWords(t *testing.T) {
	c, _ := setup(t)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	say := func(text string, agents ...string) {
		c.do("POST", "/api/events", object{"event_type": "chat", "context": text, "agents": agents}, 200, nil)
	}
	say("A reunião com a padaria ficou pra terça", "ana")
	say(`{"text":"primeira linha\nPagamento da padaria, do João d'Água em joao@padaria.com.br","from":"554198264344"}`)
	say(strings.Repeat("palavra"+strings.Repeat("x", 90)+" ", 5000)) // very long: kept, as any other

	found := func(query string, want int) {
		t.Helper()
		var got []struct{ Context string }
		c.do("GET", "/api/events?"+query, nil, 200, &got)
		if len(got) != want {
			t.Errorf("%s found %d, want %d", query, len(got), want)
		}
	}
	for find, want := range map[string]int{
		"reuniao": 1, "REUNIÃO": 1, "terca padaria": 1, "padar": 2, "linha pagamento": 1, "padaria sexta": 0,
		"pagamento": 1, "554198": 1, "joao@padaria.com": 1, "d'água": 1, `\ ' & | ! ( ) :*`: 0, `a\'b`: 0, "palavra": 1, "!!!": 0,
	} {
		found("q="+url.QueryEscape(find), want)
	}
	today, tomorrow := time.Now().Format("2006-01-02"), time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	found("q=padaria", 2)
	found("q=padaria&agent=ana", 1)
	found("q=padaria&limit=1", 1)
	found("q=padaria&type=whatsapp.*", 0)
	found("q=padaria&since="+today+"&until="+tomorrow, 2)
	found("since="+tomorrow, 0)
	found("until="+today, 0)
	for _, bad := range []string{"since=ontem", "until=1", "limit=0", "limit=101"} {
		c.do("GET", "/api/events?"+bad, nil, 400, nil)
	}

	var task struct{ ID int64 }
	c.do("POST", "/api/tasks", object{"title": "Ligar pra padaria", "owner": "ana"}, 200, &task)
	c.do("POST", fmt.Sprintf("/api/tasks/%d/notes", task.ID), object{"text": "o orçamento chegou"}, 200, nil)
	c.do("POST", "/api/tasks", object{"title": "Outra", "body": "nada", "owner": "ana"}, 200, nil)
	for find, want := range map[string]int{"padaria": 1, "orcamentos": 1, fmt.Sprintf("t-%d", task.ID): 1, "xyz": 0} {
		var got []struct{ ID int64 }
		c.do("GET", "/api/tasks?q="+find, nil, 200, &got)
		if len(got) != want || want == 1 && got[0].ID != task.ID {
			t.Errorf("tasks with %q: %+v", find, got)
		}
	}
}
