package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The test program can stand in for an agent and print what it received.
func TestMain(m *testing.M) {
	if os.Getenv("VBEAR_TEST_HARNESS_ECHO_ARGS") == "1" {
		if err := json.NewEncoder(os.Stdout).Encode(os.Args[1:]); err != nil {
			os.Exit(1)
		}
		return
	}
	if state := os.Getenv("VBEAR_TEST_FAKE_AGENTS"); state != "" {
		os.Exit(runFakeAgent(state, os.Args))
	}
	os.Exit(m.Run())
}

func fakeCodexOnPath(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	target := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(target, content, 0o700); err != nil {
		t.Fatal(err)
	}
	return target
}

func TestRemovedCommandsExplainThatVbearIsLocal(t *testing.T) {
	a, _, _, _ := hostFixture(t)
	a.JSON = false
	stderr := new(bytes.Buffer)
	a.Err = stderr
	calls := [][]string{{"harness", "push"}, {"harness", "pull", "--digest", "x"}, {"harness", "primary", "push"}, {"harness", "primary", "pull"},
		{"harness", "status", "--cloud"}, {"harness", "ui", "--refresh"}}
	for _, name := range append(append([]string{}, removedCommands...), removedOptions...) {
		calls = append(calls, []string{name, "value"})
	}
	for _, args := range calls {
		stderr.Reset()
		if code := a.Run(args); code != 1 || !strings.Contains(stderr.String(), "works only on this computer") || !strings.Contains(stderr.String(), movingHarnessURL) {
			t.Errorf("%q: exit %d, %q", args, code, stderr)
		}
	}
}

func TestRunLeadsToInitInANewProject(t *testing.T) {
	a, _, _, _ := hostFixture(t)
	a.JSON = false
	stderr := new(bytes.Buffer)
	a.Err = stderr
	t.Chdir(t.TempDir())
	if code := a.Run([]string{"run", "claude"}); code != 1 || !strings.Contains(stderr.String(), "inside a Git repository") {
		t.Fatalf("outside Git: exit %d, %q", code, stderr)
	}
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	stderr.Reset()
	if code := a.Run([]string{"run", "claude"}); code != 1 || !strings.Contains(stderr.String(), "run vbear init there first") {
		t.Fatalf("new project: exit %d, %q", code, stderr)
	}
}

func TestHelpDoesNotMentionRemovedCommands(t *testing.T) {
	a, _, out, _ := hostFixture(t)
	a.JSON = false
	for _, args := range [][]string{{"help"}, {"harness", "--help"}, {"init", "--help"}, {"run", "--help"}} {
		out.Reset()
		if code := a.Run(args); code != 0 {
			t.Fatalf("%q: exit %d", args, code)
		}
		for _, word := range []string{"login", "team", "push", "pull", "--cloud", "--refresh"} {
			if strings.Contains(out.String(), word) {
				t.Errorf("%q still mentions %q", args, word)
			}
		}
	}
}
