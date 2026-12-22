package whatsapp

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	pathpkg "path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/provider"
)

const (
	rescan     = 5 * time.Second  // for numbers added, changed or removed
	check      = 30 * time.Second // the instances, on the server
	keepAlive  = 30 * time.Second // a ping on the WebSocket
	maxBackoff = time.Minute
	readLimit  = 64 << 20 // the history of a number comes in big messages
)

// Runner listens to the events of every enabled number, on one WebSocket to
// each server (each integration of the kind evolution) that has one: its
// broadcast, which has the events of every instance that sends on
// WebSockets, so that Nexus takes no instance's own WebSocket from another
// system.
type Runner struct {
	Pool  *pgxpool.Pool
	Files files.Store // where the media that arrives goes; nil for none

	groups groupNames
}

// numbers are the enabled numbers, by instance, and how the WebSocket is.
type numbers struct {
	mu         sync.Mutex
	byInstance map[string]db.Whatsapp
	up         bool
	err        string
}

func (n *numbers) get(instance string) (db.Whatsapp, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	w, ok := n.byInstance[instance]
	return w, ok
}

func (n *numbers) set(byInstance map[string]db.Whatsapp) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.byInstance = byInstance
}

func (n *numbers) socket() (up bool, err string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.up, n.err
}

func (n *numbers) setSocket(up bool, err string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.up, n.err = up, err
}

// Run listens and sends until ctx ends.
func (r *Runner) Run(ctx context.Context) error {
	q := db.New(r.Pool)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		r.sendAll(ctx)
	}()
	defer func() { <-sent }()
	// What it listens to on each server, by the integration's slug.
	type server struct {
		running  string // the address and key it listens with
		stop     context.CancelFunc
		done     chan struct{}
		nums     *numbers
		checked  time.Time
		seen     string            // the numbers when it last checked them
		problems map[string]string // of each number's instance
	}
	servers := map[string]*server{}
	halt := func(slug string) {
		s := servers[slug]
		s.stop()
		<-s.done
		delete(servers, slug)
	}
	defer func() {
		for slug := range servers {
			halt(slug)
		}
	}()
	for {
		integrations, err := q.ListIntegrations(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("whatsapp: %v", err)
		}
		list, err := q.ListWhatsapps(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("whatsapp: %v", err)
		}
		enabled := map[string]map[string]db.Whatsapp{} // by integration, then instance
		keys := map[string][]string{}
		for _, w := range list {
			if w.Enabled {
				if enabled[w.Integration] == nil {
					enabled[w.Integration] = map[string]db.Whatsapp{}
				}
				enabled[w.Integration][w.InstanceID] = w
				keys[w.Integration] = append(keys[w.Integration], fmt.Sprint(w.Slug, w.UpdatedAt.UnixNano()))
			}
		}

		// One WebSocket to each server that has a number to listen to.
		wanted := map[string]bool{}
		for _, in := range integrations {
			if in.Kind != "evolution" || len(enabled[in.Slug]) == 0 {
				continue
			}
			wanted[in.Slug] = true
			want := fmt.Sprint(in.Url, in.ApiKey, in.UpdatedAt.UnixNano())
			if s := servers[in.Slug]; s != nil && s.running != want {
				halt(in.Slug)
			}
			e := Evolution{URL: in.Url, Key: in.ApiKey}
			s := servers[in.Slug]
			if s == nil {
				listening, cancel := context.WithCancel(ctx)
				s = &server{running: want, stop: cancel, done: make(chan struct{}), nums: &numbers{}}
				servers[in.Slug] = s
				done, nums := s.done, s.nums
				nums.set(enabled[in.Slug])
				go func() {
					defer close(done)
					r.listen(listening, e, nums)
				}()
			}
			s.nums.set(enabled[in.Slug])

			// The instances, now and then, and at once when the numbers change.
			if now := strings.Join(keys[in.Slug], ","); time.Since(s.checked) >= check || now != s.seen {
				s.problems = r.check(ctx, q, e, enabled[in.Slug])
				s.checked, s.seen = time.Now(), now
			}
		}
		for slug := range servers {
			if !wanted[slug] {
				halt(slug)
			}
		}

		// What the page shows of each number.
		for _, w := range list {
			listening, problem := false, ""
			if s := servers[w.Integration]; w.Enabled && s != nil {
				up, socketErr := s.nums.socket()
				listening, problem = up, cmp.Or(socketErr, s.problems[w.Slug])
			}
			if w.Listening != listening || w.LastError != problem {
				q.WhatsappListening(ctx, db.WhatsappListeningParams{Slug: w.Slug, Listening: listening, LastError: problem})
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(rescan):
		}
	}
}

// check reads the instances of the numbers, keeps their state, and makes
// them send what the numbers want. It returns the problems of each number.
func (r *Runner) check(ctx context.Context, q *db.Queries, e Evolution, enabled map[string]db.Whatsapp) map[string]string {
	problems := map[string]string{}
	all, err := e.Instances(ctx)
	if err != nil {
		for _, w := range enabled {
			problems[w.Slug] = "reading the instances: " + clean(err.Error())
		}
		return problems
	}
	for _, w := range enabled {
		i := slices.IndexFunc(all, func(i Instance) bool { return i.ID == w.InstanceID })
		if i < 0 {
			problems[w.Slug] = "the instance is no longer in Evolution Go"
			continue
		}
		in := all[i]
		if in.Token != w.Token || in.Connected != w.Connected || in.Phone() != w.Phone {
			q.WhatsappInstance(ctx, db.WhatsappInstanceParams{Slug: w.Slug, Token: in.Token, Connected: in.Connected, Phone: in.Phone()})
		}
		if changed, err := e.Ensure(ctx, in, Categories(w.Kinds)); err != nil {
			problems[w.Slug] = "turning on its events: " + clean(err.Error())
		} else if changed {
			log.Printf("whatsapp %s: instance %s now sends %v on the WebSocket too", w.Slug, in.Name, Categories(w.Kinds))
		}
	}
	return problems
}

// listen keeps the WebSocket open, and opens it again when it closes.
func (r *Runner) listen(ctx context.Context, e Evolution, nums *numbers) {
	q := db.New(r.Pool)
	backoff := time.Second
	for {
		started := time.Now()
		err := r.session(ctx, q, e, nums)
		if ctx.Err() != nil {
			return
		}
		log.Printf("whatsapp: %v", err)
		nums.setSocket(false, clean(err.Error()))
		if time.Since(started) > maxBackoff {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// session listens on one WebSocket, until it fails.
func (r *Runner) session(ctx context.Context, q *db.Queries, e Evolution, nums *numbers) error {
	query := url.Values{"token": {e.Key}}                                                                 // without an instance: the broadcast
	address := "ws" + strings.TrimPrefix(strings.TrimRight(e.URL, "/"), "http") + "/ws?" + query.Encode() // https: wss
	dial, cancel := context.WithTimeout(ctx, 30*time.Second)
	conn, resp, err := websocket.Dial(dial, address, nil)
	cancel()
	if err != nil {
		if resp != nil {
			return fmt.Errorf("opening the WebSocket: Evolution Go answered %s", resp.Status)
		}
		return fmt.Errorf("opening the WebSocket: %w", errors.Unwrap(err))
	}
	defer conn.CloseNow()
	conn.SetReadLimit(readLimit)
	nums.setSocket(true, "")

	// A ping keeps proxies from closing it, and finds out when it is gone.
	alive, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		for {
			select {
			case <-alive.Done():
				return
			case <-time.After(keepAlive):
			}
			ping, cancel := context.WithTimeout(alive, 10*time.Second)
			err := conn.Ping(ping)
			cancel()
			if err != nil {
				conn.CloseNow()
				return
			}
		}
	}()
	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("the WebSocket closed: %w", err)
		}
		if err := r.handle(ctx, q, e, nums, b); err != nil {
			return err
		}
	}
}

// handle turns a message of the WebSocket into an event, if it is of a number
// and of a kind the number wants.
func (r *Runner) handle(ctx context.Context, q *db.Queries, e Evolution, nums *numbers, b []byte) error {
	var m struct{ Payload string }
	var p struct {
		Event      string
		InstanceID string `json:"instanceId"`
		Data       json.RawMessage
	}
	if json.Unmarshal(b, &m) != nil || json.Unmarshal([]byte(m.Payload), &p) != nil {
		log.Printf("whatsapp: a message that isn't an event: %.200s", b)
		return nil
	}
	w, ok := nums.get(p.InstanceID)
	if !ok {
		return nil // another instance's
	}
	if up, says := connection(p.Event); says {
		q.WhatsappConnected(ctx, db.WhatsappConnectedParams{Slug: w.Slug, Connected: up})
	}
	if p.Event == "GroupInfo" {
		r.groupChanged(w, p.Data)
	}
	kind, fields := Parse(w.Slug, p.Event, p.Data)
	if kind == "" || !slices.Contains(w.Kinds, kind) {
		return nil
	}
	if p.Event == "Message" {
		var m struct{ Message json.RawMessage }
		json.Unmarshal(p.Data, &m)
		_, inlined := inline(m.Message)
		r.group(ctx, e, w, fields)
		r.media(ctx, q, e, w, fields, inlined)
	}
	Lean(fields)
	text := Context(p.Event, len(p.Data), fields)
	_, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "whatsapp." + w.Slug + "." + kind, Source: "whatsapp:" + w.Slug, Context: clean(text),
	})
	if err != nil {
		return fmt.Errorf("creating the event: %w", err)
	}
	return q.WhatsappHeard(ctx, w.Slug)
}

// clean drops NUL, which Postgres text can't hold.
func clean(s string) string { return strings.ReplaceAll(s, "\x00", "") }

// sendAll sends the events whatsapp.<slug>.send, as they come: those of a
// number in order, and each number apart, so a long video of one doesn't
// hold the messages of another.
func (r *Runner) sendAll(ctx context.Context) {
	q := db.New(r.Pool)
	for {
		due, err := q.DueWhatsappSends(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("whatsapp: %v", err)
		}
		var numbers []string
		queue := map[string][]db.DueWhatsappSendsRow{}
		for _, d := range due {
			if queue[d.Slug] == nil {
				numbers = append(numbers, d.Slug)
			}
			queue[d.Slug] = append(queue[d.Slug], d)
		}
		var wg sync.WaitGroup
		for _, slug := range numbers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for _, d := range queue[slug] {
					if ctx.Err() != nil {
						return
					}
					r.sendOne(ctx, q, d)
				}
			}()
		}
		wg.Wait()
		select {
		case <-ctx.Done():
			return
		case <-time.After(sendEvery):
		}
	}
}

// sendOne sends an event and keeps how it went.
func (r *Runner) sendOne(ctx context.Context, q *db.Queries, d db.DueWhatsappSendsRow) {
	reason, err := r.send(ctx, q, d)
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		q.WhatsappSent(ctx, db.WhatsappSentParams{EventID: d.EventID, WhatsappSlug: d.Slug, Reason: &reason})
		return
	}
	log.Printf("whatsapp %s: sending event %s: %v", d.Slug, d.EventID, err)
	var mistake Mistake
	var unsure Unsure
	status, failed := q.WhatsappSendFailed(ctx, db.WhatsappSendFailedParams{
		EventID: d.EventID, WhatsappSlug: d.Slug, Reason: ptr(clean(err.Error())),
		Final: errors.As(err, &mistake) || errors.As(err, &unsure),
	})
	if failed == nil && status == "pending" {
		r.gaveUp(ctx, q, d, err)
	}
}

const sendEvery = 2 * time.Second

func ptr(s string) *string { return &s }

// Outgoing is what an event whatsapp.<slug>.send asks to send: a text, or
// a file of the files or at a URL, with a caption.
type Outgoing struct {
	To, Number, Chat string
	Text             string
	File             string // a path in the files
	URL              string // a public URL of the media
	Type             string // image, video, audio or document; guessed if empty
	Caption          string // the text, if empty
	Filename         string // how the receiver sees a document
}

// MediaTypes are how a media can go: as a photo, a video, an audio (a voice
// note) or a document, which is any file.
var MediaTypes = []string{"image", "video", "audio", "document"}

// sendAs is how a file of that media type goes, as Evolution Go takes them:
// images in JPEG, PNG or WebP, videos in MP4, any audio, and documents.
func sendAs(mediaType string) string {
	mediaType, _, _ = strings.Cut(mediaType, ";")
	switch mediaType = strings.TrimSpace(mediaType); {
	case mediaType == "image/jpeg" || mediaType == "image/png" || mediaType == "image/webp":
		return "image"
	case mediaType == "video/mp4":
		return "video"
	case strings.HasPrefix(mediaType, "audio/"):
		return "audio"
	}
	return "document"
}

// Mistake is why an event can't be sent as it is: trying again won't fix it.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// Unsure is why Nexus can't tell whether an event was sent: Evolution Go
// took it and didn't answer in time, and may still send it. Trying again
// could send it twice, so it isn't tried again.
type Unsure string

func (u Unsure) Error() string { return string(u) }

// unsure says whether a failed call may have sent the message anyway: a
// proxy in front of Evolution Go gave up waiting for it (504, 524), or
// Nexus did.
func unsure(status int, err error) bool {
	var timeout interface{ Timeout() bool }
	return status == http.StatusGatewayTimeout || status == 524 ||
		errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout()
}

// Unsent is the kind of the event that tells an agent that its message did
// not go: whatsapp.<slug>.send_failed, directed to it.
const Unsent = "send_failed"

// gaveUp tells the agent that asked for a message that it did not go, since
// to the agent an event it created was a message sent.
func (r *Runner) gaveUp(ctx context.Context, q *db.Queries, d db.DueWhatsappSendsRow, why error) {
	agent, ok := strings.CutPrefix(d.Source, "agent:")
	if !ok {
		return // a person's or a sentinel's: the event's page shows it
	}
	was := d.Context
	if len(was) > 300 {
		was = strings.ToValidUTF8(was[:300], "") + "…"
	}
	dedupe := fmt.Sprintf("unsent:%s:%d", d.EventID, d.Attempts+1)
	_, err := q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "whatsapp." + d.Slug + "." + Unsent, Source: "nexus", Agents: []string{agent},
		ParentIds: []string{d.EventID}, Dedupe: &dedupe,
		Context: clean(gaveUpText(d, why, was)),
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
		log.Printf("whatsapp %s: telling %s that event %s did not go: %v", d.Slug, agent, d.EventID, err)
	}
}

// sendFailed is what a call to send that got no answer means: if Nexus
// stopped waiting, Evolution Go may still send it.
func sendFailed(err error) error {
	if unsure(0, err) {
		return Unsure("Evolution Go didn't answer in time, and may still send it: " + err.Error())
	}
	return err
}

// gaveUpText tells the agent its message didn't go, or that it may yet.
func gaveUpText(d db.DueWhatsappSendsRow, why error, was string) string {
	var unsure Unsure
	if errors.As(why, &unsure) {
		return fmt.Sprintf("Your WhatsApp message of event %s may or may not have been sent: %s. It was: %q. "+
			"Nexus doesn't try it again, so it doesn't go twice: if it arrives, an event whatsapp.%s.sent with it comes. "+
			"Before you emit it again, wait for that, or ask whether it arrived.", d.EventID, why, was, d.Slug)
	}
	return fmt.Sprintf("Your WhatsApp message of event %s was NOT sent, and nobody received it: %s. It was: %q. "+
		"If it still matters, emit whatsapp.%s.send again, fixing what that says; if you told someone it was sent, it wasn't.",
		d.EventID, why, was, d.Slug)
}

// Address reads what an event whatsapp.<slug>.send asks to send, its
// context as a text or an Outgoing, and finds whom it goes to. Without to,
// it goes to the chat of the message it answers: the nearest message of the
// number among those it follows from. What is wrong with it is a Mistake.
func Address(ctx context.Context, q *db.Queries, slug, context string, parents []string) (out Outgoing, to string, err error) {
	out = Outgoing{Text: context}
	var in Outgoing
	if json.Unmarshal([]byte(context), &in) == nil && (in.Text != "" || in.File != "" || in.URL != "") {
		out = in
	}
	to = cmp.Or(out.To, out.Number, out.Chat)
	media := out.File != "" || out.URL != ""
	switch {
	case !media && strings.TrimSpace(out.Text) == "":
		return out, "", Mistake("the event has no text nor file to send")
	case out.File != "" && out.URL != "":
		return out, "", Mistake("send a file or a url, not both")
	case out.Type != "" && !slices.Contains(MediaTypes, out.Type):
		return out, "", Mistake("type is one of " + strings.Join(MediaTypes, ", "))
	case out.URL != "" && !strings.HasPrefix(out.URL, "https://") && !strings.HasPrefix(out.URL, "http://"):
		return out, "", Mistake("url starts with http:// or https://")
	}
	if to != "" {
		return out, to, nil
	}
	messages, err := q.ParentMessages(ctx, db.ParentMessagesParams{Ids: parents, Source: "whatsapp:" + slug})
	if err != nil {
		return out, "", err
	}
	var chats []string
	for _, p := range messages {
		if p.Depth != messages[0].Depth {
			break // only the nearest: what came before those is another matter
		}
		var m struct{ Chat string }
		if json.Unmarshal([]byte(p.Context), &m) == nil && m.Chat != "" && !slices.Contains(chats, m.Chat) {
			chats = append(chats, m.Chat)
		}
	}
	switch len(chats) {
	case 0:
		return out, "", Mistake(`it answers no message of this number: say whom it goes to, as {"to": "<number with country code, or chat>", "text": "..."}, or with "file" and "caption" in place of "text"`)
	case 1:
		return out, chats[0], nil
	}
	return out, "", Mistake(fmt.Sprintf(`it follows from messages of %d chats: send {"to": "<chat>", "text": "..."}`, len(chats)))
}

// send sends one event, to whom Address says.
func (r *Runner) send(ctx context.Context, q *db.Queries, d db.DueWhatsappSendsRow) (string, error) {
	out, to, err := Address(ctx, q, d.Slug, d.Context, d.ParentIds)
	if err != nil {
		return "", err
	}
	e := Evolution{URL: d.Url, Key: d.ApiKey}
	var status int
	var answer []byte
	switch {
	case out.File != "":
		f, err := (files.Files{Store: r.Files}).Open(ctx, out.File)
		if errors.Is(err, files.ErrNotFound) {
			return "", Mistake(out.File + ": " + err.Error())
		} else if err != nil {
			return "", fmt.Errorf("reading %s: %w", out.File, err)
		}
		defer f.Close()
		status, answer, err = e.Upload(ctx, "/send/media", d.Token, map[string]string{
			"number": to, "type": cmp.Or(out.Type, sendAs(f.Type)), "caption": cmp.Or(out.Caption, out.Text),
			"filename": cmp.Or(out.Filename, pathpkg.Base(out.File)),
		}, pathpkg.Base(out.File), f, f.Size)
		if err != nil {
			return "", sendFailed(err)
		}
	case out.URL != "":
		name := pathpkg.Base(strings.SplitN(strings.SplitN(out.URL, "?", 2)[0], "#", 2)[0])
		body, _ := json.Marshal(map[string]string{
			"number": to, "url": out.URL, "type": cmp.Or(out.Type, sendAs(files.TypeOf(name, nil))),
			"caption": cmp.Or(out.Caption, out.Text), "filename": cmp.Or(out.Filename, name),
		})
		if status, answer, err = e.Do(ctx, "POST", "/send/media", d.Token, body); err != nil {
			return "", sendFailed(err)
		}
	default:
		body, _ := json.Marshal(map[string]string{"number": to, "text": out.Text})
		if status, answer, err = e.Do(ctx, "POST", "/send/text", d.Token, body); err != nil {
			return "", sendFailed(err)
		}
	}
	if status/100 != 2 && unsure(status, nil) {
		return "", Unsure(fmt.Sprintf("Evolution Go took it and didn't answer in time (%d): it may still send it", status))
	} else if status/100 != 2 {
		return "", fmt.Errorf("Evolution Go answered %d: %.300s", status, answer)
	}
	var sent struct {
		Data struct{ Info struct{ ID string } }
	}
	json.Unmarshal(answer, &sent)
	reason := "sent to " + to
	if id := sent.Data.Info.ID; id != "" {
		reason += ", as " + id
	}
	return reason, nil
}

// media keeps the media of a message in the files, and says where it is in
// the event: the one Evolution Go put in the message, in base64, or else
// downloaded. Audio is transcribed too, if a provider transcribes.
func (r *Runner) media(ctx context.Context, q *db.Queries, e Evolution, w db.Whatsapp, fields map[string]any, inlined string) {
	message, _ := fields["message"].(json.RawMessage)
	message, _, _ = child(message) // the HD version of a video, or a photo of an album, is inside
	part, fileName := mediaOf(message)
	if part == "" {
		return
	}
	if r.Files == nil {
		fields["file_error"] = "file storage isn't set up, so the media wasn't kept"
		return
	}
	var mediaType string
	var data []byte
	var err error
	if inlined != "" {
		mediaType = mimeOf(message, part)
		data, err = base64.StdEncoding.DecodeString(inlined)
		if err != nil {
			fields["file_error"] = "reading the media in the message: " + clean(err.Error())
			return
		}
	} else if mediaType, data, err = e.Download(ctx, w.Token, message); err != nil {
		fields["file_error"] = "downloading the media: " + clean(err.Error())
		return
	}
	id, _ := fields["id"].(string)
	path := fmt.Sprintf("files/whatsapp/%s/%s/%s.%s", w.Slug, time.Now().Format("2006-01-02"), safeName(cmp.Or(id, fmt.Sprint(time.Now().UnixNano()))), extension(mediaType, fileName))
	_, err = r.Files.Put(ctx, path, files.File{Content: data, Author: "whatsapp:" + w.Slug, Type: mediaType})
	if err != nil && !errors.Is(err, files.ErrChanged) { // changed: it was kept before
		fields["file_error"] = "keeping the media: " + clean(err.Error())
		return
	}
	fields["file"], fields["file_type"], fields["file_size"] = path, mediaType, len(data)
	switch part {
	case "audioMessage":
		r.transcribe(ctx, q, path, data, fields)
	case "videoMessage":
		fields["file_note"] = "fs_see and fs_look take images, and not videos."
	default:
		fields["file_note"] = "See it with fs_see, or ask about it with fs_look."
	}
}

// ErrMedia says that the media of a message wasn't fetched, and then why.
var ErrMedia = errors.New("the media wasn't fetched")

// Refetch fetches again the media of a message that arrived and has none in
// the files: one whose download failed, or one that an older Nexus left out,
// like the HD version of a video. It keeps the media, writes where it is in
// the event, and returns what the event now says of the file. An event that
// has its file is left as it is. It asks the server of the number the
// message arrived by.
func (r *Runner) Refetch(ctx context.Context, id string) (map[string]any, error) {
	q := db.New(r.Pool)
	event, err := q.GetEvent(ctx, id)
	if err != nil {
		return nil, err
	}
	slug, ok := strings.CutPrefix(event.Source, "whatsapp:")
	var raw map[string]json.RawMessage
	if !ok || json.Unmarshal([]byte(event.Context), &raw) != nil || len(raw["message"]) == 0 {
		return nil, Mistake("the event isn't a message that arrived by WhatsApp, or Nexus didn't keep the message whole: there is nothing to fetch its media with")
	}
	fields := map[string]any{}
	for k, v := range raw {
		fields[k] = v
	}
	about := func() map[string]any {
		out := map[string]any{}
		for _, k := range []string{"file", "file_type", "file_size", "file_note", "transcript", "transcript_error", "part_of", "note"} {
			if v, ok := fields[k]; ok {
				out[k] = v
			}
		}
		return out
	}
	if _, kept := fields["file"]; kept {
		return about(), nil
	}
	inner, parent, how := child(raw["message"])
	if part, _ := mediaOf(inner); part == "" {
		return nil, Mistake("the message of the event has no media")
	}
	w, err := q.GetWhatsapp(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, Mistake("the number " + slug + ", which the message arrived by, is no longer in Nexus")
	} else if err != nil {
		return nil, err
	}
	server, err := q.GetIntegration(ctx, w.Integration)
	if err != nil {
		return nil, err
	}
	e := Evolution{URL: server.Url, Key: server.ApiKey}
	var name string // media names its file by the message's id
	json.Unmarshal(raw["id"], &name)
	fields["id"] = name
	delete(fields, "file_error")
	r.media(ctx, q, e, w, fields, "")
	if why, failed := fields["file_error"].(string); failed {
		return nil, fmt.Errorf("%w: %s", ErrMedia, why)
	}
	partOf(fields, parent, how)
	Lean(fields)
	err = q.SetEventContext(ctx, db.SetEventContextParams{ID: id, Context: clean(Context("Message", len(event.Context), fields))})
	return about(), err
}

func (r *Runner) transcribe(ctx context.Context, q *db.Queries, path string, audio []byte, fields map[string]any) {
	p, model, err := provider.Transcriber(ctx, q)
	switch {
	case err != nil:
		fields["transcript_error"] = clean(err.Error())
	case p == nil:
		fields["transcript_error"] = "no provider transcribes audio: add one of the kind Groq"
	default:
		text, err := provider.Transcribe(ctx, *p, model, pathpkg.Base(path), audio)
		if err != nil {
			fields["transcript_error"] = clean(err.Error())
		} else {
			fields["transcript"] = text
			r.keepTranscript(ctx, path, text)
		}
	}
}

// keepTranscript writes what an audio says beside it, as <audio>.md, so that
// it is found by the search of the files: an audio by itself says nothing
// there. It is only a help: if it fails, the event still has the text.
func (r *Runner) keepTranscript(ctx context.Context, path, text string) {
	if r.Files == nil || strings.TrimSpace(text) == "" {
		return
	}
	note := "---\ndescribes: " + path + "\nkind: transcrição de um áudio que chegou no WhatsApp, de outra pessoa\n---\n\n" + strings.TrimSpace(text) + "\n"
	who := files.Files{Store: r.Files, Agent: "whatsapp"}
	if _, err := who.Save(ctx, path+".md", []byte(note), ""); err != nil {
		log.Printf("whatsapp: keeping the transcript of %s: %v", path, err)
	}
}

// safeName keeps letters, digits, - and _ of a name.
func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 128 && (r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return r
		}
		return -1
	}, s)
}

// extension is the extension of a media's file: of its name, if it is a
// document, or of its type.
func extension(mediaType, fileName string) string {
	if ext := safeName(strings.TrimPrefix(pathpkg.Ext(fileName), ".")); ext != "" {
		return strings.ToLower(ext)
	}
	known := map[string]string{
		"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/gif": "gif",
		"audio/ogg": "ogg", "audio/mpeg": "mp3", "audio/mp4": "m4a", "audio/aac": "aac", "audio/wav": "wav",
		"video/mp4": "mp4", "video/3gpp": "3gp", "application/pdf": "pdf",
	}
	if ext, ok := known[strings.TrimSpace(mediaType)]; ok {
		return ext
	}
	return "bin"
}

// mimeOf is the type a message gives its media, without parameters.
func mimeOf(message json.RawMessage, part string) string {
	var parts map[string]struct{ Mimetype string }
	json.Unmarshal(message, &parts)
	mediaType, _, _ := strings.Cut(parts[part].Mimetype, ";")
	return cmp.Or(strings.TrimSpace(mediaType), "application/octet-stream")
}
