package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/llm"
)

// A question is what someone needs of someone else to go on: a doubt, a
// choice, an approval. It has a conversation of its own, and a status, so
// that nothing asked is lost among messages: it waits for one of the two
// until it is resolved or cancelled.

const (
	maxQuestions = 500 // of a listing
	maxTitle     = 200 // characters
	maxOptions   = 6
	maxOption    = 60 // characters
	maxAttached  = 10 // files of a message
	earlierSaid  = 6  // messages an agent is told again with a new one
)

// attached is a file of a message, as the chat's messages name them.
type attached struct {
	File            string `json:"file"`
	Name            string `json:"name,omitempty"`
	FileType        string `json:"file_type,omitempty"`
	FileSize        int64  `json:"file_size,omitempty"`
	Transcript      string `json:"transcript,omitempty"`
	TranscriptError string `json:"transcript_error,omitempty"`
	Note            string `json:"note,omitempty"`
}

// saying is what someone says in a question.
type saying struct {
	Text    string     `json:"text"`
	Files   []attached `json:"files"`
	Options []string   `json:"options"` // answers ready to be chosen
}

// check cleans what is said, and refuses what can't be. bare says that it
// may be nothing at all.
func (s *Server) checkSaying(ctx context.Context, in *saying, bare bool) error {
	in.Text = strings.TrimSpace(in.Text)
	switch {
	case utf8.RuneCountInString(in.Text) > maxNote:
		return fail(http.StatusBadRequest, fmt.Sprintf("text has up to %d characters", maxNote))
	case in.Text == "" && len(in.Files) == 0 && !bare:
		return fail(http.StatusBadRequest, "say something: text or files")
	case len(in.Files) > maxAttached:
		return fail(http.StatusBadRequest, fmt.Sprintf("a message has up to %d files", maxAttached))
	}
	var options []string
	for _, o := range in.Options {
		o = strings.Join(strings.Fields(o), " ")
		if utf8.RuneCountInString(o) > maxOption {
			return fail(http.StatusBadRequest, fmt.Sprintf("an option has up to %d characters: it is a button. Explain in the text", maxOption))
		}
		if o != "" && !slices.Contains(options, o) {
			options = append(options, o)
		}
	}
	if len(options) > maxOptions {
		return fail(http.StatusBadRequest, fmt.Sprintf("up to %d options", maxOptions))
	}
	in.Options = options
	for i := range in.Files {
		f := &in.Files[i]
		if !strings.HasPrefix(f.File, "files/") && !strings.HasPrefix(f.File, "memory/") {
			return fail(http.StatusBadRequest, fmt.Sprintf("%q is not a path in the files, like files/fotos/a.png", f.File))
		}
		if s.files.Store != nil {
			found, err := s.files.Store.List(ctx, f.File, 1)
			if err != nil {
				return err
			}
			if len(found) == 0 || found[0].Path != f.File {
				return fail(http.StatusBadRequest, fmt.Sprintf("there is no file %s", f.File))
			}
			f.FileSize = found[0].Size
		}
		if f.Name == "" {
			f.Name = path.Base(f.File)
		}
		if f.FileType == "" {
			f.FileType, _, _ = strings.Cut(mime.TypeByExtension(path.Ext(f.File)), ";")
		}
	}
	return nil
}

func numbered(id, letter, what string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(id)), letter+"-"), 10, 64)
	if err != nil {
		return 0, fail(http.StatusNotFound, "there is no such "+what)
	}
	return n, nil
}

func (s *Server) listQuestions(_ http.ResponseWriter, r *http.Request) (any, error) {
	in := db.ListQuestionsParams{MaxQuestions: maxQuestions}
	if v := r.URL.Query().Get("status"); v != "" {
		in.Status = &v
	}
	if v := r.URL.Query().Get("task"); v != "" {
		id, err := numbered(v, "T", "task")
		if err != nil {
			return nil, err
		}
		in.Task = &id
	}
	if v := r.URL.Query().Get("q"); v != "" {
		words := tsquery(v)
		in.Words = &words
		in.ID, _ = strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(v)), "Q-"), 10, 64)
	}
	return s.q.ListQuestions(r.Context(), in)
}

// question is one whole: with what was said, and its task if it has one.
func (s *Server) question(ctx context.Context, id int64) (any, error) {
	question, err := s.q.GetQuestion(ctx, id)
	if err != nil {
		return nil, err
	}
	messages, err := s.q.QuestionMessages(ctx, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"question": question, "messages": messages, "task": nil}
	if question.TaskID != nil {
		if out["task"], err = s.q.GetTask(ctx, *question.TaskID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Server) getQuestion(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := numbered(r.PathValue("id"), "Q", "question")
	if err != nil {
		return nil, err
	}
	return s.question(r.Context(), id)
}

func (s *Server) createQuestion(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Title string `json:"title"`
		To    string `json:"to"`   // a handle; for an agent, "" is the person its turn is about
		Task  string `json:"task"` // like T-12; optional
		saying
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	in.Title = strings.Join(strings.Fields(in.Title), " ")
	if in.Title == "" || utf8.RuneCountInString(in.Title) > maxTitle {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("title is required, and has up to %d characters", maxTitle))
	}
	// A title may be all there is to ask.
	if err := s.checkSaying(ctx, &in.saying, true); err != nil {
		return nil, err
	}
	by, err := s.handle(r)
	if err != nil {
		return nil, err
	}
	if in.To == "" && caller.Agent(ctx) != "" {
		in.To, err = s.q.LastPersonOf(ctx, caller.Parents(ctx))
		if errors.Is(err, pgx.ErrNoRows) {
			in.To, err = s.q.FirstPerson(ctx)
		}
		if err != nil {
			return nil, err
		}
	}
	if in.To == by {
		return nil, fail(http.StatusBadRequest, "a question is for someone else")
	}
	if _, err := s.q.GetProfile(ctx, in.To); errors.Is(err, pgx.ErrNoRows) {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("there is no profile %q to ask: GET /api/profiles lists them", in.To))
	} else if err != nil {
		return nil, err
	}
	var task *int64
	if in.Task != "" {
		id, err := numbered(in.Task, "T", "task")
		if err != nil {
			return nil, err
		}
		if _, err := s.q.GetTask(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return nil, fail(http.StatusBadRequest, "there is no task T-"+strconv.FormatInt(id, 10))
		} else if err != nil {
			return nil, err
		}
		task = &id
	}
	var question db.Question
	err = s.inTx(ctx, func(q *db.Queries) error {
		question, err = q.CreateQuestion(ctx, db.CreateQuestionParams{Title: in.Title, Asker: by, Asked: in.To, TaskID: task, ParentIds: caller.Parents(ctx)})
		if err != nil {
			return err
		}
		said, err := say(ctx, q, question, by, in.saying)
		if err != nil {
			return err
		}
		if err := holdTask(ctx, q, question); err != nil {
			return err
		}
		return tellQuestion(ctx, q, "new", question.Asked, question, by, &said)
	})
	if err != nil {
		return nil, err
	}
	return s.question(ctx, question.ID)
}

// sayInQuestion says something in a question: it is the other one's turn
// then. What a person says in a closed one opens it again.
func (s *Server) sayInQuestion(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in saying
	return s.changeQuestion(r, &in, func() (string, error) { return "waiting", s.checkSaying(r.Context(), &in, false) }, &in)
}

// closeQuestion ends a question, with a last word if there is one. Whoever
// opened it closes it, and a person may close any.
func (s *Server) closeQuestion(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Status string `json:"status"` // resolved or cancelled
		saying
	}
	return s.changeQuestion(r, &in, func() (string, error) {
		if in.Status != "resolved" && in.Status != "cancelled" {
			return "", fail(http.StatusBadRequest, "status is resolved or cancelled")
		}
		if len(in.Options) > 0 {
			return "", fail(http.StatusBadRequest, "a question that closes has no options to choose")
		}
		return in.Status, s.checkSaying(r.Context(), &in.saying, true)
	}, &in.saying)
}

func (s *Server) changeQuestion(r *http.Request, in any, check func() (status string, err error), what *saying) (any, error) {
	ctx := r.Context()
	id, err := numbered(r.PathValue("id"), "Q", "question")
	if err != nil {
		return nil, err
	}
	if err := read(r, in); err != nil {
		return nil, err
	}
	status, err := check()
	if err != nil {
		return nil, err
	}
	by, err := s.handle(r)
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, func(q *db.Queries) error {
		old, err := q.LockQuestion(ctx, id)
		if err != nil {
			return err
		}
		if caller.Agent(ctx) != "" {
			switch {
			case by != old.Asker && by != old.Asked:
				return fail(http.StatusForbidden, fmt.Sprintf("Q-%d is between %s and %s", id, old.Asker, old.Asked))
			case old.Status != "waiting":
				return fail(http.StatusConflict, fmt.Sprintf("Q-%d is %s already: open another if you need something else", id, old.Status))
			case status != "waiting" && by != old.Asker:
				return fail(http.StatusForbidden, fmt.Sprintf("Q-%d is closed by who opened it, %s, or by a person: say your answer in it", id, old.Asker))
			}
		} else if status != "waiting" && old.Status != "waiting" {
			return fail(http.StatusConflict, "it is closed already")
		}
		next := db.SetQuestionParams{ID: id, Status: status}
		if status == "waiting" {
			next.WaitingFor, err = speaksNext(ctx, q, old, by)
			if err != nil {
				return err
			}
		} else {
			next.ClosedBy = by
		}
		question, err := q.SetQuestion(ctx, next)
		if err != nil {
			return err
		}
		var said *db.QuestionMessage
		if what.Text != "" || len(what.Files) > 0 {
			m, err := say(ctx, q, question, by, *what)
			if err != nil {
				return err
			}
			said = &m
		}
		if status == "waiting" {
			if old.Status != "waiting" {
				if err := holdTask(ctx, q, question); err != nil {
					return err
				}
			}
			return tellQuestion(ctx, q, "said", question.WaitingFor, question, by, said)
		}
		if err := freeTask(ctx, q, question); err != nil {
			return err
		}
		if err := tellQuestion(ctx, q, status, question.Asker, question, by, said); err != nil {
			return err
		}
		if status == "resolved" && said == nil {
			return nil // who was asked has nothing to do about it
		}
		return tellQuestion(ctx, q, status, question.Asked, question, by, said)
	})
	if err != nil {
		return nil, err
	}
	return s.question(ctx, id)
}

// speaksNext is whom a question waits for after by spoke in it: the other
// one. A person who comes in from outside speaks to the agent in it.
func speaksNext(ctx context.Context, q *db.Queries, question db.Question, by string) (string, error) {
	switch by {
	case question.Asker:
		return question.Asked, nil
	case question.Asked:
		return question.Asker, nil
	}
	asked, err := q.GetProfile(ctx, question.Asked)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if asked.Kind == "agent" {
		return question.Asked, nil
	}
	return question.Asker, nil
}

func say(ctx context.Context, q *db.Queries, question db.Question, by string, what saying) (db.QuestionMessage, error) {
	if what.Files == nil {
		what.Files = []attached{}
	}
	if what.Options == nil {
		what.Options = []string{}
	}
	return q.AddQuestionMessage(ctx, db.AddQuestionMessageParams{
		QuestionID: question.ID, Author: by, Text: what.Text, Files: llm.JSON(what.Files), Options: what.Options,
	})
}

// The task of a question that its owner opened waits for the answer: who
// does it can't go on. One that someone else asks about isn't held.

func holds(question db.Question) string {
	return fmt.Sprintf("Q-%d: %s", question.ID, question.Title)
}

func moveTask(ctx context.Context, q *db.Queries, task db.Task, status, waitingFor string) error {
	position := task.Position
	if status != task.Status {
		var err error
		if position, err = q.LastPosition(ctx, status); err != nil {
			return err
		}
	}
	_, err := q.UpdateTask(ctx, db.UpdateTaskParams{
		ID: task.ID, Title: task.Title, Body: task.Body, Status: status, WaitingFor: waitingFor, Owner: task.Owner, Result: task.Result, Position: position,
	})
	return err
}

func holdTask(ctx context.Context, q *db.Queries, question db.Question) error {
	if question.TaskID == nil {
		return nil
	}
	task, err := q.GetTask(ctx, *question.TaskID)
	if err != nil || task.Status == "done" || task.Status == "waiting" || task.Owner != question.Asker {
		return err
	}
	return moveTask(ctx, q, task, "waiting", holds(question))
}

// freeTask lets the task of a closed question go on, unless it waits for
// something else.
func freeTask(ctx context.Context, q *db.Queries, question db.Question) error {
	if question.TaskID == nil {
		return nil
	}
	task, err := q.GetTask(ctx, *question.TaskID)
	if err != nil || task.Status != "waiting" || task.WaitingFor != holds(question) {
		return err
	}
	switch other, err := q.QuestionHoldingTask(ctx, db.QuestionHoldingTaskParams{TaskID: question.TaskID, Asker: task.Owner}); {
	case err == nil:
		return moveTask(ctx, q, task, "waiting", holds(other))
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	return moveTask(ctx, q, task, "doing", "")
}

// tellQuestion says to one of the two in a question what the other did in
// it: an event question.<handle>.<kind>. An agent's wakes it, with what it
// needs to go on from there: the task, and what was said before. A person's
// is what their devices notify. Nobody is told of what they did themselves.
func tellQuestion(ctx context.Context, q *db.Queries, kind, to string, question db.Question, by string, said *db.QuestionMessage) error {
	if to == by {
		return nil
	}
	profile, err := q.GetProfile(ctx, to)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // an agent that was deleted
	} else if err != nil {
		return err
	}
	type line struct {
		By   string `json:"by"`
		Text string `json:"text"`
	}
	about := struct {
		Question string          `json:"question"`
		Title    string          `json:"title"`
		Status   string          `json:"status"`
		Asker    string          `json:"asker"`
		Asked    string          `json:"asked"`
		By       string          `json:"by"`
		Text     string          `json:"text"`
		Files    json.RawMessage `json:"files,omitempty"`
		Options  []string        `json:"options,omitempty"`
		Task     any             `json:"task,omitempty"`
		Earlier  []line          `json:"earlier,omitempty"` // the oldest first
		Next     string          `json:"next,omitempty"`
	}{Question: fmt.Sprintf("Q-%d", question.ID), Title: question.Title, Status: question.Status, Asker: question.Asker, Asked: question.Asked, By: by}
	if said != nil {
		about.Text, about.Options = said.Text, said.Options
		if string(said.Files) != "[]" {
			about.Files = said.Files
		}
	}
	event := db.CreateEventParams{EventType: "question." + to + "." + kind, Source: "user", Person: by, ParentIds: slices.Clone(caller.Parents(ctx))}
	if agent := caller.Agent(ctx); agent != "" {
		event.Source, event.Person = "agent:"+agent, ""
	}
	if profile.Kind == "agent" {
		event.Agents = []string{to}
		if to == question.Asker {
			// What it does next still answers whoever it opened this for.
			for _, id := range question.ParentIds {
				if !slices.Contains(event.ParentIds, id) {
					event.ParentIds = append(event.ParentIds, id)
				}
			}
		}
		if question.TaskID != nil {
			task, err := q.GetTask(ctx, *question.TaskID)
			if err != nil {
				return err
			}
			about.Task = map[string]string{"task": fmt.Sprintf("T-%d", task.ID), "title": task.Title, "body": task.Body, "status": task.Status, "owner": task.Owner}
		}
		messages, err := q.QuestionMessages(ctx, question.ID)
		if err != nil {
			return err
		}
		if said != nil {
			messages = messages[:len(messages)-1]
		}
		for i, m := range messages {
			if i == 0 || i >= len(messages)-earlierSaid {
				about.Earlier = append(about.Earlier, line{m.Author, brief(m.Text, 1500)})
			}
		}
		switch {
		case question.Status == "cancelled":
			about.Next = "It was cancelled: don't go on with what it was for, unless you were told otherwise."
		case question.Status == "resolved":
			about.Next = "It is closed: go on with what waited for it."
		case to == question.Asker:
			about.Next = fmt.Sprintf("Go on with what waited for this. When it is settled, close it with question_say, id %s and close resolved. To say something more, question_say too, not emit.", about.Question)
		default:
			about.Next = fmt.Sprintf("Answer in it with question_say and id %s, not with emit.", about.Question)
		}
	}
	event.Context = string(llm.JSON(about))
	_, err = q.CreateEvent(ctx, event)
	return err
}

// dropQuestions cancels the open questions of an agent that is being deleted.
func dropQuestions(ctx context.Context, q *db.Queries, slug, by string) error {
	cancelled, err := q.CancelQuestionsOf(ctx, db.CancelQuestionsOfParams{Handle: slug, By: by})
	if err != nil {
		return err
	}
	for _, question := range cancelled {
		if err := freeTask(ctx, q, question); err != nil {
			return err
		}
		other := question.Asker
		if other == slug {
			other = question.Asked
		}
		if err := tellQuestion(ctx, q, "cancelled", other, question, by, nil); err != nil {
			return err
		}
	}
	return nil
}

// brief cuts a long text.
func brief(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + "…"
	}
	return s
}
