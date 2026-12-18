package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"nexus/internal/db"
)

// maxSteps is how many steps a plan may have, and maxStep how long each is.
const (
	maxSteps = 30
	maxStep  = 200
)

// step is one step of an agent's plan.
type step struct {
	Text   string `json:"text"`
	Status string `json:"status"` // done, doing or todo
	// Since is when it got its status, as Nexus saw it: the agent can't say.
	Since *time.Time `json:"since,omitempty"`
}

type planArgs struct {
	Steps []step `json:"steps"`
}

// setPlan replaces the agent's plan with the steps given. A step that keeps
// its text and its status keeps when it got there.
func (t *turn) setPlan(ctx context.Context, steps []step) (string, error) {
	if len(steps) > maxSteps {
		return fmt.Sprintf("error: a plan has up to %d steps: join the small ones", maxSteps), nil
	}
	agent, err := t.q.GetAgent(ctx, t.agent)
	if err != nil {
		return "", err
	}
	var before []step
	json.Unmarshal(agent.Plan, &before) // none, if it can't be read
	now, doing := time.Now().UTC().Truncate(time.Second), 0
	plan := make([]step, 0, len(steps))
	for i, s := range steps {
		s.Text = clean(strings.TrimSpace(s.Text))
		switch {
		case s.Text == "":
			return fmt.Sprintf("error: step %d has no text", i+1), nil
		case len([]rune(s.Text)) > maxStep:
			return fmt.Sprintf("error: step %d is longer than %d characters: a step is a line, not a paragraph", i+1, maxStep), nil
		case s.Status != "done" && s.Status != "doing" && s.Status != "todo":
			return fmt.Sprintf("error: step %d has status %q: it is done, doing or todo", i+1, s.Status), nil
		}
		if s.Status == "doing" {
			doing++
		}
		s.Since = &now
		for _, old := range before {
			if old.Text == s.Text && old.Status == s.Status && old.Since != nil {
				s.Since = old.Since
			}
		}
		plan = append(plan, s)
	}
	if doing > 1 {
		return "error: only one step is doing at a time: the others are done or todo", nil
	}
	saved, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	if err := t.q.SetPlan(ctx, db.SetPlanParams{Slug: t.agent, Plan: saved}); err != nil {
		return "", err
	}
	if len(plan) == 0 {
		return "ok, you have no plan now", nil
	}
	return "ok, your plan:\n" + planText(plan), nil
}

// planText is a plan in lines, for the model.
func planText(plan []step) string {
	var sb strings.Builder
	for i, s := range plan {
		fmt.Fprintf(&sb, "%d. [%s] %s\n", i+1, s.Status, s.Text)
	}
	return sb.String()
}

// planNote reminds the agent of the plan it keeps, when a turn starts or a
// session is summed up: "" if it has none, or all of it is done.
func planNote(raw json.RawMessage) string {
	var plan []step
	if json.Unmarshal(raw, &plan) != nil || len(plan) == 0 {
		return ""
	}
	open := false
	for _, s := range plan {
		open = open || s.Status != "done"
	}
	if !open {
		return ""
	}
	return nexus + "Your plan, as you left it (people see it on your page: keep it true with the plan tool, or send no steps if it is over):\n" +
		planText(plan) + "\n"
}
