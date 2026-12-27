// Harness tools run from immutable runtime copies of the selected release and
// repository extension. They receive the checkout, configuration and private
// state locations through environment variables instead of checkout paths.
package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// ToolInfo describes a runnable tool for a selection.
type ToolInfo struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// ListTools returns the selection's runnable tools in name order.
func (s Selection) ListTools() []ToolInfo {
	tools := s.Tools()
	out := make([]ToolInfo, 0, len(tools))
	for _, name := range sortedKeys(tools) {
		out = append(out, ToolInfo{name, tools[name]})
	}
	return out
}

// StateDir is the private per-repository state directory for harness tools.
func (l Library) StateDir(repository string) (string, error) {
	if !ValidRepositoryID(repository) {
		return "", fmt.Errorf("invalid repository identity %q", repository)
	}
	return filepath.Join(filepath.Dir(l.Dir), "state", RepositorySlug(repository)), nil
}

// ToolRuntime materializes the selection and returns the release and extension roots.
func (l Library) ToolRuntime(s Selection) (release, extension string, err error) {
	release, err = materializeRuntime(filepath.Join(l.Dir, "tool-runtime"), "release", s.Digest, s.Release.Files)
	if err != nil || s.Extension == nil {
		return release, "", err
	}
	extension, err = materializeRuntime(filepath.Join(l.Dir, "tool-runtime"), "extension", s.ExtensionDigest, s.Extension.Files)
	return release, extension, err
}

// A sandboxed agent (for example Codex workspace-write) may read the library
// but not write it. Materialize into a private temporary store instead.
func materializeRuntime(store, kind, digest string, files []File) (string, error) {
	root, err := materializeFiles(filepath.Join(store, kind), digest, files)
	if err == nil || !(errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)) {
		return root, err
	}
	fallback := filepath.Join(os.TempDir(), fmt.Sprintf("vbear-tool-runtime-%d", os.Getuid()))
	if err := os.MkdirAll(fallback, 0700); err != nil {
		return "", err
	}
	if info, err := os.Lstat(fallback); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("unsafe tool runtime directory %s", fallback)
	}
	return materializeFiles(filepath.Join(fallback, kind), digest, files)
}

// ToolEnvironment returns the variables a harness tool receives.
func (l Library) ToolEnvironment(s Selection, releaseRoot, extensionRoot string) ([]string, error) {
	root := CheckoutRoot(s.Workspace)
	env := []string{
		"HARNESS_PROJECT_ROOT=" + root,
		"HARNESS_TOOL_DIR=" + filepath.Join(releaseRoot, "tools"),
		"VBEAR_HARNESS_DIGEST=" + s.Digest,
		"VBEAR_HARNESS_VERSION=" + s.Version,
		// Runtime copies are verified; never let interpreters write caches there.
		"PYTHONDONTWRITEBYTECODE=1",
	}
	if extensionRoot != "" {
		env = append(env, "HARNESS_CONFIG_DIR="+extensionRoot, "VBEAR_EXTENSION_DIGEST="+s.ExtensionDigest)
	}
	if s.Repository != "" {
		state, err := l.StateDir(s.Repository)
		if err != nil {
			return nil, err
		}
		if err = os.MkdirAll(state, 0700); err != nil {
			return nil, err
		}
		env = append(env, "HARNESS_STATE_DIR="+state, "VBEAR_REPOSITORY="+s.Repository)
	}
	return env, nil
}

// ToolCommand prepares a named tool for execution in the selection's checkout.
func (l Library) ToolCommand(s Selection, name string, args []string) (*exec.Cmd, error) {
	tools := s.Tools()
	source, ok := tools[name]
	if !ok {
		names := sortedKeys(tools)
		return nil, fmt.Errorf("unknown harness tool %q; available: %s", name, strings.Join(names, ", "))
	}
	releaseRoot, extensionRoot, err := l.ToolRuntime(s)
	if err != nil {
		return nil, err
	}
	program := filepath.Join(releaseRoot, "tools", name)
	if source == "repository" {
		program = filepath.Join(extensionRoot, "tools", name)
	}
	for _, ext := range s.Extensions {
		if source == ext.source() {
			root, err := materializeRuntime(filepath.Join(l.Dir, "tool-runtime"), "shared", ext.Digest, ext.files)
			if err != nil {
				return nil, err
			}
			program = filepath.Join(root, "tools", name)
		}
	}
	env, err := l.ToolEnvironment(s, releaseRoot, extensionRoot)
	if err != nil {
		return nil, err
	}
	files := s.Files()
	cmd := exec.Command(program, args...)
	if !files["tools/"+name].Executable {
		interpreter := toolInterpreter(name)
		cmd = exec.Command(interpreter[0], append(append(interpreter[1:], program), args...)...)
	}
	cmd.Env = mergeEnvironment(os.Environ(), env)
	return cmd, nil
}

// TestCommands returns the release's own tool test commands, run from a
// private copy so test fixtures never touch the verified runtime. TypeScript
// tests resolve the target project's packages, so they run from nodeProject.
func (l Library) TestCommands(files []File, scratch, nodeProject string) ([]*exec.Cmd, error) {
	if err := writeBundleDirectory(files, scratch); err != nil {
		return nil, err
	}
	tests := filepath.Join(scratch, "tools", "tests")
	var cmds []*exec.Cmd
	add := func(program string, args ...string) {
		cmd := exec.Command(program, args...)
		cmd.Dir = scratch
		cmd.Env = mergeEnvironment(os.Environ(), []string{"PYTHONDONTWRITEBYTECODE=1"})
		cmds = append(cmds, cmd)
	}
	entries, err := os.ReadDir(tests)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("this release has no tools/tests directory")
	} else if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	python := false
	for _, n := range names {
		switch {
		case strings.HasPrefix(n, "test_") && strings.HasSuffix(n, ".py"):
			python = true
		case strings.HasSuffix(n, ".node.mjs"):
			add("node", "--test", filepath.Join("tools", "tests", n))
		case strings.HasSuffix(n, ".node.ts"):
			if nodeProject == "" {
				return nil, fmt.Errorf("tools/tests/%s resolves the target project's TypeScript; pass --node-project DIRECTORY", n)
			}
			add("node", "--experimental-strip-types", "--test", filepath.Join(scratch, "tools", "tests", n))
			cmds[len(cmds)-1].Dir = nodeProject
		case strings.HasPrefix(n, "test_") && strings.HasSuffix(n, ".sh"):
			add("bash", filepath.Join("tools", "tests", n))
		}
	}
	if python {
		add("python3", "-m", "unittest", "discover", "-s", filepath.Join("tools", "tests"), "-p", "test_*.py")
	}
	return cmds, nil
}

func mergeEnvironment(base, overrides []string) []string {
	keys := map[string]bool{}
	for _, kv := range overrides {
		keys[strings.SplitN(kv, "=", 2)[0]] = true
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		if !keys[strings.SplitN(kv, "=", 2)[0]] {
			out = append(out, kv)
		}
	}
	return append(out, overrides...)
}
