package cli

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/griffinclark/vbear/internal/harness"
)

func TestHarnessInstallAndVerifyReportCheckoutAndRelease(t *testing.T) {
	a, l, out, _ := hostFixture(t)
	root := t.TempDir()
	if b, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	t.Chdir(root)
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"install"}, {"install", "."}} {
		if err := a.harnessCommand(context.Background(), args); err == nil || !strings.Contains(err.Error(), "vbear init") || !strings.Contains(err.Error(), "harness import") {
			t.Fatalf("empty library guidance for %q: %v", args, err)
		}
	}
	r := harness.Release{Name: "Demo", Version: "1", Source: "test", Files: []harness.File{{Path: "AGENTS.md"}, {Path: "lifecycle.md"}}}
	digest, err := l.Publish("", r)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"install", "verify"} {
		for _, jsonOutput := range []bool{false, true} {
			out.Reset()
			a.JSON = jsonOutput
			if err := a.harnessCommand(context.Background(), []string{op, "."}); err != nil {
				t.Fatal(err)
			}
			if jsonOutput {
				var info struct {
					Path, Digest string
					ResolvedPath string `json:"resolved_path"`
				}
				if err := json.Unmarshal(out.Bytes(), &info); err != nil || info.Path != "." || info.ResolvedPath != root || info.Digest != digest {
					t.Fatalf("unexpected %s response: %s, %v", op, out, err)
				}
			} else if !strings.Contains(out.String(), root) || !strings.Contains(out.String(), digest) {
				t.Fatalf("missing checkout or digest in %s response: %s", op, out)
			}
		}
	}
}
