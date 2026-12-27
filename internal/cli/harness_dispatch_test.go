package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/internal/harness"
)

// The subprocess stands in for the named provider and inspects its actual
// working directory and harness environment after normal CLI dispatch.
func TestHarnessDispatchFakeProvider(t *testing.T) {
	if os.Getenv("VBEAR_TEST_DISPATCH_PROVIDER") != "1" {
		return
	}
	args := os.Args[len(os.Args)-3:]
	if args[0] != "--" || os.Getenv("VBEAR_HARNESS_DIGEST") != args[2] {
		t.Fatalf("unexpected provider arguments or release: %q, %q", args, os.Getenv("VBEAR_HARNESS_DIGEST"))
	}
	want, err := os.Stat(args[1])
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(".")
	if err != nil || !os.SameFile(got, want) {
		t.Fatalf("provider launched outside %q: %v", args[1], err)
	}
	fmt.Println("provider confirmed repository and release")
}

func TestConcurrentPersonalLaunchesWaitForOwners(t *testing.T) {
	_, lib, _, _ := hostFixture(t)
	provider := fakeCodexOnPath(t)
	t.Setenv("PATH", filepath.Dir(provider)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("VBEAR_TEST_HARNESS_ECHO_ARGS", "1")
	r := harness.Release{Name: "Shared", Version: "1", Source: "Fixture", Files: []harness.File{
		{Path: "AGENTS.md", Content: "Read the instructions."}, {Path: "lifecycle.md", Content: "Check the result."},
	}}
	digest, err := lib.Publish("", r)
	if err != nil {
		t.Fatal(err)
	}
	first, second := t.TempDir(), t.TempDir()
	for _, dir := range []string{first, second} {
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
		if _, err := lib.Register(dir); err != nil {
			t.Fatal(err)
		}
	}
	start := func(ctx context.Context, dir string) <-chan error {
		done := make(chan error, 1)
		go func() {
			var out, stderr bytes.Buffer
			app := New("test", new(bytes.Buffer), &out, &stderr)
			err := app.harnessCommand(ctx, []string{"run", dir, "codex", "--ignore-user-config"})
			if err == nil && !strings.Contains(out.String(), digest) {
				err = fmt.Errorf("provider did not receive the common primary: %s", out.String())
			}
			done <- err
		}()
		return done
	}
	for _, tc := range []struct{ name, lock, other string }{
		{"shared catalog", filepath.Join(lib.Dir, "catalog.lock"), second},
		{"same checkout", filepath.Join(first, ".git", "vbear-harness", "install.lock"), first},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lock, err := config.AcquireLock(tc.lock)
			if err != nil {
				t.Fatal(err)
			}
			firstResult := start(t.Context(), first)
			secondResult := start(t.Context(), tc.other)
			short, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			canceled := <-start(short, first)
			cancel()
			lock.Release()
			firstErr, secondErr := <-firstResult, <-secondResult
			if !errors.Is(canceled, context.DeadlineExceeded) || firstErr != nil || secondErr != nil {
				t.Fatalf("canceled=%v, launches=%v / %v", canceled, firstErr, secondErr)
			}
		})
	}
}

func TestHarnessRunUsesEnclosingGitCheckout(t *testing.T) {
	a, l, out, _ := hostFixture(t)
	stderr := new(bytes.Buffer)
	a.Err = stderr
	t.Setenv("VBEAR_CONFIG_DIR", t.TempDir())
	t.Setenv("VBEAR_TEST_DISPATCH_PROVIDER", "1")
	bin := t.TempDir()
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := os.ReadFile(testBinary)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	outer := t.TempDir()
	nested := filepath.Join(outer, "vendor", "other")
	release := harness.Release{Name: "Test harness", Source: "fixture", Files: []harness.File{
		{Path: "AGENTS.md", Content: "Read the harness."}, {Path: "lifecycle.md", Content: "Verify the change."},
	}}
	base := ""
	for _, tc := range []struct{ root, version, provider string }{{outer, "1", "codex"}, {nested, "2", "claude"}} {
		binaryName := tc.provider
		if runtime.GOOS == "windows" {
			binaryName += ".exe"
		}
		if err := os.WriteFile(filepath.Join(bin, binaryName), provider, 0700); err != nil {
			t.Fatal(err)
		}
		subdir := filepath.Join(tc.root, "src")
		if err := os.MkdirAll(subdir, 0700); err != nil {
			t.Fatal(err)
		}
		if b, err := exec.Command("git", "-C", tc.root, "init", "-q").CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
		release.Version = tc.version
		digest, err := l.Publish(base, release)
		if err != nil {
			t.Fatal(err)
		}
		base = digest
		if err := l.RepositoryAction("install", tc.root, digest); err != nil {
			t.Fatal(err)
		}
		t.Chdir(subdir)
		out.Reset()
		if code := a.Run([]string{"run", tc.provider, "-test.run=^TestHarnessDispatchFakeProvider$", "--", tc.root, digest}); code != 0 || !strings.Contains(out.String(), "provider confirmed repository and release") {
			t.Fatalf("%s from %s: exit %d, stdout %q, stderr %q", tc.provider, subdir, code, out, stderr)
		}
		t.Run(tc.provider+" args with local model", func(t *testing.T) {
			t.Setenv("VBEAR_TEST_HARNESS_ECHO_ARGS", "1")
			if a.Run([]string{"harness", "codex-model", "standalone-fixture"}) != 0 {
				t.Fatal(stderr)
			}
			args := []string{"exec", "-c", "model_reasoning_effort=\"low\"", "read the repository"}
			want := args
			if tc.provider == "codex" {
				want = append([]string{"-c", "model=\"standalone-fixture\""}, args...)
			}
			out.Reset()
			if a.Run(append([]string{"run", tc.provider}, args...)) != 0 {
				t.Fatal(stderr)
			}
			var got []string
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || !slices.Equal(got, want) {
				t.Fatalf("provider arguments %q, want %q: %v", got, want, err)
			}
			if a.Run([]string{"harness", "codex-model", "--clear"}) != 0 {
				t.Fatal(stderr)
			}
		})
	}
	if err := os.WriteFile(filepath.Join(nested, ".vbear", "harness.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if code := a.Run([]string{"run", "claude"}); code == 0 || !strings.Contains(stderr.String(), "read repository harness receipt") {
		t.Fatalf("invalid nested receipt: exit %d, stderr %q", code, stderr)
	}
	stderr.Reset()
	if code := a.Run([]string{"run", "--no-sync", "claude"}); code == 0 || !strings.Contains(stderr.String(), "usage: vbear run") {
		t.Fatalf("explicit legacy invocation: exit %d, stderr %q", code, stderr)
	}
}

// Launch the normal UI entry point from a registered checkout. A repository
// scope requires an explicit user choice or saved link.
func TestRegisteredCheckoutLaunchOpensPrimaryWorkbench(t *testing.T) {
	app, lib, _, _ := hostFixture(t)
	release := harness.Release{Name: "Base", Version: "1", Source: "Fixture", Files: []harness.File{
		{Path: "AGENTS.md", Content: "Read the guide."}, {Path: "lifecycle.md", Content: "Verify the result."},
	}}
	if _, err := lib.Publish("", release); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Register(repo); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "index.html"), []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var launched string
	app.OpenURL = func(link string) error { launched = link; cancel(); return nil }
	if err := app.harnessCommand(ctx, []string{"ui", "--assets", assets}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(launched, "/open?session=") || strings.Contains(launched, "#") {
		t.Fatal("expected a private Workbench launch URL without a selected repository")
	}
}
