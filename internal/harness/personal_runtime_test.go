package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestClaudePersonalLaunchRetiresOnlyLegacyRegistrations(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testPut(t, root, ".agent-harness/skills/old/SKILL.md", "---\nname: previous\ndescription: Previous edition.\n---\n")
	testSkillLink(t, root, ".claude/skills/old", "../../.agent-harness/skills/old")
	view := RepositoryView{Path: root, Legacy: []string{filepath.Join(root, ".claude", "skills", "old", "SKILL.md")}}
	provider := []string{"--plugin-dir", "/selected"}
	cmd, err := claudePersonalArgs(view, provider, []string{"a positional prompt"})
	if err != nil || len(cmd) != 5 || cmd[0] != "--settings" || cmd[4] != "a positional prompt" {
		t.Fatalf("unexpected Claude launch %q: %v", cmd, err)
	}
	var settings struct {
		SkillOverrides map[string]string
		Permissions    struct{ Deny []string }
	}
	if err := json.Unmarshal([]byte(cmd[1]), &settings); err != nil || settings.SkillOverrides["old"] != "off" || settings.SkillOverrides["previous"] != "off" || !slices.Contains(settings.Permissions.Deny, "Skill(previous)") || len(settings.Permissions.Deny) != 4 {
		t.Fatalf("wrong superseded skill rules: %+v, %v", settings, err)
	}
	cmd, err = claudePersonalArgs(view, provider, []string{"--settings", "mine.json", "--disallowed-tools", "Bash", "--", "prompt"})
	if err != nil || !slices.Contains(cmd, "Bash") || !slices.Contains(cmd, "Skill(previous *)") || !slices.Contains(cmd, "mine.json") || cmd[len(cmd)-1] != "prompt" {
		t.Fatalf("lost caller permissions or prompt %q: %v", cmd, err)
	}
}

func TestPersonalRuntimeLeavesCheckoutAndUserSkillsIntact(t *testing.T) {
	lib := fixtureLibrary(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	first, a := testRelease(t, "1")
	second, b := testRelease(t, "2")
	root, err := lib.materializePrimary(a, first)
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.exposePrimary(root); err != nil {
		t.Fatal(err)
	}
	if _, err = lib.materializePrimary(a, first); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "skills", "vbear-primary")
	real, err := filepath.EvalSymlinks(link)
	want, resolveErr := filepath.EvalSymlinks(filepath.Join(root, "files", "skills"))
	if err != nil || resolveErr != nil || real != want {
		t.Fatalf("unexpected discovery root %s: %v", real, err)
	}
	secondRoot, err := lib.materializePrimary(b, second)
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.exposePrimary(secondRoot); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(root, "files", "AGENTS.md")); err != nil {
		t.Fatal("old running sessions lost their release", err)
	}
	testPut(t, secondRoot, "claude/hooks/hooks.json", "{}")
	if _, err = lib.materializePrimary(b, second); err == nil {
		t.Fatal("accepted undeclared plugin content")
	}
	if err = os.Remove(link); err != nil {
		t.Fatal(err)
	}
	testPut(t, home, "skills/vbear-primary/SKILL.md", "user content")
	if err = lib.exposePrimary(root); err == nil {
		t.Fatal("replaced differently owned user skill")
	}
	if testGet(t, home, "skills/vbear-primary/SKILL.md") != "user content" {
		t.Fatal("changed user skill")
	}
}

func TestPersonalLaunchLegacyFilterPreservesExistingPreferences(t *testing.T) {
	root := t.TempDir()
	testPut(t, root, "legacy/SKILL.md", "legacy")
	alias := filepath.Join(root, "alias")
	if err := os.Symlink("legacy", alias); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, "legacy", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := codexSkillSelection([]codexSkillSetting{{Name: "other", Enabled: false}, {Path: real, Enabled: true}}, []string{filepath.Join(alias, "SKILL.md"), real})
	if err != nil || strings.Count(got, tomlString(real)) != 1 || !strings.Contains(got, `name="other"`) || strings.Contains(got, "enabled=true") {
		t.Fatalf("unexpected selection %s: %v", got, err)
	}
}
