package agent

import (
	"nexus/internal/db"
	"nexus/internal/llm"
)

// Connect returns the client of a provider for one session; provider.Dial
// is the real one.
type Connect func(p db.Provider, sessionID int64) (llm.Client, error)
