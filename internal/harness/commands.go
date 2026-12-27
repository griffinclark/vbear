package harness

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
)

// Every generated command carries a comment that starts with this marker.
const commandMarker = "<!-- vbear: generated"

//go:embed commands/*.md
var commandFiles embed.FS

// InstallCommands writes the vbear commands into each agent home that exists.
// They are user skills rather than plugin skills because hosts prefix plugin
// commands, and these should be typed as /vbear-config and so on. The binary
// carries them so that the instructions always match its own options.
func InstallCommands(binary string, homes ...string) ([]string, error) {
	entries, err := commandFiles.ReadDir("commands")
	if err != nil {
		return nil, err
	}
	type command struct{ file, body string }
	commands := []command{}
	for _, home := range homes {
		if info, err := os.Stat(home); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		} else if !info.IsDir() {
			return nil, fmt.Errorf("%s must be a directory", home)
		}
		for _, entry := range entries {
			body, err := commandFiles.ReadFile("commands/" + entry.Name())
			if err != nil {
				return nil, err
			}
			name := filepath.Join(home, "skills", strings.TrimSuffix(entry.Name(), ".md"), "SKILL.md")
			// Check every target first, so a refusal leaves nothing half installed.
			if existing, err := os.ReadFile(name); err == nil && !strings.Contains(string(existing), commandMarker) {
				return nil, fmt.Errorf("%s was not written by vbear; move it, then run this again", name)
			} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			commands = append(commands, command{name, strings.ReplaceAll(string(body), "{{vbear}}", shellQuote(binary))})
		}
	}
	written := []string{}
	for _, c := range commands {
		if err := os.MkdirAll(filepath.Dir(c.file), 0755); err != nil {
			return written, err
		}
		if err := config.AtomicWrite(c.file, []byte(c.body), 0644); err != nil {
			return written, err
		}
		written = append(written, c.file)
	}
	return written, nil
}

// AgentHomes returns the Claude Code and Codex user directories.
func AgentHomes() (claude, codex string, err error) {
	if codex, err = codexHome(); err != nil {
		return "", "", err
	}
	if claude = os.Getenv("CLAUDE_CONFIG_DIR"); claude == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		claude = filepath.Join(user, ".claude")
	}
	claude, err = filepath.Abs(claude)
	return claude, codex, err
}
