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
	c.do("POST", "/api/canvas/items", object{"kind": "note", "text": "oi", "color": "red"}, 400, nil)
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
	write(t, one, object{"type": "drag", "item": chat.ID, "x": 1, "y": 2, "w": 300, "h": 200})
	if got := readCanvas(t, two, "drag"); got["w"] != 300.0 {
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
