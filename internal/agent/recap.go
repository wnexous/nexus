package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"nexus/internal/db"
	"nexus/internal/llm"
)

const (
	// recapEmitted is how many events of the turn the recap lists, and
	// recapCalls how many of its last calls.
	recapEmitted = 12
	recapCalls   = 6
)

// recap is what Nexus itself recorded of a turn whose session is summed up
// in the middle, said after the summary: what the agent emitted in the turn,
// its commands still running, and its last calls word for word. A summary
// tells the story and loses the last steps: without this, an agent starts
// again a command it started a moment before, and tells people the same
// thing twice. It is "" when there is nothing to say.
func (run *run) recap(ctx context.Context) (string, error) {
	var sb strings.Builder
	emitted, err := run.q.EmittedSince(ctx, db.EmittedSinceParams{
		Source: "agent:" + run.agent.Slug, Since: run.turn.StartedAt, MaxEvents: recapEmitted + 1,
	})
	if err != nil {
		return "", err
	}
	if len(emitted) > 0 {
		sb.WriteString("Events you already created in this turn, which went out: don't create them again.")
		if len(emitted) > recapEmitted {
			emitted = emitted[:recapEmitted]
			fmt.Fprintf(&sb, " These are the last %d.", recapEmitted)
		}
		sb.WriteString("\n")
		slices.Reverse(emitted)
		for _, e := range emitted {
			fmt.Fprintf(&sb, "- %s %s: %s\n", when(e.CreatedAt), e.EventType, short(oneLine(e.Context), 240))
		}
	}
	jobs, err := run.q.AgentJobs(ctx, run.agent.Slug)
	if err != nil {
		return "", err
	}
	if len(jobs) > 0 {
		sb.WriteString("Commands of yours still running in the background. The result of each comes to you as an event: don't run them again.\n")
		for _, j := range jobs {
			fmt.Fprintf(&sb, "- job %s on %s, since %s: %s\n", j.ID, j.Connection, when(j.StartedAt), middle(oneLine(j.Command), 200, 200))
		}
	}
	if calls := lastCalls(run.messages, recapCalls); len(calls) > 0 {
		sb.WriteString("Your last calls before the summary, a moment ago, word for word (long ones cut in the middle), the oldest first. " +
			"What they started may still be running: check before you start it again.\n")
		for _, c := range calls {
			fmt.Fprintf(&sb, "- %s %s\n  -> %s\n", c.name, middle(oneLine(c.args), 500, 500), middle(oneLine(c.result), 500, 300))
		}
	}
	if sb.Len() == 0 {
		return "", nil
	}
	return nexus + "What Nexus recorded of this turn, whatever your summary says:\n" + sb.String() + "\n", nil
}

type pastCall struct{ name, args, result string }

// lastCalls are the last n tool calls of a conversation, with their results,
// the oldest first.
func lastCalls(messages []json.RawMessage, n int) (calls []pastCall) {
	results := map[string]string{}
	for i := len(messages) - 1; i > 0 && len(calls) < n; i-- {
		var m struct {
			Role       string         `json:"role"`
			Content    any            `json:"content"`
			ToolCallID string         `json:"tool_call_id"`
			ToolCalls  []llm.ToolCall `json:"tool_calls"`
		}
		if json.Unmarshal(messages[i], &m) != nil {
			break
		}
		switch m.Role {
		case "tool":
			results[m.ToolCallID], _ = m.Content.(string)
		case "assistant":
			for j := len(m.ToolCalls) - 1; j >= 0 && len(calls) < n; j-- {
				c := m.ToolCalls[j]
				calls = append(calls, pastCall{c.Function.Name, c.Function.Arguments, results[c.ID]})
			}
		}
	}
	slices.Reverse(calls)
	return calls
}

// middle cuts a long text in the middle, keeping its start and its end:
// the end of a command says what it started.
func middle(s string, head, tail int) string {
	r := []rune(s)
	if len(r) <= head+tail+20 {
		return s
	}
	return fmt.Sprintf("%s … (%d characters left out) … %s", string(r[:head]), len(r)-head-tail, string(r[len(r)-tail:]))
}
