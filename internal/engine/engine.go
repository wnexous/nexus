// Package engine is about what makes an agent think. An agent is who it is:
// its name, rules, memory and skills. An engine is the loop that reads what
// arrives, calls a model and runs its tools, set up apart so that several
// agents may share one and an agent may change engines and stay itself.
package engine

import (
	"fmt"
	"slices"

	"nexus/internal/provider"
)

// Kind is a kind of engine.
type Kind struct {
	Name string
	// Takes tells whether the engine runs on a kind of provider.
	Takes func(provider.Kind) bool
}

// Kinds are the kinds of engine, by slug.
var Kinds = map[string]Kind{
	// Nexus's own loop, in package agent: it speaks to any provider whose
	// API package llm knows. Never a subscription: its token is not for
	// calling an API.
	"nexus": {Name: "Nexus", Takes: func(p provider.Kind) bool { return !p.Subscription && !p.OpenAI && !p.Google }},
	// The Claude Agent SDK, in the motor (package engine/claude). It runs
	// Claude's models only, on a Claude plan or on Anthropic's API: its
	// maker supports no other model through it.
	"claude": {Name: "Claude Agent SDK", Takes: func(p provider.Kind) bool { return p.Anthropic || (p.Subscription && !p.OpenAI && !p.Google) }},
	// OpenAI's Codex, in the motor too, by its own SDK. It runs on what
	// OpenAI gives for it: its API by a key, or a ChatGPT plan that Codex
	// itself is signed in to.
	"codex": {Name: "Codex", Takes: func(p provider.Kind) bool { return p.OpenAI }},
	// OpenCode, the open agent, in the motor too, by its own SDK. It calls
	// the provider itself, with the key: Anthropic's API, or one that speaks
	// as OpenAI's chat completions do, which are the ones Nexus's own engine
	// runs on. Never a subscription.
	"opencode": {Name: "OpenCode", Takes: func(p provider.Kind) bool { return p.BaseURL != "" && !p.Subscription && !p.OpenAI && !p.Google }},
	// Google's Antigravity, its agy command unchanged, in the motor, as an
	// ACP server. It runs on a Google AI plan that agy itself is signed in
	// to: calling it so from another harness is what its terms allow.
	"antigravity": {Name: "Antigravity", Takes: func(p provider.Kind) bool { return p.Google }},
}

// InMotor tells whether an engine of a kind runs in the motor, which then
// keeps the conversation and calls the model: every kind but Nexus's own.
func InMotor(kind string) bool {
	return kind == "claude" || kind == "codex" || kind == "opencode" || kind == "antigravity"
}

// Check tells why an engine of a kind can't run on a provider of a kind, in
// words for whoever set it up; nil if it can.
func Check(kind, providerKind string) error {
	k, ok := Kinds[kind]
	if !ok {
		return fmt.Errorf("unknown kind of engine: %q", kind)
	}
	p, ok := provider.Kinds[providerKind]
	if !ok {
		return fmt.Errorf("the provider is of a kind that isn't available: %s", providerKind)
	}
	if !k.Takes(p) {
		return fmt.Errorf("an engine of kind %s can't use a provider of kind %s: it takes %v", kind, providerKind, Providers(kind))
	}
	return nil
}

// Providers are the kinds of provider an engine of a kind runs on, sorted.
func Providers(kind string) []string {
	out := []string{}
	for slug, p := range provider.Kinds {
		if Kinds[kind].Takes(p) {
			out = append(out, slug)
		}
	}
	slices.Sort(out)
	return out
}
