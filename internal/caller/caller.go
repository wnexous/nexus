// Package caller tells the API that an agent, not a person, is calling it.
// Only Nexus sets it: a request from outside can't.
package caller

import "context"

type key struct{}

// Turn is an agent's turn, in which it calls.
type Turn struct {
	Agent   string
	Parents []string // the turn's events, which cause the events it creates
	// NewSession asks for a new session after the turn: closing the session
	// during it would make the turn start over.
	NewSession func()
}

// WithTurn returns a context in which an agent calls, in a turn.
func WithTurn(ctx context.Context, t Turn) context.Context {
	return context.WithValue(ctx, key{}, t)
}

// TurnOf returns the turn of the agent calling; its Agent is "" for a person.
func TurnOf(ctx context.Context) Turn {
	t, _ := ctx.Value(key{}).(Turn)
	return t
}

// Agent returns the slug of the agent calling, or "" for a person.
func Agent(ctx context.Context) string { return TurnOf(ctx).Agent }

// Parents returns the events of the calling agent's turn, which cause the
// events it creates: the limit on hops keeps agents from waking each other
// forever.
func Parents(ctx context.Context) []string { return TurnOf(ctx).Parents }
