package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/internal/harness"
)

func hostFixture(t *testing.T) (*App, harness.Library, *bytes.Buffer, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("VBEAR_DATA_DIR", t.TempDir())
	out := new(bytes.Buffer)
	a := New("test", new(bytes.Buffer), out, new(bytes.Buffer))
	a.JSON = true
	l, err := harness.OpenLibrary()
	if err != nil {
		t.Fatal(err)
	}
	return a, l, out, filepath.Join(home, "AGENTS.md")
}

func TestHarnessHostRoundTripPreservesHumanEditsAndExistingPolicy(t *testing.T) {
	a, l, _, name := hostFixture(t)
	original := "# Preferences\r\n\r\n### Daily coding harness sync\r\n\r\nRun the existing gate.\r\n\r\n## Elsewhere\r\nUse the existing release checks.\r\n"
	if err := os.WriteFile(name, []byte(original), 0640); err != nil {
		t.Fatal(err)
	}
	enroll := func(all bool) {
		t.Helper()
		var args []string
		if all {
			args = []string{"--all"}
		}
		if err := a.harnessEnrollment(l, "enroll", args); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	enroll(false)
	scoped := read()
	if !strings.Contains(scoped, scopedDailyText) || !strings.Contains(scoped, "Run the existing gate.") {
		t.Fatal("original route or vbear route missing")
	}
	enroll(false)
	if read() != scoped {
		t.Fatal("duplicate enrollment")
	}
	backups, err := filepath.Glob(filepath.Join(filepath.Dir(name), "vbear-enrollment", "*.md"))
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	backup, err := os.ReadFile(backups[0])
	if err != nil || string(backup) != original {
		t.Fatal("no exact original backup")
	}
	if err := config.CheckPrivatePath(backups[0], false); err != nil {
		t.Fatal(err)
	}
	const earlier = "An older build wrote this."
	known := earlierDailyTexts
	t.Cleanup(func() { earlierDailyTexts = known })
	earlierDailyTexts = append(slices.Clone(known), fmt.Sprintf("%x", sha256.Sum256([]byte(earlier))))
	if err := os.WriteFile(name, []byte(strings.Replace(scoped, scopedDailyText, earlier, 1)), 0640); err != nil {
		t.Fatal(err)
	}
	enroll(false)
	if read() != scoped {
		t.Fatal("did not replace the paragraph an older build wrote")
	}
	edited := strings.Replace(scoped, "existing release checks", "reviewed release checks", 1)
	if err := os.WriteFile(name, []byte(edited), 0640); err != nil {
		t.Fatal(err)
	}
	enroll(true)
	if !strings.Contains(read(), allDailyText) {
		t.Fatal("host-wide opt in did not apply")
	}
	if err := a.harnessEnrollment(l, "unenroll", nil); err != nil {
		t.Fatal(err)
	}
	if read() != strings.Replace(original, "existing release checks", "reviewed release checks", 1) {
		t.Fatal("user edits or previous rules changed on unenrollment")
	}
}

func TestHarnessHostEditsTheRealFileBehindDotfileLinks(t *testing.T) {
	a, l, _, name := hostFixture(t)
	dotfiles := t.TempDir()
	original := "# Rules kept in dotfiles\n"
	real := filepath.Join(dotfiles, "codex-rules.md")
	if err := os.WriteFile(real, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, name); err != nil {
		t.Skip("links are not available:", err)
	}
	home := filepath.Join(dotfiles, "home")
	if err := os.Symlink(filepath.Dir(name), home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", home)
	if err := a.harnessEnrollment(l, "enroll", nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(real); err != nil || !strings.Contains(string(b), scopedDailyText) {
		t.Fatalf("%s %v", b, err)
	}
	if err := a.harnessEnrollment(l, "unenroll", nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(real); err != nil || string(b) != original {
		t.Fatalf("%s %v", b, err)
	}
	if info, err := os.Lstat(name); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("replaced the user's link", err)
	}
}

func TestHarnessHostUnenrollRejectsEditedOrUnownedParagraph(t *testing.T) {
	a, l, _, name := hostFixture(t)
	if err := os.WriteFile(name, []byte("# Custom personal rules\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.harnessEnrollment(l, "enroll", nil); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(src), "vbear harness daily", "a different command", 1)
	if err := os.WriteFile(name, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.harnessEnrollment(l, "unenroll", nil); err == nil {
		t.Fatal("removed edited paragraph")
	}
	got, err := os.ReadFile(name)
	if err != nil || string(got) != edited {
		t.Fatal("human changes overwritten")
	}
}

func TestHarnessHostDailyComparesPinWithLibrary(t *testing.T) {
	a, l, out, _ := hostFixture(t)
	root := t.TempDir()
	if o, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatal(string(o), err)
	}
	initial := harness.Release{Name: "Test harness", Version: "1", Source: "fixture", Files: []harness.File{{Path: "AGENTS.md", Content: "Read the release."}, {Path: "lifecycle.md", Content: "Keep evidence."}}}
	first, err := l.Publish("", initial)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.RepositoryAction("install", root, first); err != nil {
		t.Fatal(err)
	}
	next := initial
	next.Version = "2"
	t.Chdir(filepath.Join(root, ".agent-harness"))
	daily := func() dailyReport {
		t.Helper()
		out.Reset()
		if err := a.harnessDaily(context.Background(), l, nil); err != nil {
			t.Fatal(err)
		}
		var report dailyReport
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	if r := daily(); r.Status != "current" || r.Installed != first {
		t.Fatalf("daily before an update: %#v", r)
	}
	second, err := l.Publish(first, next)
	if err != nil {
		t.Fatal(err)
	}
	if r := daily(); r.Status != "current" {
		t.Fatalf("a release that nobody chose is not an update: %#v", r)
	}
	if err := l.SelectPrimary(first, second); err != nil {
		t.Fatal(err)
	}
	if r := daily(); r.Status != "update_available" || r.Current != second || r.Installed != first {
		t.Fatalf("daily after an update: %#v", r)
	}
	if err := harness.Verify(root, initial, first); err != nil {
		t.Fatal("daily modified checkout", err)
	}
}

// Exercise native chmod/stat and the portable inventory on every CI platform.
// Windows preserves this bit in the release metadata, independent of executable
// filename extensions or NTFS's read-only attribute.
func TestHarnessHostExecutableInventoryRoundTrip(t *testing.T) {
	_, library, _, _ := hostFixture(t)
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	r := harness.Release{Name: "Mode fixture", Version: "1", Source: "test", Files: []harness.File{
		{Path: "AGENTS.md", Content: "Read."}, {Path: "lifecycle.md", Content: "Verify."}, {Path: "tools/report.sh", Content: "#!/bin/sh\nprintf done\n", Executable: true},
	}}
	d, err := library.Publish("", r)
	if err != nil {
		t.Fatal(err)
	}
	if err := harness.Install(root, r, d); err != nil {
		t.Fatal(err)
	}
	got, err := harness.ImportCheckout(root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := got.Digest()
	if err != nil || id != d {
		t.Fatal("portable executable metadata changed", id, err)
	}
	if err := harness.Verify(root, r, d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".agent-harness", "tools", "report.sh"), []byte("#!/bin/sh\nprintf checked\n"), 0755); err != nil {
		t.Fatal(err)
	}
	candidate, err := harness.Capture(root, r, "2", []string{"tools/report.sh"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range candidate.Files {
		if f.Path == "tools/report.sh" && !f.Executable {
			t.Fatal("capture discarded executable mode")
		}
	}
	if err := harness.Verify(root, r, d); err == nil {
		t.Fatal("accepted edited bytes")
	}
}
