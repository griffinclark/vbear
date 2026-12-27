package harness

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAStuckClaudeCodeDoesNotBlockTheLibrary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	lib := fixtureLibrary(t)
	first, a := testRelease(t, "1")
	second, _ := testRelease(t, "2")
	second.Files[2] = File{Path: "skills/deploy/SKILL.md", Content: projectSkillDoc("deploy", "Go.")}
	if _, err := lib.Publish("", first); err != nil {
		t.Fatal(err)
	}
	b, err := lib.Publish(a, second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.AgentSetup("/opt/vbear"); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n: > '"+started+"'\nsleep 30\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	defer func(wait time.Duration) { claudeWait = wait }(claudeWait)
	claudeWait = 3 * time.Second
	done := make(chan error, 1)
	go func() { done <- lib.SelectPrimary(a, b) }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Claude Code was not asked")
		}
	}
	if err := lib.writeCatalog(func(*Catalog) error { return nil }); err == nil {
		t.Fatal("an unfinished refresh must be reported")
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "no answer within 3s") {
		t.Fatalf("a stuck Claude Code must be reported: %v", err)
	}
	if c, err := lib.Catalog(); err != nil || c.Primary != b {
		t.Fatalf("the choice must be saved: %+v %v", c, err)
	}
}
