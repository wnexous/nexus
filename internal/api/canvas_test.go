package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"nexus/internal/caller"
	"nexus/internal/db"
)

type canvasState struct {
	Items  []db.CanvasItem
	Agents []db.CanvasAgent
	People []struct {
		ID, Who, Name string
	}
}

// The canvas keeps its windows and notes, refuses a window of another site,
// and passes what each browser does to the others.
func TestCanvas(t *testing.T) {
	var h http.Handler
	c, _ := setup(t, &h)
	c.login()
	c.do("POST", "/api/agents", agentBody(object{"slug": "ana"}), 200, nil)
	c.do("POST", "/api/agents", agentBody(object{"slug": "bia"}), 200, nil)

	var state canvasState
	c.do("GET", "/api/canvas", nil, 200, &state)
	if len(state.Items) != 0 || len(state.Agents) != 0 {
		t.Fatalf("a new canvas: %+v", state)
	}

	// Two browsers have it open: what one does, the other sees.
	one, two := dialCanvas(t, c), dialCanvas(t, c)
	hello := readCanvas(t, two, "hello")
	if hello["you"] == "" {
		t.Fatalf("hello: %v", hello)
	}
	readCanvas(t, one, "join") // two came in

	c.do("POST", "/api/canvas/items", object{"kind": "window"}, 400, nil)
	c.do("POST", "/api/canvas/items", object{"kind": "window", "path": "//evil.example/x"}, 400, nil)
	c.do("POST", "/api/canvas/items", object{"kind": "window", "path": "https://evil.example"}, 400, nil)
	c.do("POST", "/api/canvas/items", object{"kind": "window", "path": "/home", "text": "x"}, 400, nil)
	c.do("POST", "/api/canvas/items", object{"kind": "note", "text": "oi", "color": "mauve"}, 400, nil)
	c.do("POST", "/api/canvas/items", object{"kind": "note", "text": "oi", "w": 10}, 400, nil)
	c.do("POST", "/api/canvas/items", object{"kind": "frame", "path": "/home"}, 400, nil)

	var chat, note db.CanvasItem
	c.do("POST", "/api/canvas/items", object{"kind": "window", "path": "/chat", "x": 0, "y": 0}, 200, &chat)
	if chat.W != 640 || chat.H != 480 || chat.CreatedBy != "joao" || chat.Z != 1 {
		t.Errorf("window: %+v", chat)
	}
	if got := readCanvas(t, two, "item"); got["by"] != "joao" {
		t.Errorf("the other browser was told: %v", got)
	}
	// Without a place, it goes to the right of all there is.
	c.do("POST", "/api/canvas/items", object{"kind": "note", "text": "comprar pão", "color": "yellow"}, 200, &note)
	if note.X != 680 || note.Y != 0 || note.W != 260 || note.Z != 2 {
		t.Errorf("note: %+v", note)
	}
	// Only what is given changes; front brings it in front.
	var moved db.CanvasItem
	c.do("PUT", "/api/canvas/items/"+strconv.FormatInt(chat.ID, 10), object{"x": 50, "front": true}, 200, &moved)
	if moved.X != 50 || moved.Y != 0 || moved.Path != "/chat" || moved.Z != 3 {
		t.Errorf("moved: %+v", moved)
	}
	c.do("PUT", "/api/canvas/items/"+strconv.FormatInt(chat.ID, 10), object{"text": "x"}, 400, nil)
	c.do("PUT", "/api/canvas/items/"+strconv.FormatInt(note.ID, 10), object{"path": "/x"}, 400, nil)
	c.do("PUT", "/api/canvas/items/999", object{"x": 1}, 404, nil)
	c.do("PUT", "/api/canvas/items/abc", object{"x": 1}, 404, nil)

	// The mouse, the view and a drag go to the others only.
	write(t, one, object{"type": "cursor", "x": 10, "y": 20})
	if got := readCanvas(t, two, "cursor"); got["cursor"] == nil {
		t.Errorf("cursor: %v", got)
	}
	write(t, one, object{"type": "drag", "items": []object{{"id": chat.ID, "x": 1, "y": 2, "w": 300, "h": 200}}})
	if got := readCanvas(t, two, "drag"); len(got["items"].([]any)) != 1 || got["items"].([]any)[0].(map[string]any)["w"] != 300.0 {
		t.Errorf("drag: %v", got)
	}
	write(t, one, object{"type": "view", "x": 5, "y": 5, "zoom": 0.5})
	readCanvas(t, two, "view")
	c.do("GET", "/api/canvas", nil, 200, &state)
	if len(state.Items) != 2 || len(state.People) != 2 || state.People[0].Who != "joao" {
		t.Errorf("canvas: %+v", state)
	}

	// An agent sees it only if it was given, and changes it only if it was
	// given that too.
	as := func(agent, method, path string, body any, status int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r = r.WithContext(caller.WithTurn(r.Context(), caller.Turn{Agent: agent}))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Errorf("%s %s %s = %d %s, want %d", agent, method, path, w.Code, w.Body, status)
		}
		return w.Body.String()
	}
	as("ana", "GET", "/api/canvas", nil, 403)
	c.do("PUT", "/api/canvas/agents", object{"agents": []object{{"agent": "ana"}, {"agent": "bia", "change": true}}}, 204, nil)
	readCanvas(t, two, "agents")
	c.do("PUT", "/api/canvas/agents", object{"agents": []object{{"agent": "ninguem"}}}, 400, nil)
	if !strings.Contains(as("ana", "GET", "/api/canvas", nil, 200), "comprar pão") {
		t.Error("ana doesn't see the note")
	}
	as("ana", "POST", "/api/canvas/items", object{"kind": "note", "text": "x"}, 403)
	as("bia", "PUT", "/api/canvas/items/"+strconv.FormatInt(note.ID, 10), object{"text": "comprar pão e leite"}, 200)
	if got := readCanvas(t, two, "item"); got["by"] != "agent:bia" {
		t.Errorf("by: %v", got)
	}
	as("bia", "DELETE", "/api/canvas/items/"+strconv.FormatInt(chat.ID, 10), nil, 204)
	if got := readCanvas(t, two, "removed"); got["by"] != "agent:bia" || got["id"] != float64(chat.ID) {
		t.Errorf("removed: %v", got)
	}
	c.do("DELETE", "/api/canvas/items/"+strconv.FormatInt(chat.ID, 10), nil, 404, nil)

	// Who closes it leaves.
	one.Close(websocket.StatusNormalClosure, "")
	readCanvas(t, two, "leave")
}

// An area takes what is in it along, what is pinned stays, and many items
// change at once or not at all.
func TestCanvasAreas(t *testing.T) {
	c, _ := setup(t)
	c.login()
	add := func(body object) (item db.CanvasItem) {
		t.Helper()
		c.do("POST", "/api/canvas/items", body, 200, &item)
		return item
	}
	at := func(id int64) string { return "/api/canvas/items/" + strconv.FormatInt(id, 10) }
	area := add(object{"kind": "area", "text": "Vendas", "color": "blue", "x": 0, "y": 0})
	if area.W != 1200 || area.H != 800 || area.Text != "Vendas" {
		t.Errorf("area: %+v", area)
	}
	in := add(object{"kind": "window", "path": "/now", "x": 700, "y": 300, "fit": true})   // its middle is in the area
	small := add(object{"kind": "area", "x": 10, "y": 10, "w": 200, "h": 200})             // whole in it
	pinned := add(object{"kind": "note", "text": "x", "x": 300, "y": 300, "pinned": true}) // in it, but pinned
	out := add(object{"kind": "window", "path": "/chat", "x": 1000, "y": 0})               // its middle isn't
	wide := add(object{"kind": "area", "x": 1100, "y": 100, "w": 300, "h": 300})           // not whole in it
	c.do("POST", "/api/canvas/items", object{"kind": "area", "path": "/now"}, 400, nil)    // an area shows nothing
	c.do("POST", "/api/canvas/items", object{"kind": "note", "text": "x", "fit": true}, 400, nil)
	c.do("PUT", at(area.ID), object{"text": strings.Repeat("a", 201)}, 400, nil)

	where := func() map[int64]float64 {
		var state canvasState
		c.do("GET", "/api/canvas", nil, 200, &state)
		xs := map[int64]float64{}
		for _, i := range state.Items {
			xs[i.ID] = i.X
		}
		return xs
	}
	c.do("PUT", at(area.ID), object{"x": 100, "along": true}, 200, nil)
	xs := where()
	for id, want := range map[int64]float64{area.ID: 100, in.ID: 800, small.ID: 110, pinned.ID: 300, out.ID: 1000, wide.ID: 1100} {
		if xs[id] != want {
			t.Errorf("after the area moved, #%d is at %g, want %g", id, xs[id], want)
		}
	}
	// Without along, only the area moves.
	c.do("PUT", at(area.ID), object{"x": 0}, 200, nil)
	if xs := where(); xs[area.ID] != 0 || xs[in.ID] != 800 {
		t.Errorf("the area alone: %v", xs)
	}

	c.do("PUT", at(pinned.ID), object{"x": 1}, 409, nil)
	c.do("PUT", at(pinned.ID), object{"text": "y", "front": true}, 200, nil)
	c.do("PUT", at(pinned.ID), object{"x": 1, "pinned": false}, 200, nil)
	// A pinned window is still as high as what it shows.
	c.do("PUT", at(in.ID), object{"pinned": true}, 200, nil)
	c.do("PUT", at(in.ID), object{"h": 900}, 200, nil)
	c.do("PUT", at(in.ID), object{"w": 900}, 409, nil)

	var items []db.CanvasItem
	c.do("PUT", "/api/canvas/items", object{"items": []object{{"id": out.ID, "x": 5}, {"id": wide.ID, "y": 6}}}, 200, &items)
	if len(items) != 2 || items[0].X != 5 || items[1].Y != 6 || items[1].X != 1100 {
		t.Errorf("many: %+v", items)
	}
	c.do("PUT", "/api/canvas/items", object{"items": []object{{"id": out.ID, "x": 7}, {"id": in.ID, "x": 7}}}, 409, nil)
	c.do("PUT", "/api/canvas/items", object{"items": []object{{"id": out.ID, "x": 7}, {"id": 999, "x": 7}}}, 404, nil)
	c.do("PUT", "/api/canvas/items", object{"items": []object{}}, 400, nil)
	if xs := where(); xs[out.ID] != 5 {
		t.Errorf("one refused, and the other still moved to %g", xs[out.ID])
	}
}

func dialCanvas(t *testing.T, c *client) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(ctx, c.url+"/ws/canvas", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {c.cookie}, "Origin": {c.url}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// readCanvas reads until a message of that type, which it returns.
func readCanvas(t *testing.T, conn *websocket.Conn, kind string) map[string]any {
	t.Helper()
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		_, raw, err := conn.Read(wait)
		if err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		if m["type"] == kind {
			return m
		}
	}
}

func write(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()
	raw, _ := json.Marshal(v)
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Fatal(err)
	}
}
