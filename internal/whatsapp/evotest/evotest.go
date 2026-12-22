// Package evotest is a fake Evolution Go server, for tests.
package evotest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

// Key is the global key; it has what must be escaped in a URL.
const Key = "global+key/=="

// Server answers like Evolution Go, for the instances added to it.
type Server struct {
	*httptest.Server
	mu        sync.Mutex
	instances []*Instance
	calls     []Call
	sockets   []*websocket.Conn // broadcast ones
	opened    chan struct{}
	groupName string
}

// Instance is one on the server, with the fields /instance/all has.
type Instance struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Token           string `json:"token"`
	Connected       bool   `json:"connected"`
	Jid             string `json:"jid"`
	Events          string `json:"events"`
	Webhook         string `json:"webhook"`
	RabbitmqEnable  string `json:"rabbitmqEnable"`
	NatsEnable      string `json:"natsEnable"`
	WebSocketEnable string `json:"websocketEnable"`
}

// Call is a request the server got.
type Call struct {
	Method, Path, Key, Body string
	// Length is the length the request told, -1 when it came in chunks.
	Length int64
}

func New(t *testing.T) *Server {
	s := &Server{opened: make(chan struct{}, 10)}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// GroupJID is the one group there is, which every instance is in.
const GroupJID = "120363000000000001@g.us"

// NameGroup gives the group another name.
func (s *Server) NameGroup(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groupName = name
}

func (s *Server) group() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"JID": GroupJID, "Name": s.groupName, "Topic": "avisos", "ParticipantCount": 0,
		"Participants": []map[string]any{{"JID": "5511988887777@s.whatsapp.net"}, {"JID": "5511977776666@s.whatsapp.net"}},
	}
}

// Add puts an instance on the server, linked to a number.
func (s *Server) Add(name string, events, webhook string) Instance {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := &Instance{
		ID: fmt.Sprintf("id-%s", name), Name: name, Token: "token-" + name, Connected: true,
		Jid: "5541999990000:7@s.whatsapp.net", Events: events, Webhook: webhook,
	}
	s.instances = append(s.instances, i)
	return *i
}

// Get is an instance as it is now.
func (s *Server) Get(name string) Instance {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, i := range s.instances {
		if i.Name == name {
			return *i
		}
	}
	return Instance{}
}

// Calls are the requests so far.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := r.Header.Get("apikey")
	s.mu.Lock()
	s.calls = append(s.calls, Call{r.Method, r.URL.Path, key, string(body), r.ContentLength})
	var in *Instance
	for _, i := range s.instances {
		if i.Token == key {
			in = i
		}
	}
	s.mu.Unlock()
	answer := func(status int, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status/100 == 2 {
			json.NewEncoder(w).Encode(map[string]any{"message": "success", "data": data})
		} else {
			json.NewEncoder(w).Encode(map[string]any{"error": data})
		}
	}
	route := r.Method + " " + r.URL.Path
	switch {
	case route == "GET /ws":
		if r.URL.Query().Get("token") != Key || r.URL.Query().Has("instanceId") {
			answer(401, "Token inválido")
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		s.mu.Lock()
		s.sockets = append(s.sockets, conn)
		s.mu.Unlock()
		s.opened <- struct{}{}
		conn.CloseRead(context.Background())
		return
	case route == "GET /instance/all" && key == Key:
		s.mu.Lock()
		all := []Instance{}
		for _, i := range s.instances {
			all = append(all, *i)
		}
		s.mu.Unlock()
		answer(200, all)
	case in == nil:
		answer(401, "not authorized")
	case route == "POST /instance/connect":
		var c struct {
			Subscribe                                   []string
			WebhookURL                                  string `json:"webhookUrl"`
			RabbitmqEnable, NatsEnable, WebsocketEnable string
		}
		json.Unmarshal(body, &c)
		s.mu.Lock()
		in.Events, in.Webhook, in.RabbitmqEnable, in.NatsEnable = strings.Join(c.Subscribe, ","), c.WebhookURL, c.RabbitmqEnable, c.NatsEnable
		in.WebSocketEnable = c.WebsocketEnable
		s.mu.Unlock()
		answer(200, map[string]any{"jid": in.Jid})
	case route == "GET /instance/status":
		s.mu.Lock()
		c := in.Connected
		s.mu.Unlock()
		answer(200, map[string]any{"Connected": c, "LoggedIn": c, "Name": "Teste"})
	case route == "GET /group/list":
		answer(200, []map[string]any{s.group()})
	case route == "POST /group/info":
		if !strings.Contains(string(body), `"groupJid":"`+GroupJID+`"`) {
			answer(500, "that group does not exist")
			return
		}
		answer(200, s.group())
	case route == "POST /message/downloadmedia":
		// Media of each kind, as Evolution Go answers: a data URL.
		media := map[string]string{
			"imageMessage": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xe0 a jpeg")),
			"audioMessage": "data:audio/ogg; codecs=opus;base64," + base64.StdEncoding.EncodeToString([]byte("OggS a voice")),
		}
		for part, url := range media {
			if strings.Contains(string(body), `"`+part+`"`) {
				answer(200, map[string]string{"base64": url, "timestamp": "1"})
				return
			}
		}
		answer(500, "invalid media type")
	case route == "POST /send/media":
		answer(200, map[string]any{"Info": map[string]string{"ID": "SENT2"}})
	case route == "POST /send/text":
		answer(200, map[string]any{"Info": map[string]string{"ID": "SENT1"}})
	default:
		answer(404, "no route "+route)
	}
}

// WaitSocket waits for Nexus to open the WebSocket.
func (s *Server) WaitSocket(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-s.opened:
	case <-ctx.Done():
		t.Fatal("Nexus didn't open the WebSocket")
	}
}

// Send sends an event of an instance on the WebSockets, as Evolution Go does
// when the instance sends on WebSockets.
func (s *Server) Send(t *testing.T, instance Instance, event string, data any) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"event": event, "data": data, "instanceToken": instance.Token, "instanceId": instance.ID, "instanceName": instance.Name,
	})
	msg, _ := json.Marshal(map[string]string{"queue": strings.ToLower(instance.ID + "." + event), "payload": string(payload)})
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, conn := range s.sockets {
		if err := conn.Write(context.Background(), websocket.MessageText, msg); err != nil {
			t.Fatal(err)
		}
	}
}

// Close also ends the WebSockets.
func (s *Server) Close() {
	s.mu.Lock()
	for _, c := range s.sockets {
		c.CloseNow()
	}
	s.mu.Unlock()
	s.Server.Close()
}
