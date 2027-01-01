package browser

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// A page with a slider that is dragged, as the piece of a puzzle, and that
// keeps what it is told of the pointer.
const dragPage = `<!doctype html><title>drag</title><body style="margin:0">
<div id=slider style="position:absolute;left:100px;top:200px;width:40px;height:40px;background:teal"></div>
<script>
const told = []
let held = false
for (const type of ['pointerdown', 'pointermove', 'pointerup', 'mousedown', 'mousemove', 'mouseup'])
	addEventListener(type, (e) => told.push({type, x: e.clientX, which: e.which, button: e.button, buttons: e.buttons}), true)
slider.onmousedown = () => held = true
// Many sliders ask this of each move, to know that the button is still down.
onmousemove = (e) => { if (held && e.which === 1) slider.style.left = e.clientX - 20 + 'px'; else if (e.which !== 1) held = false }
onmouseup = () => held = false
</script>`

// TestDrag drags as the picture sends what a person does, and as an agent
// does: to the page both are a hand on a mouse. It needs a browsers' host.
func TestDrag(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := db.New(pool).CreateBrowser(ctx, db.CreateBrowserParams{Slug: "arraste", Name: "Arraste", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.AllowLocal()
	m.Forget(ctx, "arraste", User)
	defer m.Forget(context.Background(), "arraste", User)
	type event struct {
		Type    string  `json:"type"`
		X       float64 `json:"x"`
		Which   int     `json:"which"`
		Button  int     `json:"button"`
		Buttons int     `json:"buttons"`
	}
	for name, drag := range map[string]func(b *Browser, tab *Tab) error{
		"a person": func(b *Browser, tab *Tab) error {
			v := b.Watch(ctx, User, tab.n, false)
			defer b.Unwatch(v)
			in := []Input{{Type: "mouseMoved", X: 120, Y: 220, Button: "none"}, {Type: "mousePressed", X: 120, Y: 220, Button: "left", Buttons: 1, Clicks: 1}}
			for x := 140.0; x <= 400; x += 20 {
				in = append(in, Input{Type: "mouseMoved", X: x, Y: 220, Button: "none", Buttons: 1})
			}
			in = append(in, Input{Type: "mouseReleased", X: 400, Y: 220, Button: "left", Clicks: 1})
			for _, i := range in {
				i.T = "mouse"
				if err := b.Input(ctx, v, i); err != nil {
					return err
				}
				time.Sleep(20 * time.Millisecond)
			}
			return nil
		},
		"an agent": func(b *Browser, tab *Tab) error {
			_, err := m.Act(ctx, User, "arraste", Action{Kind: "mouse", Strokes: [][]float64{{120, 220, 400, 220}}})
			return err
		},
	} {
		if _, err := m.Act(ctx, User, "arraste", Action{Kind: "open", URL: "data:text/html," + url.PathEscape(dragPage), NewTab: true}); err != nil {
			t.Fatal(err)
		}
		b := m.Get("arraste")
		b.mu.Lock()
		tab := b.at[User]
		b.mu.Unlock()
		if err := drag(b, tab); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		var out struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if err := b.call(ctx, tab.session, "Runtime.evaluate", map[string]any{"returnByValue": true, "expression": "JSON.stringify({told, left: slider.style.left})"}, &out); err != nil {
			t.Fatal(err)
		}
		var page struct {
			Told []event `json:"told"`
			Left string  `json:"left"`
		}
		if err := json.Unmarshal([]byte(out.Result.Value), &page); err != nil {
			t.Fatal(err)
		}
		if page.Left != "380px" {
			t.Errorf("%s dragged the slider to %s, want 380px", name, page.Left)
		}
		pressed, moves := false, 0
		for _, e := range page.Told {
			switch {
			case strings.HasSuffix(e.Type, "down"):
				pressed = true
			case strings.HasSuffix(e.Type, "up"):
				pressed = false
			case pressed:
				moves++
				if e.Buttons != 1 || e.Type == "mousemove" && e.Which != 1 {
					t.Errorf("%s: a move with the button down came as %+v", name, e)
				}
			}
		}
		if moves < 10 {
			t.Errorf("%s: %d moves with the button down", name, moves)
		}
	}
}
