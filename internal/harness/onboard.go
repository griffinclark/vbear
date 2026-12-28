package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/starter"
)

// Setup has three parts: a harness, a project and the agents. vbear init and
// the editor's setup page both use the functions in this file.

// Pin describes the project that contains a folder. Root is empty outside a
// Git repository. Digest is empty unless the project is pinned to a release.
type Pin struct{ Root, Digest, Version string }

// ReadPin finds the project that contains dir, or the working directory when
// dir is empty.
func ReadPin(ctx context.Context, dir string) (Pin, error) {
	var pin Pin
	git := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	git.Dir = dir
	git.Env = append(git.Environ(), "LC_ALL=C")
	b, err := git.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return pin, fmt.Errorf("vbear needs Git: %w", err)
		}
		// Git also refuses a repository that belongs to another user.
		if bytes.Contains(exit.Stderr, []byte("dubious ownership")) {
			return pin, errors.New(strings.TrimSpace(string(exit.Stderr)))
		}
		return pin, nil
	}
	pin.Root = strings.TrimSpace(string(b))
	base := filepath.Join(pin.Root, ".vbear")
	info, err := os.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return pin, nil
	}
	if err != nil {
		return pin, err
	}
	if !info.IsDir() {
		return pin, errors.New("expected a repository-owned .vbear directory")
	}
	receipt, err := config.ReadPinnedRegularFile(filepath.Join(base, "harness.json"), 2<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return pin, nil
	}
	if err != nil {
		return pin, err
	}
	var p struct{ Version, Digest string }
	if err := json.Unmarshal(receipt, &p); err != nil {
		return pin, err
	}
	if p.Version == "" || !digestPattern.MatchString(p.Digest) {
		return pin, errors.New("invalid repository harness receipt")
	}
	pin.Digest, pin.Version = p.Digest, p.Version
	return pin, nil
}

// Skills maps the name of each skill that the project owns to its file.
func (p Pin) Skills() (map[string]string, error) {
	if p.Root == "" {
		return map[string]string{}, nil
	}
	owned, err := ProjectSkills(p.Root)
	if err != nil {
		return nil, fmt.Errorf("read this project's skills: %w", err)
	}
	return owned, nil
}

type HarnessSetup struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Digest  string   `json:"digest"`
	Created bool     `json:"created"`
	LeftOut []string `json:"left_out,omitempty"`
	Rules   int      `json:"-"`
	Skills  int      `json:"-"`
}

// SetUpHarness returns the primary harness. When there is none, it creates one
// from the starter, without the skills that the project already owns.
func (l Library) SetUpHarness(owned map[string]string) (HarnessSetup, error) {
	catalog, err := l.Catalog()
	if err != nil {
		return HarnessSetup{}, err
	}
	if catalog.Primary != "" {
		r, err := l.Read(catalog.Primary)
		return HarnessSetup{Name: r.Name, Version: r.Version, Digest: catalog.Primary}, err
	}
	r, left, err := NewRelease(starter.Files(), "My harness", "1.0.0", "Created by vbear init", owned)
	if err != nil {
		return HarnessSetup{}, err
	}
	digest, err := r.Digest()
	if err != nil {
		return HarnessSetup{}, err
	}
	// A problem with an agent is reported when setup connects the agents.
	if _, err := l.Publish("", r); err != nil && !errors.Is(err, ErrAgentRefresh) {
		return HarnessSetup{}, err
	}
	skills, err := l.ReleaseSkills(digest)
	if err != nil {
		return HarnessSetup{}, err
	}
	return HarnessSetup{Name: r.Name, Version: r.Version, Digest: digest, Created: true, LeftOut: left, Rules: len(r.Files) - len(skills), Skills: len(skills)}, nil
}

// The states of a project in setup.
const (
	ProjectNone       = "none"
	ProjectReady      = "ready"
	ProjectPinned     = "pinned"
	ProjectRegistered = "registered"
	ProjectAlready    = "already_registered"
)

func (l Library) projectState(pin Pin) (string, Catalog, error) {
	if pin.Root == "" {
		return ProjectNone, Catalog{}, nil
	}
	catalog, err := l.Catalog()
	if err != nil {
		return "", catalog, err
	}
	if row, ok := catalog.FindRepository(pin.Root); ok && row.Mode == PersonalMode {
		return ProjectAlready, catalog, nil
	}
	if pin.Digest != "" {
		return ProjectPinned, catalog, nil
	}
	return ProjectReady, catalog, nil
}

// ProjectClash reports skills that the harness and the project both have.
type ProjectClash struct{ Project, Skills string }

func (e ProjectClash) Error() string {
	return fmt.Sprintf("%s was not registered, because your harness and the project both have a skill named:\n%s\nRename one of the two", e.Project, e.Skills)
}

// SetUpProject registers the project unless it is registered or pinned.
func (l Library) SetUpProject(pin Pin, owned map[string]string) (string, error) {
	state, catalog, err := l.projectState(pin)
	if err != nil || state != ProjectReady {
		return state, err
	}
	shared, err := l.ReleaseSkills(catalog.Primary)
	if err != nil {
		return "", err
	}
	clashes := []string{}
	for skill, file := range owned {
		if other, ok := shared[skill]; ok {
			clashes = append(clashes, fmt.Sprintf("  %s\n    your harness  %s\n    this project  %s", skill, other, file))
		}
	}
	if len(clashes) > 0 {
		sort.Strings(clashes)
		return "", ProjectClash{filepath.Base(pin.Root), strings.Join(clashes, "\n")}
	}
	if _, err := l.Register(pin.Root); err != nil && !errors.Is(err, ErrAgentRefresh) {
		return "", err
	}
	return ProjectRegistered, nil
}

// Agent is a coding agent that vbear can connect. Command is the program that
// starts it.
type Agent struct {
	Command, Name string
	Connected     func() bool
	Connect       func(binary string) error
}

func (a Agent) Found() bool {
	_, err := exec.LookPath(a.Command)
	return err == nil
}

func (l Library) Agents() []Agent {
	return []Agent{
		{"claude", "Claude Code", ClaudeConnected, l.ConnectClaude},
		{"codex", "Codex", l.CodexConnected, l.ConnectCodex},
	}
}
