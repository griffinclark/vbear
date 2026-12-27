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

	"github.com/griffinclark/vbear/internal/harness"
)

func TestHarnessConfigSwitchesSharedExtensions(t *testing.T) {
	t.Setenv("VBEAR_DATA_DIR", t.TempDir())
	run := func(args ...string) (string, string, int) {
		t.Helper()
		var out, errs bytes.Buffer
		code := New("test", strings.NewReader(""), &out, &errs).Run(args)
		return out.String(), errs.String(), code
	}
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := run(args...)
		if code != 0 {
			t.Fatalf("%v: %s", args, errs)
		}
		return out
	}

	source := t.TempDir()
	for name, content := range map[string]string{
		"extension.json": `{"title":"Open source","description":"Upstream habits.","suggest":[["LICENSE*"]]}`,
		"rules.md":       "# Rules",
	} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var saved struct{ Digest string }
	if err := json.Unmarshal([]byte(ok("--json", "harness", "subharness", "save", "open-source", source, "--version", "1")), &saved); err != nil {
		t.Fatal(err)
	}
	ok("harness", "subharness", "save", "open-source", source, "--version", "2", "--base", saved.Digest)

	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://github.com/owner/repo.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "LICENSE"), []byte("Apache"), 0600); err != nil {
		t.Fatal(err)
	}
	if out := ok("harness", "config", repo); !strings.Contains(out, "[ ] Open source (open-source) · Suggested") {
		t.Fatalf("list %q", out)
	}
	// The test runs outside repo, so repo counts as another project.
	const also = "--also=github.com/owner/repo"
	for _, target := range []string{repo, "github.com/owner/repo"} {
		if _, errs, code := run("harness", "config", target, "--on", "open-source"); code == 0 || !strings.Contains(errs, "--also github.com/owner/repo") {
			t.Fatalf("switched another project without agreement: %q", errs)
		}
	}
	if out := ok("harness", "config", repo, "--on", "open-source", also); !strings.Contains(out, "[x] Open source (open-source)\n") {
		t.Fatalf("switched list %q", out)
	}
	if _, errs, code := run("harness", "config", repo, "--off", "open-source", "--on", "typo", also); code == 0 || !strings.Contains(errs, "typo") {
		t.Fatalf("accepted an unknown name: %q", errs)
	}
	var project harness.ProjectConfig
	if err := json.Unmarshal([]byte(ok("--json", "harness", "config", repo)), &project); err != nil {
		t.Fatal(err)
	}
	if len(project.Extensions) != 1 || !project.Extensions[0].On || project.Extensions[0].Version != "2" {
		t.Fatalf("a refused change was partly saved: %+v", project)
	}
	exported := filepath.Join(t.TempDir(), "copy")
	ok("harness", "subharness", "export", "open-source", exported)
	if body, err := os.ReadFile(filepath.Join(exported, "rules.md")); err != nil || string(body) != "# Rules" {
		t.Fatalf("exported %q %v", body, err)
	}
	if out := ok("harness", "config", "github.com/owner/repo", "--off", "open-source", also); !strings.Contains(out, "[ ] Open source") {
		t.Fatalf("could not switch by repository identity: %q", out)
	}
	ok("harness", "config", repo, "--on", "open-source", also)
	if _, errs, code := run("harness", "subharness", "delete", "open-source"); code == 0 || !strings.Contains(errs, "--also github.com/owner/repo") {
		t.Fatalf("deleted a subharness another project uses: %q", errs)
	}
	if out := ok("harness", "subharness", "delete", "open-source", "--also", "github.com/owner/repo"); !strings.Contains(out, "restore open-source") {
		t.Fatalf("delete %q", out)
	}
	if out := ok("harness", "config", repo); !strings.Contains(out, "None yet") {
		t.Fatalf("empty list %q", out)
	}
	if out := ok("harness", "subharness", "list"); !strings.Contains(out, "Deleted: open-source 2") {
		t.Fatalf("list %q", out)
	}
	if out := ok("harness", "subharness", "show", "open-source"); !strings.Contains(out, "is deleted") || !strings.Contains(out, saved.Digest) {
		t.Fatalf("a deleted subharness hides its versions: %q", out)
	}
	ok("harness", "subharness", "restore", "open-source", "--only", "github.com/owner/repo")
	if out := ok("harness", "config", repo); !strings.Contains(out, "[x] Open source") {
		t.Fatalf("restore did not switch it back on: %q", out)
	}
	if _, errs, code := run("harness", "subharness", "delete", "open-source", "--base", "x"); code == 0 || !strings.Contains(errs, "--base does not apply") {
		t.Fatalf("accepted a flag the command ignores: %q", errs)
	}
	rules := t.TempDir()
	if err := os.WriteFile(filepath.Join(rules, "project.md"), []byte("Rules."), 0600); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := run("harness", "extension", "import", "github.com/owner/repo", rules, "1"); code == 0 || !strings.Contains(errs, "is not the current project") {
		t.Fatalf("the older command replaced another project's rules: %q", errs)
	}
	ok("harness", "extension", "import", "github.com/owner/repo", rules, "1", also)
	if out := ok("harness", "subharness", "show", "open-source"); !strings.Contains(out, "rules.md") || strings.Count(out, "\n  2 ") != 1 {
		t.Fatalf("show %q", out)
	}
}

func TestToolTestsRunFromAnExportedRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("release tool tests run in a POSIX shell")
	}
	t.Setenv("VBEAR_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tools", "tests"), 0700); err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]int{"exit 0\n": 0, "exit 3\n": 1} {
		if err := os.WriteFile(filepath.Join(dir, "tools", "tests", "test_edit.sh"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var out, errs bytes.Buffer
		if code := New("test", strings.NewReader(""), &out, &errs).Run([]string{"harness", "test-tools", "--release", dir}); (code == 0) != (want == 0) {
			t.Fatalf("%q: exit %d, %s%s", body, code, out.String(), errs.String())
		}
	}
}

func TestAgentSetupInstallsCommands(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, "data")
	claude := filepath.Join(home, ".claude")
	t.Setenv("VBEAR_DATA_DIR", data)
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Chdir(home)
	own := filepath.Join(claude, "skills", "vbear-subharness-update", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(own), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte("the user's own skill"), 0600); err != nil {
		t.Fatal(err)
	}
	name := "vbear"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(home, "bin", name)
	if err := os.Mkdir(filepath.Dir(binary), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	setup := func(arg string) (string, int) {
		var out, errs bytes.Buffer
		code := New("test", strings.NewReader(""), &out, &errs).Run([]string{"harness", "agent-setup", "--binary", arg})
		return errs.String(), code
	}
	relative := "." + string(filepath.Separator) + filepath.Join("bin", name)
	if message, code := setup(relative); code == 0 || !strings.Contains(message, "was not written by vbear") {
		t.Fatalf("replaced the user's file: %s", message)
	}
	if _, err := os.Stat(filepath.Join(data, "agent-integration")); err == nil {
		t.Fatal("a refused setup changed the plugins")
	}
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	if _, code := setup(filepath.Join(home, "missing")); code == 0 {
		t.Fatal("accepted a binary that does not exist")
	}
	// Commands keep the full path, because agents run them from other folders.
	t.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, arg := range []string{relative, name} {
		if message, code := setup(arg); code != 0 {
			t.Fatal(message)
		}
		body, err := os.ReadFile(filepath.Join(claude, "skills", "vbear-config", "SKILL.md"))
		before, _, _ := strings.Cut(string(body), "' --json harness config")
		written := before[strings.LastIndex(before, "'")+1:]
		same := false
		if a, statErr := os.Stat(written); statErr == nil {
			b, _ := os.Stat(binary)
			same = os.SameFile(a, b)
		}
		if err != nil || !filepath.IsAbs(written) || !same {
			t.Fatalf("%s became %q %v", arg, written, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); err == nil {
		t.Fatal("created a Codex home")
	}
}

func TestSubharnessCommandsExplainAnEmptyLibrary(t *testing.T) {
	t.Setenv("VBEAR_DATA_DIR", t.TempDir())
	run := func(args ...string) (string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		if code := New("test", strings.NewReader(""), &out, &errs).Run(append([]string{"harness", "subharness"}, args...)); code != 0 {
			t.Fatalf("%v: %s", args, errs.String())
		}
		return out.String(), errs.String()
	}
	if out, _ := run("list"); !strings.Contains(out, "No subharnesses yet") {
		t.Fatalf("list %q", out)
	}
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "extension.json"), []byte(`{"title":"Tidy","description":"Keep it tidy."}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "rules.md"), []byte("# Tidy"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, note := run("save", "tidy", source); !strings.Contains(note, "No general harness is chosen") {
		t.Fatalf("saved rules look active: %q", note)
	}
}
