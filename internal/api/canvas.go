package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/db"
)

// The canvas: one board that everyone shares, as the desk of the web app.
// Its windows, each a page of Nexus, its notes and its areas are kept here; who is
// looking at it, where each one's mouse is and what each one is dragging go
// only live, between the browsers that have it open.

// noteColors are the colors a note or an area may have; "" is the plain one.
var noteColors = []string{"", "white", "yellow", "orange", "red", "pink", "purple", "indigo", "blue", "teal", "green", "lime"}

// actor is who changes the canvas: agent:<slug>, a person's handle, or api
// for a token of the API, which is nobody in particular.
func actor(r *http.Request) string {
	if a := caller.Agent(r.Context()); a != "" {
		return "agent:" + a
	}
	return cmp.Or(person(r).Handle, "api")
}

// canvasAllowed tells whether the caller may see the canvas, or with change
// also change it: a person may, an agent if it was given it.
func (s *Server) canvasAllowed(r *http.Request, change bool) error {
	a := caller.Agent(r.Context())
	if a == "" {
		return nil
	}
	access, err := s.q.AgentCanvas(r.Context(), a)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(http.StatusForbidden, "the canvas wasn't given to you: a person gives it on the Desk page")
	} else if err != nil {
		return err
	}
	if change && !access.CanChange {
		return fail(http.StatusForbidden, "you may only see the canvas, not change it")
	}
	return nil
}

func (s *Server) getCanvas(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.canvasAllowed(r, false); err != nil {
		return nil, err
	}
	items, err := s.q.ListCanvasItems(r.Context())
	if err != nil {
		return nil, err
	}
	agents, err := s.q.ListCanvasAgents(r.Context())
	if err != nil {
		return nil, err
	}
	return struct {
		Items  []db.CanvasItem  `json:"items"`
		Agents []db.CanvasAgent `json:"agents"`
		People []canvasPeer     `json:"people"` // who has it open now
	}{items, agents, s.canvas.present()}, nil
}

// canvasInput is what may be given of an item: what isn't given stays as it
// was, or takes its default in a new one.
type canvasInput struct {
	Path  *string  `json:"path"`
	Text  *string  `json:"text"`
	Color *string  `json:"color"`
	X     *float64 `json:"x"`
	Y     *float64 `json:"y"`
	W     *float64 `json:"w"`
	H     *float64 `json:"h"`
	// Pinned, it stays where it is, with its size.
	Pinned *bool `json:"pinned"`
	// A window with fit is as high as what it shows: who has it open tells.
	Fit *bool `json:"fit"`
}

// check refuses what the canvas can't hold. A window shows a page of Nexus
// only: a path, never an address of another site.
func (in canvasInput) check(kind string) error {
	if kind == "window" && in.Path != nil {
		p := *in.Path
		if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n\t") || len(p) > 2000 {
			return fail(http.StatusBadRequest, "path is a page of Nexus, starting with one /, like /agents/heitor")
		}
	}
	if kind == "window" && (in.Text != nil || in.Color != nil) {
		return fail(http.StatusBadRequest, "a window has no text nor color: those are of notes and areas")
	}
	if kind != "window" && in.Path != nil {
		return fail(http.StatusBadRequest, "only a window has a path")
	}
	if kind != "window" && deref(in.Fit) {
		return fail(http.StatusBadRequest, "only a window has fit")
	}
	if kind == "area" && in.Text != nil && len(*in.Text) > 200 {
		return fail(http.StatusBadRequest, "the name of an area, its text, has up to 200 bytes")
	}
	if in.Text != nil && len(*in.Text) > 20000 {
		return fail(http.StatusBadRequest, "a note has up to 20000 bytes")
	}
	if in.Color != nil && !slices.Contains(noteColors, *in.Color) {
		return fail(http.StatusBadRequest, "color is one of "+strings.Join(noteColors[1:], ", ")+", or empty")
	}
	for _, v := range []*float64{in.X, in.Y} {
		if v != nil && (math.IsNaN(*v) || math.Abs(*v) > 1e7) {
			return fail(http.StatusBadRequest, "x and y are between -10000000 and 10000000")
		}
	}
	for _, v := range []*float64{in.W, in.H} {
		if v != nil && (math.IsNaN(*v) || *v < 40 || *v > 20000) {
			return fail(http.StatusBadRequest, "w and h are between 40 and 20000")
		}
	}
	return nil
}

func (s *Server) createCanvasItem(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Kind string `json:"kind"` // window, note or area
		canvasInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"window", "note", "area"}, in.Kind) {
		return nil, fail(http.StatusBadRequest, "kind is window, note or area")
	}
	if in.Kind == "window" && in.Path == nil {
		return nil, fail(http.StatusBadRequest, "a window needs the path of the page it shows, like /agents/heitor")
	}
	if err := in.check(in.Kind); err != nil {
		return nil, err
	}
	if err := s.canvasAllowed(r, true); err != nil {
		return nil, err
	}
	w, h := 640.0, 480.0
	switch in.Kind {
	case "note":
		w, h = 260, 180
	case "area":
		w, h = 1200, 800
	}
	p := db.CreateCanvasItemParams{Kind: in.Kind, Path: deref(in.Path), Text: deref(in.Text), Color: deref(in.Color),
		W: derefOr(in.W, w), H: derefOr(in.H, h), Pinned: deref(in.Pinned), Fit: deref(in.Fit), Who: actor(r)}
	if in.X == nil || in.Y == nil {
		// Where nothing is: to the right of all there is.
		items, err := s.q.ListCanvasItems(r.Context())
		if err != nil {
			return nil, err
		}
		right, top := 0.0, math.Inf(1)
		for _, i := range items {
			right = max(right, i.X+i.W+40)
			top = min(top, i.Y)
		}
		if math.IsInf(top, 1) {
			top = 0
		}
		p.X, p.Y = derefOr(in.X, right), derefOr(in.Y, top)
	} else {
		p.X, p.Y = *in.X, *in.Y
	}
	item, err := s.q.CreateCanvasItem(r.Context(), p)
	if err != nil {
		return nil, err
	}
	s.canvas.changed(item, p.Who)
	return item, nil
}

// canvasChange is what changes of an item.
type canvasChange struct {
	Front bool `json:"front"` // bring it in front of the others
	// Of an area that moves: what is in it goes along.
	Along bool `json:"along"`
	canvasInput
}

func (s *Server) updateCanvasItem(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in canvasChange
	if err := read(r, &in); err != nil {
		return nil, err
	}
	id, err := canvasID(r)
	if err != nil {
		return nil, err
	}
	items, err := s.changeCanvas(r, []int64{id}, []canvasChange{in})
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

// updateCanvasItems changes many items at once, all or none, as when an area
// is moved with what is in it.
func (s *Server) updateCanvasItems(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Items []struct {
			ID int64 `json:"id"`
			canvasChange
		} `json:"items"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if len(in.Items) == 0 || len(in.Items) > 1000 {
		return nil, fail(http.StatusBadRequest, "items is a list of 1 to 1000 items, each with its id and what changes")
	}
	ids, changes := make([]int64, len(in.Items)), make([]canvasChange, len(in.Items))
	for i, item := range in.Items {
		ids[i], changes[i] = item.ID, item.canvasChange
	}
	return s.changeCanvas(r, ids, changes)
}

// changeCanvas changes the items and tells everyone. It answers them, those
// asked for first, and then what went along with an area.
func (s *Server) changeCanvas(r *http.Request, ids []int64, changes []canvasChange) ([]db.CanvasItem, error) {
	if err := s.canvasAllowed(r, true); err != nil {
		return nil, err
	}
	var items, along []db.CanvasItem
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		for i, id := range ids {
			was, err := q.GetCanvasItem(r.Context(), id)
			if err != nil {
				return err
			}
			in := changes[i]
			if err := in.check(was.Kind); err != nil {
				return err
			}
			is := changedItem(was, in.canvasInput)
			// The height of a window with fit is what it shows, pinned or not.
			if was.Pinned && is.Pinned && (is.X != was.X || is.Y != was.Y || is.W != was.W || is.H != was.H && !is.Fit) {
				return fail(http.StatusConflict, fmt.Sprintf("#%d is pinned: unpin it, with pinned: false, to move or resize it", id))
			}
			item, err := q.UpdateCanvasItem(r.Context(), canvasUpdate(is, in.Front, actor(r)))
			if err != nil {
				return err
			}
			items = append(items, item)
			if !in.Along || was.Kind != "area" || is.X == was.X && is.Y == was.Y {
				continue
			}
			all, err := q.ListCanvasItems(r.Context())
			if err != nil {
				return err
			}
			for _, o := range all {
				if o.ID == id || o.Pinned || !isIn(o, was) {
					continue
				}
				o.X, o.Y = o.X+is.X-was.X, o.Y+is.Y-was.Y
				moved, err := q.UpdateCanvasItem(r.Context(), canvasUpdate(o, false, actor(r)))
				if err != nil {
					return err
				}
				along = append(along, moved)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	items = append(items, along...)
	for _, item := range items {
		s.canvas.changed(item, item.UpdatedBy)
	}
	return items, nil
}

func changedItem(was db.CanvasItem, in canvasInput) db.CanvasItem {
	was.Path, was.Text, was.Color = derefOr(in.Path, was.Path), derefOr(in.Text, was.Text), derefOr(in.Color, was.Color)
	was.X, was.Y, was.W, was.H = derefOr(in.X, was.X), derefOr(in.Y, was.Y), derefOr(in.W, was.W), derefOr(in.H, was.H)
	was.Pinned, was.Fit = derefOr(in.Pinned, was.Pinned), derefOr(in.Fit, was.Fit)
	return was
}

func canvasUpdate(i db.CanvasItem, front bool, who string) db.UpdateCanvasItemParams {
	return db.UpdateCanvasItemParams{ID: i.ID, Path: i.Path, Text: i.Text, Color: i.Color,
		X: i.X, Y: i.Y, W: i.W, H: i.H, Pinned: i.Pinned, Fit: i.Fit, Front: front, Who: who}
}

// isIn tells whether an item is of an area: a window or a note with its
// middle there, or a smaller area whole there. The web app has the same
// rule, in web/src/lib/arrange.ts.
func isIn(i, area db.CanvasItem) bool {
	if i.Kind == "area" {
		return i.W*i.H < area.W*area.H && i.X >= area.X && i.Y >= area.Y && i.X+i.W <= area.X+area.W && i.Y+i.H <= area.Y+area.H
	}
	x, y := i.X+i.W/2, i.Y+i.H/2
	return x >= area.X && x <= area.X+area.W && y >= area.Y && y <= area.Y+area.H
}

func (s *Server) deleteCanvasItem(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := canvasID(r)
	if err != nil {
		return nil, err
	}
	if err := s.canvasAllowed(r, true); err != nil {
		return nil, err
	}
	item, err := s.q.GetCanvasItem(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if err := found(s.q.DeleteCanvasItem(r.Context(), id)); err != nil {
		return nil, err
	}
	s.canvas.removed(item, actor(r))
	return nil, nil
}

// setCanvasAgents says which agents may see the canvas, and which of them
// may change it; the ones not given may do nothing on it.
func (s *Server) setCanvasAgents(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Agents []struct {
			Agent  string `json:"agent"`
			Change bool   `json:"change"`
		} `json:"agents"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := s.asks(w, r, agent.Words{
		EN: "change which agents see and change the canvas",
		PT: "mudar quais agentes veem e mexem na mesa",
	}, in); err != nil {
		return nil, err
	}
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.ClearCanvasAgents(r.Context()); err != nil {
			return err
		}
		for _, a := range in.Agents {
			if err := q.AddCanvasAgent(r.Context(), db.AddCanvasAgentParams{Agent: a.Agent, CanChange: a.Change}); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.canvas.send(nil, map[string]string{"type": "agents"})
	}
	return nil, err
}

func canvasID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, fail(http.StatusNotFound, "not found")
	}
	return id, nil
}

func deref[T any](p *T) T {
	var zero T
	return derefOr(p, zero)
}

func derefOr[T any](p *T, or T) T {
	if p == nil {
		return or
	}
	return *p
}

// canvasRoom is who has the canvas open now, and sends each one what the
// others do.
type canvasRoom struct {
	mu    sync.Mutex
	peers map[*canvasPeer]bool
	next  int
}

// canvasPeer is one browser with the canvas open. A person with two has two.
type canvasPeer struct {
	ID     string       `json:"id"`
	Who    string       `json:"who"` // the person's handle
	Name   string       `json:"name"`
	Cursor *canvasPoint `json:"cursor,omitempty"` // where the mouse is, in the canvas's units
	View   *canvasView  `json:"view,omitempty"`   // what it shows
	out    chan []byte
}

type canvasPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// canvasView is the middle of what a browser shows, and its zoom: who
// follows someone shows the same.
type canvasView struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

func newCanvasRoom() *canvasRoom { return &canvasRoom{peers: map[*canvasPeer]bool{}} }

func (c *canvasRoom) join(who, name string) *canvasPeer {
	c.mu.Lock()
	c.next++
	p := &canvasPeer{ID: "p" + strconv.Itoa(c.next), Who: who, Name: name, out: make(chan []byte, 512)}
	c.peers[p] = true
	c.mu.Unlock()
	c.send(p, map[string]any{"type": "join", "peer": p})
	return p
}

func (c *canvasRoom) leave(p *canvasPeer) {
	c.mu.Lock()
	_, there := c.peers[p]
	delete(c.peers, p)
	c.mu.Unlock()
	if there {
		c.send(nil, map[string]any{"type": "leave", "id": p.ID})
	}
}

// present is who has the canvas open, as they are now.
func (c *canvasRoom) present() []canvasPeer {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []canvasPeer{}
	for p := range c.peers {
		out = append(out, canvasPeer{ID: p.ID, Who: p.Who, Name: p.Name, Cursor: p.Cursor, View: p.View})
	}
	slices.SortFunc(out, func(a, b canvasPeer) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// send sends a message to everyone but from; one too slow to take it is
// dropped, and comes back and reads all again.
func (c *canvasRoom) send(from *canvasPeer, message any) {
	raw, err := json.Marshal(message)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for p := range c.peers {
		if p == from {
			continue
		}
		select {
		case p.out <- raw:
		default:
			delete(c.peers, p)
			close(p.out)
		}
	}
}

func (c *canvasRoom) changed(item db.CanvasItem, by string) {
	c.send(nil, map[string]any{"type": "item", "item": item, "by": by})
}

func (c *canvasRoom) removed(item db.CanvasItem, by string) {
	c.send(nil, map[string]any{"type": "removed", "id": item.ID, "x": item.X, "y": item.Y, "by": by})
}

// canvasMove is what a browser tells of itself: where its mouse is, what it
// shows, or where the items it drags are now, before it lets go.
type canvasMove struct {
	Type  string       `json:"type"` // cursor, view or drag
	X     *float64     `json:"x"`    // without x and y, the mouse left the canvas
	Y     *float64     `json:"y"`
	Zoom  float64      `json:"zoom"`
	Items []canvasDrag `json:"items"`
}

type canvasDrag struct {
	ID int64   `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	W  float64 `json:"w"`
	H  float64 `json:"h"`
}

func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.Abs(v) > 1e8 {
			return false
		}
	}
	return true
}

// liveCanvas is the canvas live: the others' mice, views and drags, and the
// items as they change, go down; this browser's come up.
func (s *Server) liveCanvas(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil) // refuses other origins
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 17) // a drag of all there is
	who := person(r)
	me := s.canvas.join(cmp.Or(who.Handle, "api"), cmp.Or(who.Name, who.Handle, "API"))
	defer s.canvas.leave(me)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	hello, _ := json.Marshal(map[string]any{"type": "hello", "you": me.ID, "peers": s.canvas.present()})
	if err := limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, hello) }); err != nil {
		return
	}
	go func() {
		defer cancel()
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var in canvasMove
			if json.Unmarshal(raw, &in) != nil {
				continue
			}
			s.canvas.moved(me, in)
		}
	}()
	check := time.NewTicker(checkEvery)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-me.out:
			if !ok {
				conn.Close(websocket.StatusTryAgainLater, "too slow")
				return
			}
			err = limit(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, message) })
		case <-check.C:
			err = limit(ctx, func(ctx context.Context) error {
				if ok, _ := s.bearer(r); ok {
					return nil
				}
				_, err := s.q.UserBySession(ctx, sessionHash(r))
				return err
			})
			if errors.Is(err, pgx.ErrNoRows) {
				conn.Close(websocket.StatusPolicyViolation, "logged out")
			} else if err == nil {
				err = limit(ctx, conn.Ping)
			}
		}
		if err != nil {
			return
		}
	}
}

// moved keeps and passes on what a browser told of itself.
func (c *canvasRoom) moved(p *canvasPeer, in canvasMove) {
	var at *canvasPoint
	if in.X != nil && in.Y != nil {
		if !finite(*in.X, *in.Y) {
			return
		}
		at = &canvasPoint{*in.X, *in.Y}
	}
	switch in.Type {
	case "cursor":
		c.mu.Lock()
		p.Cursor = at
		c.mu.Unlock()
		c.send(p, map[string]any{"type": "cursor", "id": p.ID, "cursor": at})
	case "view":
		if at == nil || !finite(in.Zoom) || in.Zoom <= 0 {
			return
		}
		v := &canvasView{at.X, at.Y, in.Zoom}
		c.mu.Lock()
		p.View = v
		c.mu.Unlock()
		c.send(p, map[string]any{"type": "view", "id": p.ID, "view": v})
	case "drag":
		if len(in.Items) == 0 || slices.ContainsFunc(in.Items, func(d canvasDrag) bool { return d.ID <= 0 || !finite(d.X, d.Y, d.W, d.H) }) {
			return
		}
		c.send(p, map[string]any{"type": "drag", "id": p.ID, "items": in.Items})
	}
}
