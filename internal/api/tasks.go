package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/llm"
)

const (
	maxTasks = 500 // of a listing
	maxBio   = 500 // characters
	maxNote  = 10_000
)

// handle is the profile that calls: an agent's slug, or the handle of the
// person logged in. An API token acts as the first person.
func (s *Server) handle(r *http.Request) (string, error) {
	if agent := caller.Agent(r.Context()); agent != "" {
		return agent, nil
	}
	handle, err := s.q.HandleBySession(r.Context(), sessionHash(r))
	if errors.Is(err, pgx.ErrNoRows) {
		handle, err = s.q.FirstPerson(r.Context())
	}
	return handle, err
}

func (s *Server) listProfiles(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListProfiles(r.Context())
}

// saveProfile changes what a profile shows of itself: its name, a line about
// it, its mark, and a photo to show instead of the mark. A person changes
// any profile; an agent, all of its own.
func (s *Server) saveProfile(_ http.ResponseWriter, r *http.Request) (any, error) {
	handle := r.PathValue("handle")
	var in struct {
		Bio   string  `json:"bio"`
		Color *int32  `json:"color"` // 0 to 7, or null for the one its handle gives
		Mark  string  `json:"mark"`  // what its mark is drawn from; "" for its handle
		Name  *string `json:"name"`  // not given: as it is
		// Photo is the path of an image in the files to make its photo from;
		// "" for none, and not given for the one it has.
		Photo *string `json:"photo"`
		// Language is what Nexus shows a person in, and what an agent
		// writes in: en or pt-BR. Not given: as it is.
		Language *string `json:"language"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if agent := caller.Agent(r.Context()); agent != "" && agent != handle {
		return nil, fail(http.StatusForbidden, "an agent changes its own profile, not another's")
	}
	if in.Name != nil {
		*in.Name = strings.Join(strings.Fields(*in.Name), " ")
	}
	switch {
	case utf8.RuneCountInString(in.Bio) > maxBio:
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("bio has up to %d characters", maxBio))
	case in.Color != nil && (*in.Color < 0 || *in.Color > 7):
		return nil, fail(http.StatusBadRequest, "color is a number from 0 to 7, or null")
	case len(in.Mark) > 64:
		return nil, fail(http.StatusBadRequest, "mark has up to 64 characters")
	case in.Name != nil && (*in.Name == "" || utf8.RuneCountInString(*in.Name) > 80):
		return nil, fail(http.StatusBadRequest, "name has from 1 to 80 characters")
	case in.Language != nil && *in.Language != "en" && *in.Language != "pt-BR":
		return nil, fail(http.StatusBadRequest, "language is en or pt-BR")
	}
	old, err := s.q.GetProfile(r.Context(), handle)
	if err != nil {
		return nil, err
	}
	language := old.Language
	if in.Language != nil {
		language = *in.Language
	}
	photo := old.Photo
	if in.Photo != nil && *in.Photo != old.Photo {
		photo = strings.TrimSpace(*in.Photo)
		if photo != "" {
			if photo, err = s.avatar(r.Context(), r, handle, old.Kind, photo); err != nil {
				return nil, err
			}
		}
	}
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		if in.Name != nil && *in.Name != old.Name {
			var err error
			if old.Kind == "agent" {
				err = q.RenameAgent(r.Context(), db.RenameAgentParams{Slug: handle, Name: *in.Name})
			} else {
				err = q.RenamePerson(r.Context(), db.RenamePersonParams{Handle: handle, Name: *in.Name})
			}
			if err != nil {
				return err
			}
		}
		return q.SaveProfileLook(r.Context(), db.SaveProfileLookParams{Handle: handle, Bio: strings.TrimSpace(in.Bio), Color: in.Color, Mark: in.Mark, Photo: photo, Language: language})
	})
	if err != nil {
		return nil, err
	}
	return s.q.GetProfile(r.Context(), handle)
}

func (s *Server) listTasks(_ http.ResponseWriter, r *http.Request) (any, error) {
	param := func(name string) *string {
		if v := r.URL.Query().Get(name); v != "" {
			return &v
		}
		return nil
	}
	if find := param("q"); find != nil {
		id, _ := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(*find)), "T-"), 10, 64)
		return s.q.SearchTasks(r.Context(), db.SearchTasksParams{Owner: param("owner"), Status: param("status"), Words: tsquery(*find), ID: id, MaxTasks: maxTasks})
	}
	return s.q.ListTasks(r.Context(), db.ListTasksParams{Owner: param("owner"), Status: param("status"), MaxTasks: maxTasks})
}

func taskID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(r.PathValue("id")), "T-"), 10, 64)
	if err != nil {
		return 0, fail(http.StatusNotFound, "there is no such task")
	}
	return id, nil
}

func (s *Server) getTask(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := taskID(r)
	if err != nil {
		return nil, err
	}
	task, err := s.q.GetTask(r.Context(), id)
	if err != nil {
		return nil, err
	}
	notes, err := s.q.TaskNotes(r.Context(), id)
	return map[string]any{"task": task, "notes": notes}, err
}

// checkTask says what is wrong with a task, if anything.
func checkTask(ctx context.Context, q *db.Queries, t db.Task) error {
	switch t.Status {
	case "todo", "doing", "done":
	case "waiting":
		if strings.TrimSpace(t.WaitingFor) == "" {
			return fail(http.StatusBadRequest, "a task that waits says who or what it waits for, in waiting_for")
		}
	default:
		return fail(http.StatusBadRequest, "status is todo, doing, waiting or done")
	}
	if strings.TrimSpace(t.Title) == "" {
		return fail(http.StatusBadRequest, "title is required")
	}
	if _, err := q.GetProfile(ctx, t.Owner); errors.Is(err, pgx.ErrNoRows) {
		return fail(http.StatusBadRequest, fmt.Sprintf("there is no profile %q to own the task: GET /api/profiles lists them", t.Owner))
	} else if err != nil {
		return err
	}
	return nil
}

func (s *Server) createTask(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Title      string `json:"title"`
		Body       string `json:"body"`
		Owner      string `json:"owner"`  // a handle; the caller's if empty
		Status     string `json:"status"` // todo if empty
		WaitingFor string `json:"waiting_for"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	by, err := s.handle(r)
	if err != nil {
		return nil, err
	}
	task := db.Task{Title: strings.TrimSpace(in.Title), Body: in.Body, Owner: in.Owner, Status: in.Status, WaitingFor: strings.TrimSpace(in.WaitingFor), Requester: by}
	if task.Owner == "" {
		task.Owner = by
	}
	if task.Status == "" {
		task.Status = "todo"
	}
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		if err := checkTask(r.Context(), q, task); err != nil {
			return err
		}
		task, err = q.CreateTask(r.Context(), db.CreateTaskParams{
			Title: task.Title, Body: task.Body, Status: task.Status, WaitingFor: task.WaitingFor, Owner: task.Owner, Requester: by,
		})
		if err != nil {
			return err
		}
		return tell(r.Context(), q, "new", task.Owner, task, by, "")
	})
	return task, err
}

func (s *Server) updateTask(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := taskID(r)
	if err != nil {
		return nil, err
	}
	var in struct { // those given change; the others stay
		Title      *string  `json:"title"`
		Body       *string  `json:"body"`
		Owner      *string  `json:"owner"`
		Status     *string  `json:"status"`
		WaitingFor *string  `json:"waiting_for"`
		Result     *string  `json:"result"`
		Position   *float64 `json:"position"` // its place in its column; without it, a task that changes column goes last
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	by, err := s.handle(r)
	if err != nil {
		return nil, err
	}
	var task db.Task
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		old, err := q.GetTask(r.Context(), id)
		if err != nil {
			return err
		}
		task = old
		set := func(to *string, from *string) {
			if from != nil {
				*to = *from
			}
		}
		set(&task.Title, in.Title)
		set(&task.Body, in.Body)
		set(&task.Owner, in.Owner)
		set(&task.Status, in.Status)
		set(&task.WaitingFor, in.WaitingFor)
		set(&task.Result, in.Result)
		task.Title, task.WaitingFor = strings.TrimSpace(task.Title), strings.TrimSpace(task.WaitingFor)
		if task.Status != "waiting" {
			task.WaitingFor = ""
		}
		if err := checkTask(r.Context(), q, task); err != nil {
			return err
		}
		switch {
		case in.Position != nil:
			task.Position = *in.Position
		case task.Status != old.Status:
			if task.Position, err = q.LastPosition(r.Context(), task.Status); err != nil {
				return err
			}
		}
		task, err = q.UpdateTask(r.Context(), db.UpdateTaskParams{
			ID: id, Title: task.Title, Body: task.Body, Status: task.Status, WaitingFor: task.WaitingFor, Owner: task.Owner,
			Result: task.Result, Position: task.Position,
		})
		if err != nil {
			return err
		}
		changed := task.Title != old.Title || task.Body != old.Body || task.Status != old.Status || task.WaitingFor != old.WaitingFor || task.Result != old.Result
		switch {
		case task.Owner != old.Owner:
			err = tell(r.Context(), q, "new", task.Owner, task, by, "")
		case changed:
			err = tell(r.Context(), q, "changed", task.Owner, task, by, "")
		}
		if err == nil && task.Status == "done" && old.Status != "done" && task.Requester != task.Owner {
			err = tell(r.Context(), q, "done", task.Requester, task, by, "")
		}
		return err
	})
	return task, err
}

func (s *Server) deleteTask(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := taskID(r)
	if err != nil {
		return nil, err
	}
	return nil, found(s.q.DeleteTask(r.Context(), id))
}

func (s *Server) addTaskNote(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := taskID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || utf8.RuneCountInString(in.Text) > maxNote {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("text is required, and has up to %d characters", maxNote))
	}
	by, err := s.handle(r)
	if err != nil {
		return nil, err
	}
	var note db.TaskNote
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		task, err := q.GetTask(r.Context(), id)
		if err != nil {
			return err
		}
		if note, err = q.AddTaskNote(r.Context(), db.AddTaskNoteParams{TaskID: id, Author: by, Text: in.Text}); err != nil {
			return err
		}
		if err := q.TouchTask(r.Context(), id); err != nil {
			return err
		}
		if err := tell(r.Context(), q, "note", task.Owner, task, by, in.Text); err != nil {
			return err
		}
		if task.Requester != task.Owner {
			return tell(r.Context(), q, "note", task.Requester, task, by, in.Text)
		}
		return nil
	})
	return note, err
}

// tell wakes an agent about a task of its: an event task.<agent>.<kind>,
// directed to it. Nobody is told of what they did themselves, and people
// are not told with events: they have the board.
func tell(ctx context.Context, q *db.Queries, kind, to string, task db.Task, by, note string) error {
	if to == by {
		return nil
	}
	profile, err := q.GetProfile(ctx, to)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && profile.Kind != "agent" {
		return nil
	} else if err != nil {
		return err
	}
	about := map[string]any{
		"task": fmt.Sprintf("T-%d", task.ID), "title": task.Title, "body": task.Body, "status": task.Status,
		"owner": task.Owner, "requester": task.Requester, "by": by,
	}
	if task.WaitingFor != "" {
		about["waiting_for"] = task.WaitingFor
	}
	if task.Result != "" {
		about["result"] = task.Result
	}
	if note != "" {
		about["note"] = note
	}
	source := "user"
	if agent := caller.Agent(ctx); agent != "" {
		source = "agent:" + agent
	}
	_, err = q.CreateEvent(ctx, db.CreateEventParams{
		EventType: "task." + to + "." + kind, Context: string(llm.JSON(about)), Agents: []string{to},
		Source: source, ParentIds: caller.Parents(ctx),
	})
	return err
}
