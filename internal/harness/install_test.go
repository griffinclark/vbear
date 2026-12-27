package harness

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func receivingRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitTest(t, dir, "init", "-q", "-b", "main")
	return dir
}

func gitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Harness Test", "GIT_COMMITTER_NAME=Harness Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_EMAIL=test@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func testRelease(t *testing.T, version string) (Release, string) {
	t.Helper()
	r := Release{Name: "Development policy", Version: version, Source: "Portable fixture", Files: []File{
		{Path: "AGENTS.md", Content: "Use the project lifecycle. " + version},
		{Path: "lifecycle.md", Content: "Record observed behavior."},
		{Path: "skills/check-results/SKILL.md", Content: "---\nname: check-results\ndescription: Verify original behavior.\n---\nRun the check."},
		{Path: "tools/bug", Content: "#!/bin/sh\nprintf '%s\\n' \"$HARNESS_PROJECT_ROOT\"\n", Executable: true},
	}}
	digest, err := r.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return r, digest
}

func testPut(t *testing.T, root, rel, contents string) {
	t.Helper()
	name := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
}
func testGet(t *testing.T, dir, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
func mustInstall(t *testing.T, dir string, r Release, digest string) {
	t.Helper()
	if err := Install(dir, r, digest); err != nil {
		t.Fatal(err)
	}
}

func TestProjectAdapterNamesOnlyInstalledTools(t *testing.T) {
	root := receivingRepo(t)
	r, _ := testRelease(t, "minimal")
	r.Files = r.Files[:2]
	digest, err := r.Digest()
	if err != nil {
		t.Fatal(err)
	}
	mustInstall(t, root, r, digest)
	text := testGet(t, root, ".agent-harness/project.md")
	for _, missing := range []string{"IMPORT.md", "INTEGRATION.md", "./bug", "state/board.json", "state/features"} {
		if strings.Contains(text, missing) {
			t.Errorf("minimal release refers to %q", missing)
		}
	}
	all, _ := testRelease(t, "full")
	for _, path := range []string{"IMPORT.md", "tools/INTEGRATION.md", "tools/project_board.py", "tools/feature_records.py"} {
		all.Files = append(all.Files, File{Path: path, Content: "fixture"})
	}
	digest, err = all.Digest()
	if err != nil {
		t.Fatal(err)
	}
	mustInstall(t, root, all, digest)
	text = testGet(t, root, ".agent-harness/project.md")
	for _, want := range []string{"IMPORT.md", "INTEGRATION.md", "./bug", "state/board.json", "state/features"} {
		if !strings.Contains(text, want) {
			t.Errorf("full release missing %q", want)
		}
	}
}

func TestInstallUpgradeRollbackPreservesRulesAndLiveState(t *testing.T) {
	root := receivingRepo(t)
	old := "# Project\nUse the repository's exact release gate."
	testPut(t, root, "AGENTS.md", old)
	testPut(t, root, "service/AGENTS.md", "Service-specific permissions.")
	initial, first := testRelease(t, "1.0")
	next, second := testRelease(t, "1.1")
	mustInstall(t, root, initial, first)
	if got := testGet(t, root, "AGENTS.md"); got != old+router {
		t.Fatalf("bad router: %q", got)
	}
	if got := testGet(t, root, "service/AGENTS.md"); got != "Service-specific permissions." {
		t.Fatal("changed nested rules")
	}
	if _, err := os.Stat(filepath.Join(root, ".agents/skills/check-results/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude/skills/check-results/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(filepath.Join(root, "bug"), "status").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != root {
		t.Fatalf("shim: %v %s", err, out)
	}
	var board struct {
		ID    string
		Items []any
	}
	if err := json.Unmarshal([]byte(testGet(t, root, ".agent-harness/state/board.json")), &board); err != nil || board.ID != "project-work" || board.Items == nil {
		t.Fatalf("empty board not initialized: %v", err)
	}
	testPut(t, root, ".agent-harness/state/board.json", "{\"items\":[{\"id\":\"task-1\"}]}\n")
	testPut(t, root, ".agent-harness/state/bugs.sqlite", "private bytes")
	gitTest(t, root, "check-ignore", "--quiet", ".agent-harness/state/bugs.sqlite")
	mustInstall(t, root, initial, first)
	mustInstall(t, root, next, second)
	if err := Verify(root, next, second); err != nil {
		t.Fatal(err)
	}
	if err := Verify(root, initial, first); err == nil {
		t.Fatal("old release accepted")
	}
	if err := rollback(root); err != nil {
		t.Fatal(err)
	}
	if err := Verify(root, initial, first); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, root, ".agent-harness/state/bugs.sqlite"); got != "private bytes" {
		t.Fatal("lost records on upgrade rollback")
	}
	if err := rollback(root); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, root, "AGENTS.md"); got != old {
		t.Fatal("lost original instructions")
	}
	if _, err := os.Lstat(filepath.Join(root, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("created Claude entrypoint not removed")
	}
	if got := testGet(t, root, ".agent-harness/state/board.json"); !strings.Contains(got, "task-1") {
		t.Fatal("board lost on uninstall")
	}
	if err := Verify(root, initial, first); err == nil {
		t.Fatal("uninstalled release accepted")
	}
	mustInstall(t, root, initial, first)
	if got := testGet(t, root, ".agent-harness/state/bugs.sqlite"); got != "private bytes" {
		t.Fatal("lost records on reinstall")
	}
}

func TestUpgradeKeepsTheProjectsOwnInstructionEdits(t *testing.T) {
	root := receivingRepo(t)
	testPut(t, root, "AGENTS.md", "# Project")
	initial, first := testRelease(t, "1")
	next, second := testRelease(t, "2")
	mustInstall(t, root, initial, first)
	edited := "# Project\n- A rule added later." + router
	testPut(t, root, "AGENTS.md", edited)
	mustInstall(t, root, next, second)
	if err := Verify(root, next, second); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, root, "AGENTS.md"); got != edited {
		t.Fatalf("changed the project's instructions: %q", got)
	}
	if err := rollback(root); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, root, "AGENTS.md"); got != edited {
		t.Fatalf("rollback lost the project's edit: %q", got)
	}
	// vbear owns its own block, so a change there still stops an upgrade.
	testPut(t, root, "AGENTS.md", strings.Replace(edited, "to every affected path", "sometimes", 1))
	if err := Install(root, next, second); err == nil {
		t.Fatal("accepted an edited router")
	}
}

func TestInstallRejectsCollisionsAndSymlinksBeforeChangingFiles(t *testing.T) {
	release, digest := testRelease(t, "1")
	for _, setup := range []string{"bug", ".agents", ".agents/skills/check-results", "AGENTS.md", ".agent-harness"} {
		t.Run(setup, func(t *testing.T) {
			root := receivingRepo(t)
			outside := t.TempDir()
			name := filepath.Join(root, setup)
			if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
				t.Fatal(err)
			}
			if setup == "bug" {
				testPut(t, root, setup, "existing command")
			} else if err := os.Symlink(outside, name); err != nil {
				t.Fatal(err)
			}
			if err := Install(root, release, digest); err == nil {
				t.Fatal("expected collision")
			}
			if _, err := os.Lstat(filepath.Join(root, receiptPath)); !os.IsNotExist(err) {
				t.Fatal("partial receipt")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) > 0 {
				t.Fatal("outside modified")
			}
			if setup != "AGENTS.md" {
				if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
					t.Fatal("partial entrypoint")
				}
			}
		})
	}
}

func TestVerifyAndRollbackRejectDriftAndInexactRelease(t *testing.T) {
	root := receivingRepo(t)
	initial, first := testRelease(t, "1")
	next, second := testRelease(t, "2")
	mustInstall(t, root, initial, first)
	if err := Verify(root, next, first); err == nil {
		t.Fatal("accepted wrong bytes")
	}
	testPut(t, root, ".agent-harness/lifecycle.md", "edited locally")
	for _, action := range []func() error{func() error { return Verify(root, initial, first) }, func() error { return Install(root, next, second) }, func() error { return rollback(root) }} {
		if err := action(); err == nil {
			t.Fatal("accepted drift")
		}
	}
	if got := testGet(t, root, ".agent-harness/lifecycle.md"); got != "edited locally" {
		t.Fatal("lost edit")
	}
}

func TestRecoverInterruptedRollback(t *testing.T) {
	root := receivingRepo(t)
	initial, first := testRelease(t, "1")
	next, second := testRelease(t, "2")
	mustInstall(t, root, initial, first)
	mustInstall(t, root, next, second)
	repo, err := openRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := repo.head()
	if err != nil {
		t.Fatal(err)
	}
	rec, err := repo.record(id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(transaction{Record: id, Undo: true})
	if err != nil {
		t.Fatal(err)
	}
	testPut(t, repo.store, "pending.json", string(data))
	p := ".agent-harness/AGENTS.md"
	if err := repo.write(p, rec.After[p], rec.Before[p]); err != nil {
		t.Fatal(err)
	}
	if err := repo.lock.Release(); err != nil {
		t.Fatal(err)
	}
	if err := rollback(root); err != nil {
		t.Fatal(err)
	}
	if err := Verify(root, initial, first); err != nil {
		t.Fatalf("retry popped an extra version: %v", err)
	}
}

func TestFreshCloneAttachesCommittedBytes(t *testing.T) {
	root := receivingRepo(t)
	r, digest := testRelease(t, "1")
	mustInstall(t, root, r, digest)
	gitTest(t, root, "add", "-A")
	gitTest(t, root, "-c", "commit.gpgsign=false", "commit", "-qm", "Installed release")
	dest := filepath.Join(t.TempDir(), "second copy")
	gitTest(t, root, "clone", "--quiet", "--local", root, dest)
	mustInstall(t, dest, r, digest)
	if err := Verify(dest, r, digest); err != nil {
		t.Fatal(err)
	}
	if err := rollback(dest); err == nil {
		t.Fatal("rolled back beyond committed baseline")
	}
	next, second := testRelease(t, "2")
	mustInstall(t, dest, next, second)
	if err := rollback(dest); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dest, r, digest); err != nil {
		t.Fatal(err)
	}
}

func TestComparableFileModes(t *testing.T) {
	if comparableMode(0755, "windows") != comparableMode(0666, "windows") {
		t.Fatal("Windows stat cannot express an executable bit")
	}
	if comparableMode(0444, "windows") == comparableMode(0666, "windows") {
		t.Fatal("Windows read-only attribute was ignored")
	}
	if comparableMode(0755, "linux") == comparableMode(0644, "linux") {
		t.Fatal("POSIX executable bit was ignored")
	}
	if comparableMode(0640, "darwin") == comparableMode(0644, "darwin") {
		t.Fatal("POSIX privacy bits were ignored")
	}
}

func rollback(root string) error { _, err := rollbackIfCurrent(root, ""); return err }
