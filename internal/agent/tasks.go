package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"nexus/internal/db"
)

type taskListArgs struct {
	Owner string `json:"owner"`
}

type taskSaveArgs struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Owner      string `json:"owner"`
	Status     string `json:"status"`
	WaitingFor string `json:"waiting_for"`
	Result     string `json:"result"`
	Note       string `json:"note"`
}

// taskLine is a task in a line, for the model.
func taskLine(t db.Task) string {
	line := fmt.Sprintf("T-%d [%s] %s (owner %s, asked by %s)", t.ID, t.Status, t.Title, t.Owner, t.Requester)
	if t.WaitingFor != "" {
		line += ", waiting for: " + t.WaitingFor
	}
	return line
}

// taskList lists the tasks that aren't done: the agent's own, another
// profile's, or with "all" everyone's.
func (t *turn) taskList(ctx context.Context, owner string) (string, error) {
	var tasks []db.Task
	var err error
	switch owner {
	case "all":
		open := []string{"todo", "doing", "waiting"}
		for _, status := range open {
			some, err := t.q.ListTasks(ctx, db.ListTasksParams{Status: &status, MaxTasks: 200})
			if err != nil {
				return "", err
			}
			tasks = append(tasks, some...)
		}
	case "":
		tasks, err = t.q.OpenTasks(ctx, t.agent)
	default:
		tasks, err = t.q.OpenTasks(ctx, owner)
	}
	if err != nil {
		return "", err
	}
	if len(tasks) == 0 {
		return "no open tasks", nil
	}
	var sb strings.Builder
	for _, task := range tasks {
		sb.WriteString(taskLine(task) + "\n")
	}
	sb.WriteString("To read one whole, with what was said about it: nexus_api GET /api/tasks/T-<id>.\n")
	return sb.String(), nil
}

// taskSave creates a task, or with an id changes one, through the API that
// people use: so whoever must be told is.
func (t *turn) taskSave(ctx context.Context, a taskSaveArgs) (string, error) {
	fields := map[string]string{}
	for name, value := range map[string]string{"title": a.Title, "body": a.Body, "owner": a.Owner, "status": a.Status, "waiting_for": a.WaitingFor} {
		if value != "" {
			fields[name] = value
		}
	}
	if a.ID == "" {
		if a.Title == "" {
			return "error: a new task needs a title; to change a task, give its id, like T-12", nil
		}
		if a.Result != "" || a.Note != "" {
			return "error: result and note are for a task that exists: give its id", nil
		}
		body, _ := json.Marshal(fields)
		return t.api(ctx, "POST", "/api/tasks", body)
	}
	id := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(a.ID)), "T-")
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return fmt.Sprintf("error: %q is not a task's id: it is like T-12", a.ID), nil
	}
	if a.Result != "" {
		fields["result"] = a.Result
	}
	var out []string
	if len(fields) > 0 {
		body, _ := json.Marshal(fields)
		answer, err := t.api(ctx, "PUT", "/api/tasks/"+id, body)
		if err != nil || !strings.HasPrefix(answer, "200") {
			return answer, err
		}
		out = append(out, answer)
	}
	if a.Note != "" {
		body, _ := json.Marshal(map[string]string{"text": a.Note})
		answer, err := t.api(ctx, "POST", "/api/tasks/"+id+"/notes", body)
		if err != nil {
			return "", err
		}
		out = append(out, answer)
	}
	if len(out) == 0 {
		return "error: nothing to change: give what changes, or a note", nil
	}
	return strings.Join(out, "\n"), nil
}

// tasksNote reminds the agent of the tasks it has to do, when a turn starts.
func tasksNote(tasks []db.Task) string {
	if len(tasks) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(nexus + "Your open tasks (people see them on the board: keep them true with task_save):\n")
	for _, task := range tasks {
		sb.WriteString(taskLine(task) + "\n")
	}
	sb.WriteString("\n")
	return sb.String()
}
