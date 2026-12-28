package harness

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/griffinclark/vbear/starter"
)

// connectTime covers every command that connects one agent on a slow computer.
const connectTime = 5 * time.Minute

type setupProject struct {
	Path    string `json:"path,omitempty"`
	Name    string `json:"name,omitempty"`
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type setupAgent struct {
	Command   string `json:"command"`
	Name      string `json:"name"`
	Found     bool   `json:"found"`
	Connected bool   `json:"connected"`
	// Home is the agent's own folder, where connecting it adds files.
	Home string `json:"home"`
}

// setupAPI answers the editor's setup page. The working directory is the folder
// that the editor was opened from, so its project is the one that setup offers.
// Only a POST changes anything, one part of setup at a time.
func (l Library) setupAPI(w http.ResponseWriter, r *http.Request, route string) {
	if r.Method == "GET" && route == "" {
		result, err := l.setupState(r.Context())
		sendResult(w, http.StatusBadRequest, result, err)
		return
	}
	if r.Method != "POST" || (route != "/harness" && route != "/project" && route != "/agent") {
		http.NotFound(w, r)
		return
	}
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
		sendResult(w, http.StatusUnsupportedMediaType, nil, errors.New("expected application/json"))
		return
	}
	var input struct {
		Path  string `json:"path"`
		Agent string `json:"agent"`
	}
	err := readJSON(http.MaxBytesReader(w, r.Body, 16384), &input)
	if err != nil {
		sendResult(w, http.StatusBadRequest, nil, err)
		return
	}
	var result any
	switch route {
	case "/harness":
		result, err = l.setupHarness(r.Context())
	case "/project":
		result, err = l.setupProject(r.Context(), input.Path)
	case "/agent":
		// The server's usual limit is shorter than a slow first connection.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(connectTime))
		result, err = l.setupAgent(input.Agent)
	}
	sendResult(w, http.StatusBadRequest, result, err)
}

func (l Library) setupState(ctx context.Context) (any, error) {
	catalog, err := l.Catalog()
	if err != nil {
		return nil, err
	}
	var current *HarnessSetup
	if catalog.Primary != "" {
		made, err := l.SetUpHarness(nil)
		if err != nil {
			return nil, err
		}
		current = &made
	}
	agents := []setupAgent{}
	for _, item := range l.Agents() {
		row, err := describeAgent(item)
		if err != nil {
			return nil, err
		}
		agents = append(agents, row)
	}
	files, err := starterFiles()
	if err != nil {
		return nil, err
	}
	return map[string]any{"harness": current, "starter": files, "agents": agents, "project": l.describeProject(ctx)}, nil
}

func describeAgent(item Agent) (setupAgent, error) {
	claude, codex, err := AgentHomes()
	row := setupAgent{Command: item.Command, Name: item.Name, Found: item.Found(), Home: shortPath(claude)}
	if item.Command == "codex" {
		row.Home = shortPath(codex)
	}
	row.Connected = row.Found && item.Connected()
	return row, err
}

// shortPath writes a path below the user's home directory with a tilde.
func shortPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if inside, err := filepath.Rel(home, p); err == nil && filepath.IsLocal(inside) {
		return filepath.Join("~", inside)
	}
	return p
}

// describeProject reports a problem in the project instead of failing, because
// Claude Code can be set up without one.
func (l Library) describeProject(ctx context.Context) setupProject {
	pin, err := ReadPin(ctx, "")
	if err == nil {
		var state string
		if state, _, err = l.projectState(pin); err == nil {
			return projectRow(pin, state)
		}
	}
	return setupProject{Path: pin.Root, Status: "problem", Problem: err.Error()}
}

func projectRow(pin Pin, state string) setupProject {
	row := setupProject{Path: pin.Root, Status: state, Version: pin.Version}
	if pin.Root != "" {
		row.Name = filepath.Base(pin.Root)
	}
	return row
}

func (l Library) setupHarness(ctx context.Context) (any, error) {
	pin, err := ReadPin(ctx, "")
	if err != nil {
		return nil, err
	}
	owned, err := pin.Skills()
	if err != nil {
		return nil, err
	}
	made, err := l.SetUpHarness(owned)
	return map[string]any{"harness": made}, err
}

func (l Library) setupProject(ctx context.Context, chosen string) (any, error) {
	if chosen != "" {
		// A browser can't open a folder picker that gives a path, so people type
		// one, often the way they would in a terminal.
		if rest, ok := strings.CutPrefix(chosen, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			chosen = filepath.Join(home, rest)
		}
		if !filepath.IsAbs(chosen) {
			return nil, errors.New("type the full path of the folder")
		}
		if _, err := os.Stat(chosen); err != nil {
			return nil, fmt.Errorf("could not open that folder: %w", err)
		}
	}
	pin, err := ReadPin(ctx, chosen)
	if err != nil {
		return nil, err
	}
	if pin.Root == "" {
		return nil, errors.New("that folder is not in a Git repository")
	}
	owned, err := pin.Skills()
	if err != nil {
		return nil, err
	}
	state, err := l.SetUpProject(pin, owned)
	if err != nil {
		return nil, err
	}
	return map[string]any{"project": projectRow(pin, state)}, nil
}

func (l Library) setupAgent(command string) (any, error) {
	for _, item := range l.Agents() {
		if item.Command != command {
			continue
		}
		if !item.Found() {
			return nil, errors.New(item.Name + " was not found on this computer")
		}
		binary, err := StableBinary()
		if err == nil {
			err = item.Connect(binary)
		}
		if err != nil {
			return nil, err
		}
		row, err := describeAgent(item)
		return map[string]any{"agent": row}, err
	}
	return nil, errors.New("choose claude or codex")
}

// starterFiles lists what the starter gives a new user. A skill counts once.
func starterFiles() (any, error) {
	rules, skills := []string{}, []string{}
	err := fs.WalkDir(starter.Files(), ".", func(p string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil || entry.IsDir():
		case path.Base(p) == "SKILL.md":
			skills = append(skills, path.Base(path.Dir(p)))
		case !strings.HasPrefix(p, "skills/"):
			rules = append(rules, p)
		}
		return err
	})
	return map[string][]string{"rules": rules, "skills": skills}, err
}
