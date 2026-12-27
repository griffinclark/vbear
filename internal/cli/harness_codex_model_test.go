package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/griffinclark/vbear/internal/harness"
)

func TestHarnessCodexModelPrecedence(t *testing.T) {
	a, l, _, _ := hostFixture(t)
	if err := a.harnessCodexModel(l, []string{"standalone/fixture:1.2"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args     []string
		useLocal bool
	}{
		{nil, true},
		{[]string{"exec", "-c", "model_reasoning_effort=low", "--json", "prompt"}, true},
		{[]string{"exec", "--config=tools.enabled=true", "--", "--model=literal-prompt"}, true},
		{[]string{"-m", "mine"}, false}, {[]string{"exec", "--model=mine"}, false}, {[]string{"-mmine"}, false},
		{[]string{"exec", "--profile", "work"}, false}, {[]string{"--profile=work"}, false}, {[]string{"-pwork"}, false},
		{[]string{"--config", " model = 'mine' "}, false}, {[]string{"exec", "-c", "model=mine"}, false},
		{[]string{"-c=model=mine"}, false}, {[]string{"-cmodel=mine"}, false}, {[]string{"--config=model=mine"}, false},
		{[]string{"--oss"}, false}, {[]string{"--local-provider=ollama"}, false}, {[]string{"-c", "model_provider=local"}, false},
	} {
		want := tc.args
		if tc.useLocal {
			want = append([]string{"-c", `model="standalone/fixture:1.2"`}, tc.args...)
		}
		got, err := harnessLaunchArgs(l, "codex", tc.args)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("args %q: got %q, want %q: %v", tc.args, got, want, err)
		}
	}
}

func TestHarnessCodexModelIsHostLocal(t *testing.T) {
	a, l, out, _ := hostFixture(t)
	release := harness.Release{Name: "Test harness", Version: "1", Source: "fixture", Files: []harness.File{
		{Path: "AGENTS.md", Content: "Read the harness."}, {Path: "lifecycle.md", Content: "Verify the change."},
	}}
	if _, err := l.Publish("", release); err != nil {
		t.Fatal(err)
	}
	assertQuery := func(want string) {
		t.Helper()
		out.Reset()
		if a.Run([]string{"harness", "codex-model"}) != 0 {
			t.Fatal(a.Err)
		}
		var response struct{ Model string }
		if err := json.Unmarshal(out.Bytes(), &response); err != nil || response.Model != want {
			t.Fatalf("saved model %s, want %q: %v", out, want, err)
		}
	}
	assertQuery("")
	if a.Run([]string{"harness", "codex-model", "standalone-fixture"}) != 0 {
		t.Fatal(a.Err)
	}
	for _, invalid := range []string{"", "--extra", "bad model", "a\"\nmodel_provider=", strings.Repeat("x", 129)} {
		if a.Run([]string{"harness", "codex-model", invalid}) == 0 {
			t.Fatalf("accepted invalid model %q", invalid)
		}
	}
	assertQuery("standalone-fixture")
	out.Reset()
	if a.Run([]string{"harness", "export", "-"}) != 0 || strings.Contains(out.String(), "standalone-fixture") {
		t.Fatalf("unexpected portable export: %s, %s", out, a.Err)
	}
	if err := os.WriteFile(filepath.Join(l.Dir, "codex-model"), []byte("invalid model"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := harnessLaunchArgs(l, "codex", nil); err == nil {
		t.Fatal("silently ignored an invalid host preference")
	}
	args := []string{"--model", "explicit"}
	if got, err := harnessLaunchArgs(l, "codex", args); err != nil || !slices.Equal(got, args) {
		t.Fatal(got, err)
	}
	if a.Run([]string{"harness", "codex-model", "--clear"}) != 0 {
		t.Fatal(a.Err)
	}
	assertQuery("")
	if args, err := harnessLaunchArgs(l, "codex", []string{"exec"}); err != nil || !slices.Equal(args, []string{"exec"}) {
		t.Fatal(args, err)
	}
}
