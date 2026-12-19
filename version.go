// Package nexus is what is of the whole program: its version, from the file
// VERSION, which a release changes.
package nexus

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var version string

// Version is this build's, like 0.1.0.
func Version() string { return strings.TrimSpace(version) }
