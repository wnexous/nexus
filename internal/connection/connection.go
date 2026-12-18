// Package connection holds the kinds of connection that agents use to reach
// the outside, like SSH servers. A connection keeps its settings in Config,
// what Nexus generated or learned (like a public key) in Info, and a password
// or key in Secret, which never leaves the server. Each kind is a package in
// here, and agents get tools for it in package agent.
package connection

import (
	"context"
	"encoding/json"

	"nexus/internal/connection/ssh"
	"nexus/internal/db"
)

// Kind is what the web app needs from a kind of connection.
type Kind interface {
	// Setup checks a connection's config, and the secret given with it (empty
	// keeps the old one), and returns what to save. old is nil for a new
	// connection. Its errors are mistakes of the user.
	Setup(old *db.Connection, config json.RawMessage, secret string) (Saved, error)
	// Test connects and says what happened. info is the connection's new
	// info, or nil if it didn't change.
	Test(ctx context.Context, c db.Connection) (result string, info json.RawMessage, err error)
}

// Saved is what Setup returns.
type Saved = ssh.Saved

// Kinds are the kinds of connection, by name; the connections_kind_check
// constraint lists them too.
var Kinds = map[string]Kind{
	"ssh": ssh.Kind{},
}
