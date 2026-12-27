// Package starter holds the harness that vbear init gives a new user.
package starter

import (
	"embed"
	"io/fs"
)

//go:embed AGENTS.md lifecycle.md skills
var files embed.FS

// Files returns the starter's rules and skills.
func Files() fs.FS { return files }
