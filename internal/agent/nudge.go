package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"nexus/internal/db"
	"nexus/internal/llm"
)

// nudged starts the note that asks an agent whether it meant to answer: a
// turn is asked once.
const nudged = nexus + "You ended your turn with text, and text is no message: it reached no one."

// midTurn starts what a session that was summed up during a turn is told.
const midTurn = nexus + "You are in the middle of a turn"

// nudge is what to tell an agent that is ending its turn with text, having
// said nothing to the person who wrote to it: models often answer in text
// and forget that only emit speaks. It is "" when there is nothing to ask:
// nobody wrote (a cron, another agent, a message in a group, which may not
// be for it), the agent emitted or set an event aside in this turn, it wrote
// nothing, or it was asked already. Silence stays a valid answer: the note
// says so, and the turn then ends as it would.
func (run *run) nudge(ctx context.Context, reply llm.Reply) (string, error) {
	text := strings.TrimSpace(reply.Content)
	if text == "" {
		return "", nil
	}
	var who string
	speak := "emit"
	for _, e := range run.t.events {
		if e.Source == "user" {
			who = "A person"
			if strings.HasPrefix(e.EventType, "question.") {
				speak = "question_say"
			}
		} else if strings.HasPrefix(e.Source, "whatsapp:") {
			var m struct {
				Event  string `json:"event"`
				Name   string `json:"name"`
				Group  bool   `json:"group"`
				FromMe bool   `json:"from_me"`
			}
			if json.Unmarshal([]byte(e.Context), &m) != nil || m.Event != "Message" || m.Group || m.FromMe {
				continue
			}
			who = "Someone on WhatsApp"
			if name := strings.TrimSpace(m.Name); name != "" {
				who = short(name, 40) + ", on WhatsApp,"
			}
		} else if strings.HasPrefix(e.Source, "chatwoot:") && strings.HasSuffix(e.EventType, ".message") {
			var m struct {
				From struct {
					Name string `json:"name"`
				} `json:"from"`
			}
			_ = json.Unmarshal([]byte(e.Context), &m) // without a name, it is still a customer
			who = "A customer on Chatwoot"
			if name := strings.TrimSpace(m.From.Name); name != "" {
				who = short(name, 40) + ", a customer on Chatwoot,"
			}
		}
	}
	if who == "" {
		return "", nil
	}
	start, err := run.q.TurnStart(ctx, db.TurnStartParams{SessionID: run.session.ID, TurnID: run.turn.ID})
	if err != nil {
		return "", err
	}
	for i, raw := range run.messages {
		if i == 0 || run.seqs[i] < start || start == 0 {
			continue
		}
		var m struct {
			Role      string         `json:"role"`
			Content   any            `json:"content"`
			ToolCalls []llm.ToolCall `json:"tool_calls"`
		}
		if json.Unmarshal(raw, &m) != nil {
			return "", nil
		}
		said, _ := m.Content.(string)
		if m.Role == "user" && (strings.Contains(said, nudged) || strings.Contains(said, midTurn)) {
			// Asked already; or the session was summed up in this turn, and
			// what the agent emitted before is no longer here to see.
			return "", nil
		}
		for _, call := range m.ToolCalls {
			if name := call.Function.Name; name == "emit" || name == "pending" || name == "question_say" || name == "question_open" {
				return "", nil
			}
		}
	}
	return fmt.Sprintf("%s %s wrote to you in this turn, and you created no event. Your text was: %q. "+
		"Either is right, so do what you meant: if you chose to say nothing now, end your turn again without calling anything; "+
		"if that text was your answer, call %s with the message itself. Don't answer just because of this note, don't apologise for it, and don't mention it.",
		nudged, who, short(text, 300), speak), nil
}

// reviewAfter is how many calls to the model make a turn long: one that
// long is asked, once, to check what it delivered before it ends.
const reviewAfter = 20

// reviewed starts the note that asks an agent to check what it delivered.
const reviewed = nexus + "Before this long turn ends, one check, asked once:"

// review is what to tell an agent that is ending a long turn in which it
// spoke: models deliver work with a defect they know of and only mention it,
// when they had the means to fix it. It is "" for a short turn, for one in
// which the agent created no event, and for one that was asked already.
// What the agent created and whether it was asked are read from what Nexus
// recorded, and not from the conversation: the longest turns are summed up
// in the middle, and the summary takes both out of it. Nothing to fix stays
// a valid answer: the turn then ends as it would.
func (run *run) review(ctx context.Context) (string, error) {
	if run.turn.Calls < reviewAfter || run.turn.Reviewed {
		return "", nil
	}
	emitted, err := run.q.EmittedSince(ctx, db.EmittedSinceParams{
		Source: "agent:" + run.agent.Slug, Since: run.turn.StartedAt, MaxEvents: 1,
	})
	if err != nil || len(emitted) == 0 {
		return "", err
	}
	return reviewed + " does what you delivered in this turn have a defect that you know of, or a part of what was asked that it lacks? " +
		"If you can fix it with what you have, fix it now, check the result the way you checked the work, and then tell the person what changed. " +
		"If you can't, the person must know what it is and why it stays: say so, if you haven't. " +
		"If there is none, or you already did all of this, end your turn again without calling anything. Don't mention this note.", nil
}
