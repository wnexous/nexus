package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"nexus/internal/db"
)

type questionOpenArgs struct {
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	To      string   `json:"to"`
	Options []string `json:"options"`
	Task    string   `json:"task"`
	Files   []string `json:"files"`
}

type questionSayArgs struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	Options []string `json:"options"`
	Files   []string `json:"files"`
	Close   string   `json:"close"`
}

type questionListArgs struct {
	ID string `json:"id"`
}

// questionLine is a question in a line, for the model that is slug.
func questionLine(q db.Question, slug string) string {
	name := func(handle string) string {
		if handle == slug {
			return "you"
		}
		return handle
	}
	line := fmt.Sprintf("Q-%d [%s] %s (%s asked %s", q.ID, q.Status, q.Title, name(q.Asker), name(q.Asked))
	if q.TaskID != nil {
		line += fmt.Sprintf(", about T-%d", *q.TaskID)
	}
	line += ")"
	if q.WaitingFor != "" {
		line += ", waiting for " + name(q.WaitingFor)
	}
	return line
}

// questionFiles are the files of a message, as the API takes them.
func questionFiles(paths []string) []map[string]string {
	files := make([]map[string]string, len(paths))
	for i, p := range paths {
		files[i] = map[string]string{"file": p}
	}
	return files
}

// Agents ask and answer through the API that people use: so whoever must be
// told is. What it answers is long, and the agent has said it: a line is
// enough.
func (t *turn) saidInQuestion(ctx context.Context, path string, body map[string]any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	if t.handler == nil {
		return "error: the API isn't set up", nil
	}
	status, answer, err := t.callAPI(ctx, http.MethodPost, path, raw)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	var out struct {
		Question db.Question `json:"question"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(answer), &out) != nil {
		return clean(fmt.Sprintf("%d %s\n%s", status, http.StatusText(status), answer)), nil
	}
	line := "ok: " + questionLine(out.Question, t.agent)
	if out.Question.Status == "waiting" {
		line += ". Their answer comes to you as an event: don't wait for it in this turn"
	}
	return line, nil
}

func (t *turn) questionOpen(ctx context.Context, a questionOpenArgs) (string, error) {
	return t.saidInQuestion(ctx, "/api/questions", map[string]any{
		"title": a.Title, "text": a.Text, "to": a.To, "options": a.Options, "task": a.Task, "files": questionFiles(a.Files),
	})
}

// questionID is the number of a question, as its path takes it.
func questionID(id string) (string, bool) {
	id = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(id)), "Q-")
	_, err := strconv.ParseInt(id, 10, 64)
	return id, err == nil
}

func (t *turn) questionSay(ctx context.Context, a questionSayArgs) (string, error) {
	id, ok := questionID(a.ID)
	if !ok {
		return fmt.Sprintf("error: %q is not a question's id: it is like Q-12", a.ID), nil
	}
	body := map[string]any{"text": a.Text, "options": a.Options, "files": questionFiles(a.Files)}
	if a.Close == "" {
		return t.saidInQuestion(ctx, "/api/questions/"+id+"/messages", body)
	}
	body["status"] = a.Close
	return t.saidInQuestion(ctx, "/api/questions/"+id+"/close", body)
}

func (t *turn) questionList(ctx context.Context, id string) (string, error) {
	if id != "" {
		n, ok := questionID(id)
		if !ok {
			return fmt.Sprintf("error: %q is not a question's id: it is like Q-12", id), nil
		}
		return t.api(ctx, "GET", "/api/questions/"+n, nil)
	}
	open, err := t.q.OpenQuestions(ctx, t.agent)
	if err != nil {
		return "", err
	}
	if len(open) == 0 {
		return "no open questions", nil
	}
	var sb strings.Builder
	for _, q := range open {
		sb.WriteString(questionLine(q, t.agent) + "\n")
	}
	return sb.String(), nil
}

// questionsNote reminds the agent of the questions it is in that are open,
// when a turn starts.
func questionsNote(open []db.Question, slug string) string {
	if len(open) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(nexus + "Your open questions (answer those that wait for you, and close with question_say those you opened that are settled):\n")
	for _, q := range open {
		sb.WriteString(questionLine(q, slug) + "\n")
	}
	sb.WriteString("\n")
	return sb.String()
}
