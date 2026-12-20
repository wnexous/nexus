// Package whatsapp uses WhatsApp numbers through an Evolution Go server: each
// number is an instance there, already linked, that Nexus never creates,
// links nor deletes. Nexus sees the instances with the server's global key,
// and uses each one with its own token. The events come on a WebSocket that
// Nexus opens, so the server never needs to reach Nexus.
package whatsapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Evolution is an Evolution Go server.
type Evolution struct {
	URL string // like https://evolution.example.com
	Key string // the global one
}

var client = &http.Client{Timeout: 30 * time.Second}

// MaxAnswer is the most of an answer that Nexus keeps.
const MaxAnswer = 4 << 20

// Error is an answer that wasn't 2xx.
type Error struct {
	Status int
	Text   string
}

func (e *Error) Error() string { return fmt.Sprintf("Evolution Go answered %d: %s", e.Status, e.Text) }

// Do calls a route with a key: the global one or an instance's token. It
// returns the status and the body, and an error only if there was no answer.
func (e Evolution) Do(ctx context.Context, method, path, key string, body json.RawMessage) (int, []byte, error) {
	var reader io.Reader
	if len(body) > 0 && string(body) != "null" {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(e.URL, "/")+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("apikey", key)
	if reader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer))
	return resp.StatusCode, answer, err
}

// Upload sends a file to a route, like /send/media, as multipart/form-data
// with the other fields. Big files take longer, so it waits up to 15 minutes.
func (e Evolution) Upload(ctx context.Context, path, key string, fields map[string]string, fileName string, file io.Reader, size int64) (int, []byte, error) {
	// The form goes as the file is read, so a long video isn't held whole,
	// but with its length told: a proxy in front of Evolution Go, like
	// Cloudflare, may hold a body sent in chunks until it times out.
	var head bytes.Buffer
	form := multipart.NewWriter(&head)
	for k, v := range fields {
		form.WriteField(k, v)
	}
	if _, err := form.CreateFormFile("file", fileName); err != nil {
		return 0, nil, err
	}
	tail := "\r\n--" + form.Boundary() + "--\r\n"
	body := io.MultiReader(&head, io.LimitReader(file, size), strings.NewReader(tail))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(e.URL, "/")+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.ContentLength = int64(head.Len()) + size + int64(len(tail))
	req.Header.Set("apikey", key)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := (&http.Client{Timeout: 15 * time.Minute}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer))
	return resp.StatusCode, answer, err
}

// call calls a route and puts the data of a 2xx answer, {"data": ...}, in out.
func (e Evolution) call(ctx context.Context, method, path, key string, in, out any) error {
	var body json.RawMessage
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	status, answer, err := e.Do(ctx, method, path, key, body)
	if err != nil {
		return err
	}
	if status/100 != 2 {
		var failed struct{ Error string }
		if json.Unmarshal(answer, &failed) != nil || failed.Error == "" {
			failed.Error = strings.TrimSpace(strings.ToValidUTF8(string(answer[:min(len(answer), 300)]), ""))
		}
		return &Error{status, failed.Error}
	}
	if out == nil {
		return nil
	}
	var wrapped struct{ Data json.RawMessage }
	if err := json.Unmarshal(answer, &wrapped); err != nil {
		return fmt.Errorf("Evolution Go answered something else: %w", err)
	}
	return json.Unmarshal(wrapped.Data, out)
}

// Check tells whether the server answers to its key.
func (e Evolution) Check(ctx context.Context) error {
	_, err := e.Instances(ctx)
	return err
}

// Instance is one of the server's instances, as /instance/all says.
type Instance struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Token           string `json:"token"`
	Connected       bool   `json:"connected"`
	Jid             string `json:"jid"`
	Events          string `json:"events"` // the categories it sends, by commas
	Webhook         string `json:"webhook"`
	RabbitmqEnable  string `json:"rabbitmqEnable"`
	NatsEnable      string `json:"natsEnable"`
	WebSocketEnable string `json:"websocketEnable"`
}

// Phone is the number of the instance, from its JID: "" if it was never linked.
func (i Instance) Phone() string {
	phone, _, _ := strings.Cut(i.Jid, "@")
	phone, _, _ = strings.Cut(phone, ":") // the device
	return phone
}

// Instances are all the server's instances.
func (e Evolution) Instances(ctx context.Context) ([]Instance, error) {
	var all []Instance
	return all, e.call(ctx, http.MethodGet, "/instance/all", e.Key, nil, &all)
}

// Ensure makes an instance send its events on the WebSocket, of the
// categories given too. It keeps what the instance had: its webhook, RabbitMQ,
// NATS and categories, which other systems may use. It reports whether it had
// to change anything.
func (e Evolution) Ensure(ctx context.Context, i Instance, categories []string) (bool, error) {
	have := slices.DeleteFunc(strings.Split(i.Events, ","), func(c string) bool { return c == "" })
	missing := false
	for _, c := range categories {
		if !slices.Contains(have, c) && !slices.Contains(have, "ALL") {
			have, missing = append(have, c), true
		}
	}
	if !missing && enabled(i.WebSocketEnable) {
		return false, nil
	}
	if len(have) == 0 {
		have = []string{"MESSAGE"} // what Evolution Go takes for none
	}
	// Connect saves them all, and doesn't restart a running instance.
	return true, e.call(ctx, http.MethodPost, "/instance/connect", i.Token, map[string]any{
		"subscribe": have, "webhookUrl": i.Webhook, "rabbitmqEnable": i.RabbitmqEnable,
		"natsEnable": i.NatsEnable, "websocketEnable": "enabled",
	}, nil)
}

func enabled(s string) bool { return s == "enabled" || s == "true" }

// Status is whether the number is linked and connected, and its name.
type Status struct {
	Connected bool   `json:"connected"`
	LoggedIn  bool   `json:"logged_in"`
	Name      string `json:"name"`
}

func (e Evolution) Status(ctx context.Context, token string) (Status, error) {
	var s struct {
		Connected, LoggedIn bool
		Name                string
	}
	err := e.call(ctx, http.MethodGet, "/instance/status", token, nil, &s)
	return Status{s.Connected, s.LoggedIn, s.Name}, err
}

// MaxMedia is the largest media Nexus downloads, as a data URL in base64.
const MaxMedia = 20 << 20

// Download downloads the media of a message, as Evolution Go sends it:
// image, audio, video, document or sticker.
func (e Evolution) Download(ctx context.Context, token string, message json.RawMessage) (mediaType string, data []byte, err error) {
	body, _ := json.Marshal(map[string]json.RawMessage{"message": message})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(e.URL, "/")+"/message/downloadmedia", bytes.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("apikey", token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, MaxMedia*4/3+1<<20))
	if err != nil {
		return "", nil, err
	}
	var out struct {
		Error string
		Data  struct{ Base64 string }
	}
	if json.Unmarshal(answer, &out) != nil || resp.StatusCode/100 != 2 {
		return "", nil, &Error{resp.StatusCode, cmpOr(out.Error, "an answer that isn't the media, or a media of more than 20 MB")}
	}
	head, encoded, ok := strings.Cut(out.Data.Base64, ",")
	mediaType, _, _ = strings.Cut(strings.TrimPrefix(head, "data:"), ";")
	if !ok {
		return "", nil, errors.New("Evolution Go answered no media")
	}
	data, err = base64.StdEncoding.DecodeString(encoded)
	return mediaType, data, err
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
