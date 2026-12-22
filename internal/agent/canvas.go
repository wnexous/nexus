package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// The tools of the canvas: the desk that everyone in Nexus shares, with
// windows that show its pages, notes of text and named areas. An agent given it sees what
// is on it and who is looking; one given it to change also opens, moves and
// closes what is there. What it does there, people see live, with its
// mouse where it acted.

type (
	canvasOpenArgs struct {
		Path string   `json:"path"`
		X    *float64 `json:"x"`
		Y    *float64 `json:"y"`
		W    *float64 `json:"w"`
		H    *float64 `json:"h"`
	}
	canvasNoteArgs struct {
		ID    int64    `json:"id"`
		Text  *string  `json:"text"`
		Color *string  `json:"color"`
		X     *float64 `json:"x"`
		Y     *float64 `json:"y"`
		W     *float64 `json:"w"`
		H     *float64 `json:"h"`
	}
	canvasMoveArgs struct {
		ID    int64    `json:"id"`
		X     *float64 `json:"x"`
		Y     *float64 `json:"y"`
		W     *float64 `json:"w"`
		H     *float64 `json:"h"`
		Front bool     `json:"front"`
		// Set, it stays where it is, or no longer does.
		Pinned *bool `json:"pinned"`
	}
	canvasAreaArgs struct {
		ID    int64    `json:"id"`
		Name  *string  `json:"name"`
		Color *string  `json:"color"`
		X     *float64 `json:"x"`
		Y     *float64 `json:"y"`
		W     *float64 `json:"w"`
		H     *float64 `json:"h"`
	}
	canvasIDArgs struct {
		ID int64 `json:"id"`
	}
)

// canvasItem is an item as the API gives it.
type canvasItem struct {
	ID        int64   `json:"id"`
	Kind      string  `json:"kind"`
	Path      string  `json:"path"`
	Text      string  `json:"text"`
	Color     string  `json:"color"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	W         float64 `json:"w"`
	H         float64 `json:"h"`
	Pinned    bool    `json:"pinned"`
	Fit       bool    `json:"fit"`
	CreatedBy string  `json:"created_by"`
	UpdatedBy string  `json:"updated_by"`
}

func init() {
	registry = append(registry,
		tool{
			name: "canvas_read", effect: reads, needs: "canvas", args: noArgs{},
			def: `{"type":"function","function":{"name":"canvas_read","description":"See what is on the canvas, the desk everyone in Nexus shares: its windows, each showing a page of Nexus, its notes and its areas, which are named grounds behind them, each with its number, where it is and its size, and who is looking at it now and where their mouse is. Positions are in the canvas's units, x to the right and y down.","parameters":{"type":"object","properties":{}}}}`,
			run: with(func(ctx context.Context, t *turn, _ noArgs) (string, error) {
				return t.canvasRead(ctx)
			}),
		},
		tool{
			name: "canvas_open", effect: outside, needs: "canvas.change", args: canvasOpenArgs{},
			check: "canvas_read shows what is on the canvas: look for the window there.",
			def:   `{"type":"function","function":{"name":"canvas_open","description":"Open a window on the canvas showing a page of Nexus, for the people looking at it: the path of what it shows, like /agents/heitor, /phones/android, /browsers/andre, /environments/devbox, /control (all of them, to turn on and off), /tasks, /questions, /files, /now or /map. Without x and y it goes to the right of all there is; a window is 640 by 480 if not given.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"a page of Nexus, starting with /"},"x":{"type":"number"},"y":{"type":"number"},"w":{"type":"number"},"h":{"type":"number"}},"required":["path"]}}}`,
			run: with(func(ctx context.Context, t *turn, a canvasOpenArgs) (string, error) {
				return t.canvasSave(ctx, http.MethodPost, "/api/canvas/items", map[string]any{
					"kind": "window", "path": a.Path, "x": a.X, "y": a.Y, "w": a.W, "h": a.H})
			}),
		},
		tool{
			name: "canvas_note", effect: outside, needs: "canvas.change", args: canvasNoteArgs{},
			check: "canvas_read shows what is on the canvas: look for the note there.",
			def:   `{"type":"function","function":{"name":"canvas_note","description":"Put a note of text on the canvas, or with id change one that is there. Without x and y a new one goes to the right of all there is; it is 260 by 180 if not given.","parameters":{"type":"object","properties":{"id":{"type":"integer","description":"the number of a note to change (optional)"},"text":{"type":"string"},"color":{"type":"string","enum":["","white","yellow","orange","red","pink","purple","indigo","blue","teal","green","lime"]},"x":{"type":"number"},"y":{"type":"number"},"w":{"type":"number"},"h":{"type":"number"}}}}}`,
			run: with(func(ctx context.Context, t *turn, a canvasNoteArgs) (string, error) {
				fields := map[string]any{"text": a.Text, "color": a.Color, "x": a.X, "y": a.Y, "w": a.W, "h": a.H}
				if a.ID > 0 {
					return t.canvasSave(ctx, http.MethodPut, fmt.Sprintf("/api/canvas/items/%d", a.ID), fields)
				}
				if a.Text == nil {
					return "error: a new note needs its text", nil
				}
				fields["kind"] = "note"
				return t.canvasSave(ctx, http.MethodPost, "/api/canvas/items", fields)
			}),
		},
		tool{
			name: "canvas_area", effect: outside, needs: "canvas.change", args: canvasAreaArgs{},
			check: "canvas_read shows what is on the canvas: look for the area there.",
			def:   `{"type":"function","function":{"name":"canvas_area","description":"Put a named area on the canvas, a colored ground behind windows and notes that groups those in it, or with id change one that is there. To group what is there, give x, y, w and h that go around it, with some room. It is 1200 by 800 if not given.","parameters":{"type":"object","properties":{"id":{"type":"integer","description":"the number of an area to change (optional)"},"name":{"type":"string"},"color":{"type":"string","enum":["","white","yellow","orange","red","pink","purple","indigo","blue","teal","green","lime"]},"x":{"type":"number"},"y":{"type":"number"},"w":{"type":"number"},"h":{"type":"number"}}}}}`,
			run: with(func(ctx context.Context, t *turn, a canvasAreaArgs) (string, error) {
				fields := map[string]any{"text": a.Name, "color": a.Color, "x": a.X, "y": a.Y, "w": a.W, "h": a.H}
				if a.ID > 0 {
					return t.canvasSave(ctx, http.MethodPut, fmt.Sprintf("/api/canvas/items/%d", a.ID), fields)
				}
				if a.Name == nil {
					return "error: a new area needs its name", nil
				}
				fields["kind"] = "area"
				return t.canvasSave(ctx, http.MethodPost, "/api/canvas/items", fields)
			}),
		},
		tool{
			name: "canvas_move", effect: repeats, needs: "canvas.change", args: canvasMoveArgs{},
			def: `{"type":"function","function":{"name":"canvas_move","description":"Move or resize a window, a note or an area of the canvas by its number, from canvas_read: give only what changes. With front it goes in front of the others. What is in an area (its middle is there) goes along when the area is moved. What a person pinned stays: with pinned false it is unpinned, which you do only if asked.","parameters":{"type":"object","properties":{"id":{"type":"integer"},"x":{"type":"number"},"y":{"type":"number"},"w":{"type":"number"},"h":{"type":"number"},"front":{"type":"boolean"},"pinned":{"type":"boolean"}},"required":["id"]}}}`,
			run: with(func(ctx context.Context, t *turn, a canvasMoveArgs) (string, error) {
				return t.canvasSave(ctx, http.MethodPut, fmt.Sprintf("/api/canvas/items/%d", a.ID), map[string]any{
					"x": a.X, "y": a.Y, "w": a.W, "h": a.H, "front": a.Front, "pinned": a.Pinned, "along": true})
			}),
		},
		tool{
			name: "canvas_close", effect: repeats, needs: "canvas.change", args: canvasIDArgs{},
			def: `{"type":"function","function":{"name":"canvas_close","description":"Close a window or take a note or an area off the canvas, by its number from canvas_read. What is in an area stays.","parameters":{"type":"object","properties":{"id":{"type":"integer"}},"required":["id"]}}}`,
			run: with(func(ctx context.Context, t *turn, a canvasIDArgs) (string, error) {
				status, out, err := t.canvasCall(ctx, http.MethodDelete, fmt.Sprintf("/api/canvas/items/%d", a.ID), nil)
				if err != nil || status >= 300 {
					return canvasRefused(status, out, err)
				}
				return fmt.Sprintf("ok, #%d is off the canvas", a.ID), nil
			}),
		},
	)
}

func (t *turn) canvasCall(ctx context.Context, method, path string, body map[string]any) (int, string, error) {
	if t.handler == nil {
		return 0, "", fmt.Errorf("the API isn't set up")
	}
	var raw json.RawMessage
	if body != nil {
		for k, v := range body {
			if isNil(v) {
				delete(body, k) // what isn't given stays as it is
			}
		}
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return 0, "", err
		}
	}
	return t.callAPI(ctx, method, path, raw)
}

// isNil tells a pointer that wasn't given, or a false front.
func isNil(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case *float64:
		return v == nil
	case *string:
		return v == nil
	case *bool:
		return v == nil
	case bool:
		return !v
	}
	return false
}

// canvasRefused is what the model is told of a call the API refused.
func canvasRefused(status int, out string, err error) (string, error) {
	if err != nil {
		return "error: " + err.Error(), nil
	}
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(out), &e) == nil && e.Error != "" {
		out = e.Error
	}
	return clean(fmt.Sprintf("error: %d %s: %s", status, http.StatusText(status), out)), nil
}

func (t *turn) canvasSave(ctx context.Context, method, path string, body map[string]any) (string, error) {
	status, out, err := t.canvasCall(ctx, method, path, body)
	if err != nil || status >= 300 {
		return canvasRefused(status, out, err)
	}
	var item canvasItem
	if err := json.Unmarshal([]byte(out), &item); err != nil {
		return "", err
	}
	return "ok: " + item.line(), nil
}

func (i canvasItem) line() string {
	where := fmt.Sprintf("at %g,%g, %gx%g", round(i.X), round(i.Y), round(i.W), round(i.H))
	if i.Pinned {
		where += ", pinned"
	}
	if i.Fit {
		where += ", as high as what it shows"
	}
	if i.Kind == "window" {
		return fmt.Sprintf("#%d window showing %s %s", i.ID, i.Path, where)
	}
	text := oneLine(i.Text)
	if len([]rune(text)) > 300 {
		text = string([]rune(text)[:300]) + "…"
	}
	color := ""
	if i.Color != "" {
		color = ", " + i.Color
	}
	return fmt.Sprintf("#%d %s %s%s: %q", i.ID, i.Kind, where, color, text)
}

func round(v float64) float64 { return float64(int64(v)) }

func (t *turn) canvasRead(ctx context.Context) (string, error) {
	status, out, err := t.canvasCall(ctx, http.MethodGet, "/api/canvas", nil)
	if err != nil || status >= 300 {
		return canvasRefused(status, out, err)
	}
	var canvas struct {
		Items  []canvasItem `json:"items"`
		Agents []struct {
			Agent     string `json:"agent_slug"`
			CanChange bool   `json:"can_change"`
		} `json:"agents"`
		People []struct {
			Name   string `json:"name"`
			Cursor *struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"cursor"`
		} `json:"people"`
	}
	if err := json.Unmarshal([]byte(out), &canvas); err != nil {
		return "", err
	}
	var sb strings.Builder
	if len(canvas.Items) == 0 {
		sb.WriteString("The canvas is empty.\n")
	} else {
		fmt.Fprintf(&sb, "On the canvas, from the back to the front (x to the right, y down):\n")
		for _, i := range canvas.Items {
			by := strings.TrimPrefix(cmp.Or(i.UpdatedBy, i.CreatedBy), "agent:")
			fmt.Fprintf(&sb, "- %s (by %s)\n", i.line(), by)
		}
	}
	if len(canvas.People) == 0 {
		sb.WriteString("Nobody has it open now.\n")
	} else {
		sb.WriteString("Looking at it now:")
		for _, p := range canvas.People {
			if p.Cursor != nil {
				fmt.Fprintf(&sb, " %s (mouse at %g,%g);", oneLine(p.Name), round(p.Cursor.X), round(p.Cursor.Y))
			} else {
				fmt.Fprintf(&sb, " %s;", oneLine(p.Name))
			}
		}
		sb.WriteString("\n")
	}
	for _, a := range canvas.Agents {
		if a.Agent == t.agent {
			if a.CanChange {
				sb.WriteString("You may change it: canvas_open, canvas_note, canvas_area, canvas_move and canvas_close.\n")
			} else {
				sb.WriteString("You may only see it.\n")
			}
		}
	}
	return sb.String(), nil
}
