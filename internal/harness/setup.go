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
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const claudePlugin = "vbear@vbear-local"

// claudeWait is long enough for a Claude Code command on a slow computer.
var claudeWait = time.Minute

// NewRelease reads a harness from files and leaves out the skills named in
// skip. It returns the names that it left out.
func NewRelease(files fs.FS, name, version, source string, skip map[string]string) (Release, []string, error) {
	r := Release{Name: name, Version: version, Source: source}
	err := fs.WalkDir(files, ".", func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, p)
		if err == nil {
			r.Files = append(r.Files, File{Path: p, Content: string(data)})
		}
		return err
	})
	if err != nil {
		return r, nil, err
	}
	skills, err := primarySkills(r)
	if err != nil {
		return r, nil, err
	}
	left := []string{}
	for skill, document := range skills {
		if skip[skill] == "" {
			continue
		}
		left = append(left, skill)
		kept := r.Files[:0]
		for _, file := range r.Files {
			if !strings.HasPrefix(file.Path, document.location+"/") {
				kept = append(kept, file)
			}
		}
		r.Files = kept
	}
	sort.Strings(left)
	return r, left, nil
}

// ProjectSkills maps the name of each skill that the project owns to its file.
func ProjectSkills(dir string) (map[string]string, error) {
	repo, err := openRepo(dir)
	if err != nil {
		return nil, err
	}
	defer repo.lock.Release()
	view, err := repo.resolveSkills("", map[string]ScopedSkill{})
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, skill := range view.Skills {
		files[skill.Name] = filepath.Join(repo.root, filepath.FromSlash(skill.location), "SKILL.md")
	}
	return files, nil
}

// ReleaseSkills maps the name of each skill in a release to its file.
func (l Library) ReleaseSkills(digest string) (map[string]string, error) {
	skills, err := l.readPrimarySkills(digest)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for name, skill := range skills {
		files[name] = path.Join(skill.location, "SKILL.md")
	}
	return files, nil
}

// StableBinary returns a path to the running program that keeps working after
// an upgrade. Package managers run a versioned file through a fixed link.
func StableBinary() (string, error) {
	running, err := os.Executable()
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(running)
	if err != nil {
		return "", err
	}
	places := filepath.SplitList(os.Getenv("PATH"))
	if home, err := os.UserHomeDir(); err == nil {
		places = append([]string{filepath.Join(home, ".local", "bin")}, places...)
	}
	if prefix, _, ok := strings.Cut(filepath.ToSlash(real), "/Cellar/"); ok {
		places = append([]string{filepath.Join(filepath.FromSlash(prefix), "bin")}, places...)
	}
	for _, place := range places {
		if !filepath.IsAbs(place) {
			continue
		}
		link := filepath.Join(place, filepath.Base(real))
		if target, err := filepath.EvalSymlinks(link); err == nil && target == real {
			return link, nil
		}
	}
	return real, nil
}

// ClaudeConnected reports whether Claude Code already loads the vbear plugin.
func ClaudeConnected() bool {
	connected, _ := claudeConnected()
	return connected
}

func claudeConnected() (bool, error) {
	if _, err := exec.LookPath("claude"); err != nil {
		return false, nil
	}
	out, err := runClaudePlugin("list", "--json")
	if err != nil {
		return false, err
	}
	var plugins []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.Unmarshal(out, &plugins); err != nil {
		return false, fmt.Errorf("claude plugin list: %w", err)
	}
	for _, plugin := range plugins {
		if plugin.ID == claudePlugin && plugin.Enabled {
			return true, nil
		}
	}
	return false, nil
}

// CodexConnected reports whether vbear manages this Codex profile.
func (l Library) CodexConnected() bool {
	home, err := codexHome()
	if err != nil {
		return false
	}
	_, err = os.Stat(l.nativeRecord(home))
	return err == nil
}

// ConnectClaude installs or refreshes the local plugin and the vbear commands.
func (l Library) ConnectClaude(binary string) error {
	lock, err := l.lockClaude()
	if err != nil {
		return err
	}
	defer lock.Release()
	if _, err := l.AgentSetup(binary); err != nil {
		return err
	}
	home, _, err := AgentHomes()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if _, err := InstallCommands(binary, home); err != nil {
		return err
	}
	market := filepath.Join(filepath.Dir(l.Dir), "agent-integration", "claude")
	// Each step succeeds again when it was already done. An update reaches a
	// Claude Code version that keeps its own copy of the plugin.
	for _, args := range [][]string{{"marketplace", "add", market}, {"install", claudePlugin}, {"update", claudePlugin}} {
		if err := claudePluginCommand(args...); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(l.Dir, "claude-refresh.pending")); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func claudePluginCommand(args ...string) error {
	_, err := runClaudePlugin(args...)
	return err
}

func runClaudePlugin(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), claudeWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", append([]string{"plugin"}, args...)...)
	// A child of Claude Code can keep the output open after it ends.
	cmd.WaitDelay = time.Second
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	err := cmd.Run()
	if ctx.Err() != nil {
		err = fmt.Errorf("no answer within %s", claudeWait)
	}
	if err != nil {
		return nil, fmt.Errorf("claude plugin %s: %w\n%s", args[0], err, strings.TrimSpace(problem.String()+"\n"+out.String()))
	}
	return out.Bytes(), nil
}

// ConnectCodex installs the vbear commands and adds the harness to the user's
// Codex settings.
func (l Library) ConnectCodex(binary string) error {
	_, home, err := AgentHomes()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if _, err := InstallCommands(binary, home); err != nil {
		return err
	}
	return l.CodexSetup(false)
}
