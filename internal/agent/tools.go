package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	pathpkg "path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"nexus/internal/browser"
	"nexus/internal/chatwoot"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/index"
	"nexus/internal/instagram"
	"nexus/internal/llm"
	"nexus/internal/phone"
	"nexus/internal/whatsapp"
)

var eventType = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`) // like the check in events

// turn is a turn's tools.
type turn struct {
	q          *db.Queries
	agent      string
	files      files.Files
	events     []db.Event       // the turn's events
	parents    []string         // their ids: they cause what the turn creates
	key        string           // of the call being run: what it creates, it creates once
	turnID     string           // the turn's, for what outlives the call
	handler    http.Handler     // the API, for nexus_api; nil if it isn't set up
	newSession bool             // the agent asked for one, for after the turn
	tools      toolset          // the tools the agent has in this turn
	index      *index.Index     // of what the files say; nil if it isn't set up
	browsers   *browser.Manager // nil if there are none
	phones     *phone.Manager   // nil if they aren't set up
	// background runs what outlives the turn, like a command in the
	// background; the runner waits for it before it stops.
	background func(func())
	// look asks the agent's model about an image or a PDF, apart.
	look    func(ctx context.Context, question, mediaType, name string, data []byte) (string, error)
	seen    []seenImage // the images the call being run put in the conversation
	sees    bool        // the agent's model took an image in this turn
	service bool        // the agent serves customers: see service.go
}

func newTurn(q *db.Queries, store files.Store, agent string, events []db.Event) *turn {
	t := &turn{q: q, agent: agent, files: files.Files{Store: store, Agent: agent}, background: func(f func()) { go f() }}
	t.take(events)
	return t
}

// take adds events to the turn.
func (t *turn) take(events []db.Event) {
	t.events = append(t.events, events...)
	for _, e := range events {
		t.parents = append(t.parents, e.ID)
	}
}

func (t *turn) source() string { return "agent:" + t.agent }

// call runs a tool and returns what to tell the model. Its mistakes are part
// of that; an error is a failure of ours, which fails the turn.
func (t *turn) call(ctx context.Context, call llm.ToolCall) (string, error) {
	tool := toolNamed(call.Function.Name)
	if tool == nil || !t.has(tool.name) {
		return fmt.Sprintf("error: there is no tool %q. Your tools are: %s.", call.Function.Name, t.tools.names()), nil
	}
	result, err := tool.run(ctx, t, call.Function.Arguments)
	var bad badArgs
	if errors.As(err, &bad) {
		return fmt.Sprintf("error: bad arguments for %s: %s. It takes: %s.", tool.name, bad.Error(), tool.takes()), nil
	}
	return result, err
}

// file turns the mistakes of a file tool into its result.
func (t *turn) file(result string, err error) (string, error) {
	var mistake files.Mistake
	if errors.As(err, &mistake) {
		return "error: " + err.Error(), nil
	}
	return result, err
}

func (t *turn) list(ctx context.Context, prefix string) (string, error) {
	list, err := t.files.List(ctx, prefix)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "no files", nil
	}
	var sb strings.Builder
	for _, f := range list {
		fmt.Fprintf(&sb, "%s (%d bytes)\n", f.Path, f.Size)
	}
	if len(list) == files.MaxList {
		sb.WriteString("There may be more: use a longer prefix.\n")
	}
	return sb.String(), nil
}

// read returns JSON, so that a file's content can't pass for something else.
// With lines, like "120-180", it returns only those, and says of how many.
func (t *turn) read(ctx context.Context, path, lines string) (string, error) {
	lines = strings.TrimSpace(lines)
	get := t.files.Read
	if lines != "" {
		get = t.files.Text // of a file too long to be read whole, a passage
	}
	f, err := get(ctx, path)
	if err != nil {
		return "", err
	}
	if lines == "" {
		return string(llm.JSON(struct {
			Version string `json:"version"`
			Author  string `json:"author"`
			Content string `json:"content"`
		}{f.Version, f.Author, string(f.Content)})), nil
	}
	a, b, both := strings.Cut(lines, "-")
	first, err1 := strconv.Atoi(strings.TrimSpace(a))
	last, err2 := first, error(nil)
	if both {
		last, err2 = strconv.Atoi(strings.TrimSpace(b))
	}
	if err1 != nil || err2 != nil || first < 1 || last < first {
		return fmt.Sprintf("error: lines is the first and the last line, like 120-180, counting from 1: %q isn't", lines), nil
	}
	all := strings.Split(strings.TrimSuffix(string(f.Content), "\n"), "\n")
	if first > len(all) {
		return fmt.Sprintf("error: %s has %d lines, so there is no line %d", path, len(all), first), nil
	}
	last = min(last, len(all))
	passage := strings.Join(all[first-1:last], "\n")
	if len(passage) > files.MaxSize {
		return fmt.Sprintf("error: lines %d-%d of %s have %d bytes, and up to %d come at once: ask for fewer", first, last, path, len(passage), files.MaxSize), nil
	}
	return string(llm.JSON(struct {
		Version string `json:"version"`
		Author  string `json:"author"`
		Lines   string `json:"lines"`
		Content string `json:"content"`
	}{f.Version, f.Author, fmt.Sprintf("%d-%d of %d", first, last, len(all)), passage})), nil
}

func (t *turn) emit(ctx context.Context, typ, text string, to []string) (string, error) {
	if !eventType.MatchString(typ) {
		return "error: invalid event_type: lowercase letters, digits, dots, dashes and underscores, like order.late", nil
	}
	if strings.HasPrefix(typ, "nexus.") {
		return "error: types that start with nexus. are for what Nexus itself tells: choose another", nil
	}
	if strings.HasPrefix(typ, "question.") {
		return "error: nothing was created: to ask, answer or close a question, use question_open and question_say", nil
	}
	if t.service {
		if why, err := t.mayEmit(ctx, typ, text, to); err != nil {
			return "", err
		} else if why != "" {
			return "error: " + why + ". Nothing was created or sent.", nil
		}
	}
	for _, slug := range to {
		if _, err := t.q.GetAgent(ctx, clean(slug)); errors.Is(err, pgx.ErrNoRows) {
			return fmt.Sprintf("error: there is no agent %q, so nothing was created", slug), nil
		} else if err != nil {
			return "", err
		}
	}
	// A number's or an account's other types are what it tells, not for an
	// agent to create: a mistyped send would go nowhere, and a made-up
	// message would look like one that arrived.
	for _, family := range []string{"whatsapp", "instagram", "chatwoot"} {
		rest, ok := strings.CutPrefix(typ, family+".")
		slug, kind, more := strings.Cut(rest, ".")
		if !ok || !more || kind == "send" {
			continue
		}
		var err error
		switch family {
		case "whatsapp":
			_, err = t.q.GetWhatsapp(ctx, slug)
		case "instagram":
			_, err = t.q.GetInstagram(ctx, slug)
		case "chatwoot":
			_, err = t.q.GetChatwoot(ctx, slug)
		}
		if err == nil {
			return fmt.Sprintf("error: %s.%s.%s is what %s tells, not for an agent to create; to send, emit %s.%s.send. Nothing was created.", family, slug, kind, slug, family, slug), nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}
	if number, ok := strings.CutPrefix(typ, "whatsapp."); ok && strings.HasSuffix(number, ".send") {
		// What can't be sent is said now, while the agent can still fix it:
		// to the agent, an event it created is a message that went.
		number = strings.TrimSuffix(number, ".send")
		if _, err := t.q.GetWhatsapp(ctx, number); errors.Is(err, pgx.ErrNoRows) {
			return fmt.Sprintf("error: there is no WhatsApp number %q here, so nothing was created or sent", number), nil
		} else if err != nil {
			return "", err
		}
		var mistake whatsapp.Mistake
		if _, _, err := whatsapp.Address(ctx, t.q, number, clean(text), t.parents); errors.As(err, &mistake) {
			return "error: " + mistake.Error() + ". Nothing was created or sent.", nil
		} else if err != nil {
			return "", err
		}
	}
	if account, ok := strings.CutPrefix(typ, "instagram."); ok && strings.HasSuffix(account, ".send") {
		// The same for Instagram.
		account = strings.TrimSuffix(account, ".send")
		if _, err := t.q.GetInstagram(ctx, account); errors.Is(err, pgx.ErrNoRows) {
			return fmt.Sprintf("error: there is no Instagram account %q here, so nothing was created or sent", account), nil
		} else if err != nil {
			return "", err
		}
		var mistake instagram.Mistake
		if _, err := instagram.Address(ctx, t.q, account, clean(text), t.parents); errors.As(err, &mistake) {
			return "error: " + mistake.Error() + ". Nothing was created or sent.", nil
		} else if err != nil {
			return "", err
		}
	}
	if inbox, ok := strings.CutPrefix(typ, "chatwoot."); ok && strings.HasSuffix(inbox, ".send") {
		// And for Chatwoot.
		inbox = strings.TrimSuffix(inbox, ".send")
		if _, err := t.q.GetChatwoot(ctx, inbox); errors.Is(err, pgx.ErrNoRows) {
			return fmt.Sprintf("error: there is no inbox of Chatwoot %q here, so nothing was created or sent", inbox), nil
		} else if err != nil {
			return "", err
		}
		var mistake chatwoot.Mistake
		if _, err := chatwoot.Address(ctx, t.q, inbox, clean(text), t.parents); errors.As(err, &mistake) {
			return "error: " + mistake.Error() + ". Nothing was created or sent.", nil
		} else if err != nil {
			return "", err
		}
	}
	var dedupe *string
	if t.key != "" {
		dedupe = &t.key
	}
	id, err := t.q.CreateEvent(ctx, db.CreateEventParams{
		EventType: typ, Context: clean(text), Agents: to, Source: t.source(), ParentIds: t.parents, Dedupe: dedupe,
	})
	if errors.Is(err, pgx.ErrNoRows) && dedupe != nil {
		// This very call already created it, before the turn was interrupted.
		id, err = t.q.EventByDedupe(ctx, t.key)
	}
	if err != nil {
		return "", err
	}
	return "ok, created event " + id, nil
}

// set changes what the agent has of an event, at once: set aside, it leaves
// the turn; done, it is finished whatever becomes of the turn.
func (t *turn) set(ctx context.Context, id string, status string, reason *string) (string, error) {
	n, err := t.q.SetDelivery(ctx, db.SetDeliveryParams{EventID: clean(id), Agent: t.agent, Status: status, Reason: reason})
	if err != nil {
		return "", err
	}
	if n == 0 { // also when there is no such event
		return fmt.Sprintf("error: event %q is not yours", id), nil
	}
	return "ok", nil
}

// seeable are the media fs_look takes.
var seeable = []string{"image/jpeg", "image/png", "image/gif", "image/webp", "application/pdf"}

func (t *turn) lookAt(ctx context.Context, path, question string) (string, error) {
	if t.look == nil {
		return "error: looking at files isn't set up", nil
	}
	if strings.TrimSpace(question) == "" {
		return "error: question is required", nil
	}
	f, err := t.files.Media(ctx, path)
	if err != nil {
		return "", err
	}
	mediaType, _, _ := strings.Cut(f.Type, ";")
	if !slices.Contains(seeable, mediaType) {
		return fmt.Sprintf("error: fs_look sees images (JPEG, PNG, GIF, WebP) and PDFs, and %s is %s", path, f.Type), nil
	}
	answer, err := t.look(ctx, question, mediaType, pathpkg.Base(path), f.Content)
	if err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		return "error: your model couldn't look at it: " + clean(err.Error()), nil
	}
	return answer, nil
}
