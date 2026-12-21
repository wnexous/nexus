package api

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"nexus/internal/agent"
	"nexus/internal/db"
	"nexus/internal/push"
)

// Notifications on a person's device: it is told of what agents answer, and
// of when one needs a person, while it is logged in.

func (s *Server) pushKey(_ http.ResponseWriter, r *http.Request) (any, error) {
	key, err := s.push.Key(r.Context())
	return map[string]string{"key": key}, err
}

func (s *Server) savePushDevice(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct { // as a browser's PushSubscription says it
		Endpoint string `json:"endpoint"`
		Expires  any    `json:"expirationTime"` // null in all of them: its maker tells when it is gone
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	bytes := func(text string) []byte {
		b, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(text, "="))
		return b
	}
	p256dh, auth := bytes(in.Keys.P256dh), bytes(in.Keys.Auth)
	if err := push.Check(in.Endpoint, p256dh, auth); err != nil {
		return nil, fail(http.StatusBadRequest, "this isn't what a browser gives for notifications: "+err.Error())
	}
	return nil, s.q.SavePushDevice(r.Context(), db.SavePushDeviceParams{Endpoint: in.Endpoint, Session: sessionHash(r), P256dh: p256dh, Auth: auth})
}

// thisDevice reads which device it is.
func thisDevice(r *http.Request) (string, error) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	err := read(r, &in)
	return in.Endpoint, err
}

func (s *Server) forgetPushDevice(_ http.ResponseWriter, r *http.Request) (any, error) {
	endpoint, err := thisDevice(r)
	if err != nil {
		return nil, err
	}
	return nil, s.q.ForgetPushDevice(r.Context(), db.ForgetPushDeviceParams{Endpoint: endpoint, Session: sessionHash(r)})
}

func (s *Server) testPushDevice(_ http.ResponseWriter, r *http.Request) (any, error) {
	endpoint, err := thisDevice(r)
	if err != nil {
		return nil, err
	}
	d, err := s.q.PushDevice(r.Context(), db.PushDeviceParams{Endpoint: endpoint, Session: sessionHash(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fail(http.StatusNotFound, "this device has no notifications on")
	} else if err != nil {
		return nil, err
	}
	text := agent.Words{EN: "Notifications work on this device.", PT: "As notificações funcionam neste aparelho."}.In(agent.Language(r.Context(), s.q))
	err = s.push.Send(r.Context(), d.Endpoint, d.P256dh, d.Auth, push.Message{Title: "Nexus", Body: text, Path: "/", Tag: "test"})
	if errors.Is(err, push.ErrGone) {
		if err := s.q.DropPushDevice(r.Context(), d.Endpoint); err != nil {
			return nil, err
		}
	}
	if err != nil {
		return nil, fail(http.StatusBadGateway, err.Error())
	}
	return nil, nil
}
