// Package cdp speaks the Chrome DevTools Protocol: JSON messages to a browser
// and back. Chrome takes them on the two pipes it opens with
// --remote-debugging-pipe, and Nexus relays them on a WebSocket.
package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/coder/websocket"
)

// MaxMessage is the most bytes of one message: a page's accessibility tree
// is the largest thing asked for.
const MaxMessage = 64 << 20

// Transport carries whole messages.
type Transport interface {
	Read(ctx context.Context) ([]byte, error)
	Write(ctx context.Context, message []byte) error
	Close() error
}

// Pipes is Chrome's own transport: messages that end with a zero byte.
type Pipes struct {
	in     *bufio.Reader
	out    io.Writer
	closer func() error
	mu     sync.Mutex
}

// NewPipes reads messages from in and writes them to out.
func NewPipes(in io.Reader, out io.Writer, closer func() error) *Pipes {
	return &Pipes{in: bufio.NewReaderSize(in, 1<<16), out: out, closer: closer}
}

func (p *Pipes) Read(context.Context) ([]byte, error) {
	b, err := p.in.ReadBytes(0)
	if err != nil {
		return nil, err
	}
	return b[:len(b)-1], nil
}

func (p *Pipes) Write(_ context.Context, message []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.out.Write(append(message[:len(message):len(message)], 0)); err != nil {
		return err
	}
	return nil
}

func (p *Pipes) Close() error {
	if p.closer == nil {
		return nil
	}
	return p.closer()
}

// Socket is a WebSocket with one message in each frame.
type Socket struct{ Conn *websocket.Conn }

// NewSocket wraps a WebSocket, letting messages be as large as MaxMessage.
func NewSocket(c *websocket.Conn) Socket {
	c.SetReadLimit(MaxMessage)
	return Socket{c}
}

func (s Socket) Read(ctx context.Context) ([]byte, error) {
	_, b, err := s.Conn.Read(ctx)
	return b, err
}

func (s Socket) Write(ctx context.Context, message []byte) error {
	return s.Conn.Write(ctx, websocket.MessageText, message)
}

func (s Socket) Close() error { return s.Conn.Close(websocket.StatusNormalClosure, "") }

// Event is something the browser tells without being asked.
type Event struct {
	Session string // of the tab it is about; "" for the browser itself
	Method  string
	Params  json.RawMessage
}

// Error is the browser refusing a call.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return fmt.Sprintf("%s (%d)", e.Message, e.Code) }

// ErrClosed is a call on a connection that ended.
var ErrClosed = errors.New("the connection to the browser ended")

type message struct {
	ID      int64           `json:"id,omitempty"`
	Session string          `json:"sessionId,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Conn is a conversation with a browser: calls that wait for their answer,
// and events, which are handed over one at a time, in order.
type Conn struct {
	t    Transport
	on   func(Event)
	done chan struct{}

	mu      sync.Mutex
	next    int64
	waiting map[int64]chan message
	err     error

	events []Event
	wake   chan struct{}
}

// New starts a conversation. Calls get ids from first on, which lets two
// conversations share a browser. on, which may be nil, is called for each
// event from a goroutine of its own, so it may make calls.
func New(t Transport, first int64, on func(Event)) *Conn {
	c := &Conn{t: t, on: on, done: make(chan struct{}), next: first, waiting: map[int64]chan message{}, wake: make(chan struct{}, 1)}
	go c.read()
	go c.tell()
	return c
}

func (c *Conn) read() {
	var err error
	for {
		var raw []byte
		if raw, err = c.t.Read(context.Background()); err != nil {
			break
		}
		var m message
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if m.Method != "" && m.ID == 0 {
			c.mu.Lock()
			c.events = append(c.events, Event{m.Session, m.Method, m.Params})
			c.mu.Unlock()
			select {
			case c.wake <- struct{}{}:
			default:
			}
			continue
		}
		c.mu.Lock()
		ch := c.waiting[m.ID]
		delete(c.waiting, m.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
	c.mu.Lock()
	c.err = fmt.Errorf("%w: %v", ErrClosed, err)
	c.mu.Unlock()
	close(c.done)
	c.t.Close()
}

func (c *Conn) tell() {
	for {
		select {
		case <-c.done:
			return
		case <-c.wake:
		}
		for {
			c.mu.Lock()
			if len(c.events) == 0 {
				c.mu.Unlock()
				break
			}
			e := c.events[0]
			c.events = c.events[1:]
			c.mu.Unlock()
			if c.on != nil {
				c.on(e)
			}
		}
	}
}

// Call asks the browser, or the tab of a session, for something, and waits
// for the answer, which goes into result unless it is nil.
func (c *Conn) Call(ctx context.Context, session, method string, params, result any) error {
	var p json.RawMessage
	if params != nil {
		var err error
		if p, err = json.Marshal(params); err != nil {
			return err
		}
	}
	ch := make(chan message, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	id := c.next
	c.next++
	c.waiting[id] = ch
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}
	raw, _ := json.Marshal(message{ID: id, Session: session, Method: method, Params: p})
	if err := c.t.Write(ctx, raw); err != nil {
		forget()
		return err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return fmt.Errorf("%s: %w", method, m.Error)
		}
		if result != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	case <-ctx.Done():
		forget()
		return ctx.Err()
	case <-c.done:
		return c.Err()
	}
}

// Done is closed when the conversation ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why it ended.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the conversation.
func (c *Conn) Close() error { return c.t.Close() }
