package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"nexus/internal/caller"
)

// The canvas tools call the API as the agent, give only what was given, and
// tell the model what is there in a few lines.
func TestCanvasTools(t *testing.T) {
	var got []string
	tr := &turn{agent: "ana"}
	tr.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body)+" "+caller.Agent(r.Context()))
		switch {
		case r.Method == "GET":
			io.WriteString(w, `{"items":[{"id":3,"kind":"window","path":"/chat","x":0,"y":0,"w":640,"h":480,"created_by":"joao","updated_by":"joao"},
				{"id":4,"kind":"note","text":"comprar\npão","color":"yellow","x":680.5,"y":0,"w":260,"h":180,"created_by":"agent:ana","updated_by":"agent:ana"},
				{"id":6,"kind":"area","text":"Vendas","x":0,"y":0,"w":1200,"h":800,"pinned":true,"created_by":"joao","updated_by":"joao"}],
				"agents":[{"agent_slug":"ana","can_change":true}],"people":[{"name":"João","cursor":{"x":10,"y":20}}]}`)
		case r.URL.Path == "/api/canvas/items/9":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":"not found"}`)
		default:
			io.WriteString(w, `{"id":5,"kind":"window","path":"/tasks","x":980,"y":0,"w":640,"h":480}`)
		}
	})
	ctx := context.Background()
	out, err := tr.canvasRead(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#3 window showing /chat at 0,0, 640x480 (by joao)", `#4 note at 680,0, 260x180, yellow: "comprar pão" (by ana)`,
		`#6 area at 0,0, 1200x800, pinned: "Vendas" (by joao)`, "João (mouse at 10,20)", "You may change it"} {
		if !strings.Contains(out, want) {
			t.Errorf("read lacks %q:\n%s", want, out)
		}
	}
	run := func(name string, args any) string {
		t.Helper()
		raw, _ := json.Marshal(args)
		for _, tool := range registry {
			if tool.name == name {
				out, err := tool.run(ctx, tr, string(raw))
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
		}
		t.Fatalf("no tool %s", name)
		return ""
	}
	if out := run("canvas_open", map[string]any{"path": "/tasks"}); out != "ok: #5 window showing /tasks at 980,0, 640x480" {
		t.Errorf("open: %q", out)
	}
	if out := run("canvas_move", map[string]any{"id": 9, "x": 1}); !strings.Contains(out, "404") || !strings.Contains(out, "not found") {
		t.Errorf("move of none: %q", out)
	}
	if out := run("canvas_note", map[string]any{"color": "blue"}); !strings.Contains(out, "needs its text") {
		t.Errorf("a note without text: %q", out)
	}
	if out := run("canvas_area", map[string]any{"color": "blue"}); !strings.Contains(out, "needs its name") {
		t.Errorf("an area without a name: %q", out)
	}
	run("canvas_area", map[string]any{"name": "Vendas", "w": 900})
	want := []string{
		"GET /api/canvas  ana",
		`POST /api/canvas/items {"kind":"window","path":"/tasks"} ana`,
		`PUT /api/canvas/items/9 {"along":true,"x":1} ana`,
		`POST /api/canvas/items {"kind":"area","text":"Vendas","w":900} ana`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
