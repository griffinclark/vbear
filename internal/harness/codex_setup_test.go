package harness

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexSetupRealProviderRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("Codex is not installed")
	}
	lib := fixtureLibrary(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	r, _ := testRelease(t, "1")
	for i, f := range r.Files {
		if f.Path == "skills/check-results/SKILL.md" {
			r.Files[i].Content = projectSkillDoc("check-results", "first primary")
		}
	}
	r.Files = append(r.Files, File{Path: "skills/check-results/related/SKILL.md", Content: projectSkillDoc("related-check", "nested primary")})
	a, err := lib.Publish("", r)
	if err != nil {
		t.Fatal(err)
	}
	project := receivingRepo(t)
	mustInstall(t, project, r, a)
	if _, err := lib.Register(project); err != nil {
		t.Fatal(err)
	}
	original := "Human instructions.\n<!-- vbear:codex-plugin-startup -->\nRun the host integration.\n<!-- /vbear:codex-plugin-startup -->\n"
	testPut(t, home, "AGENTS.md", original)
	testPut(t, home, "config.toml", "model = \"custom-model\"\n[[skills.config]]\nname = \"preexisting\"\nenabled = false\n")
	if err := lib.CodexSetup(false); err != nil {
		t.Fatal(err)
	}
	if err := lib.CodexSetup(false); err != nil {
		t.Fatal(err)
	}
	router := testGet(t, home, "AGENTS.md")
	if strings.Count(router, nativeStart) != 1 || !strings.Contains(router, original) || !strings.Contains(router, a) {
		t.Fatal("incorrect primary instructions", router)
	}
	var observed struct {
		Data []struct {
			Skills []struct {
				Path, Name string
				Enabled    bool
			}
		}
	}
	if err := withCodexRPC(home, nil, func(call codexCall) error {
		return call("skills/list", map[string]any{"cwds": []string{project}, "forceReload": true}, &observed)
	}); err != nil {
		t.Fatal(err)
	}
	var primary, legacy, nestedPrimary, nestedLegacy bool
	for _, entry := range observed.Data {
		for _, skill := range entry.Skills {
			if skill.Name == "related-check" {
				if strings.Contains(skill.Path, "personal-runtime") && skill.Enabled {
					nestedPrimary = true
				}
				if strings.Contains(skill.Path, ".agent-harness") && !skill.Enabled {
					nestedLegacy = true
				}
			}
			if skill.Name == "check-results" {
				if strings.Contains(skill.Path, "personal-runtime") && skill.Enabled {
					primary = true
				}
				if strings.Contains(skill.Path, ".agent-harness") && !skill.Enabled {
					legacy = true
				}
			}
		}
	}
	if !primary || !legacy || !nestedPrimary || !nestedLegacy {
		b, _ := json.Marshal(observed)
		t.Fatalf("primary=%t nested primary=%t legacy disabled=%t nested disabled=%t: %s", primary, nestedPrimary, legacy, nestedLegacy, b)
	}
	second := r
	second.Version = "2"
	b, err := lib.Publish(a, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SelectPrimary(a, b); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, home, "AGENTS.md"); !strings.Contains(got, b) || strings.Contains(got, a) {
		t.Fatal("stale selected edition")
	}
	testPut(t, home, "AGENTS.md", testGet(t, home, "AGENTS.md")+"Later human edit.\n")
	if err := lib.CodexSetup(true); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, home, "AGENTS.md"); got != original+"Later human edit.\n" {
		t.Fatal(got)
	}
	cfg := testGet(t, home, "config.toml")
	if strings.Contains(cfg, ".agent-harness") || !strings.Contains(cfg, "preexisting") || !strings.Contains(cfg, "custom-model") {
		t.Fatal(cfg)
	}
	if _, err := os.Lstat(filepath.Join(home, "skills", "vbear-primary")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestCodexSetupThroughDotfileLinks(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("Codex is not installed")
	}
	lib := fixtureLibrary(t)
	dotfiles, home := t.TempDir(), filepath.Join(t.TempDir(), ".codex")
	const original = "Rules kept in dotfiles.\n"
	testPut(t, dotfiles, "rules.md", original)
	testSkillLink(t, dotfiles, "codex/AGENTS.md", "../rules.md")
	testSkillLink(t, filepath.Dir(home), ".codex", filepath.Join(dotfiles, "codex"))
	t.Setenv("CODEX_HOME", home)
	first, a := testRelease(t, "1")
	if _, err := lib.Publish("", first); err != nil {
		t.Fatal(err)
	}
	project := receivingRepo(t)
	if _, err := lib.Register(project); err != nil {
		t.Fatal(err)
	}
	if err := lib.CodexSetup(false); err != nil {
		t.Fatal(err)
	}
	second, _ := testRelease(t, "2")
	b, err := lib.Publish(a, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SelectPrimary(a, b); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, dotfiles, "rules.md"); !strings.HasPrefix(got, original) || !strings.Contains(got, b) {
		t.Fatal(got)
	}
	if err := lib.CodexSetup(true); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, dotfiles, "rules.md"); got != original {
		t.Fatal(got)
	}
	if info, err := os.Lstat(filepath.Join(home, "AGENTS.md")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("replaced the user's link", err)
	}
}

func TestMergeNativeSettingsPreservesPreexistingDisable(t *testing.T) {
	before := []map[string]any{{"path": "/input/a", "enabled": false}, {"path": "/input/b", "enabled": true}, {"name": "private", "enabled": false}}
	selected := map[string]bool{"/input/a": true, "/input/b": true, "/input/c": true}
	after, owned, err := mergeNativeSkills(before, selected, nil)
	if err != nil || len(owned) != 2 {
		t.Fatal(owned, err)
	}
	back, _, err := mergeNativeSkills(after, nil, owned)
	if err != nil || !sameJSON(back, before) {
		t.Fatal(back, err)
	}
}

func TestNativeSetupRetriesUnchangedSelectionAndSkipsMissingCheckout(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("Codex is not installed")
	}
	lib := fixtureLibrary(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	first, a := testRelease(t, "1")
	second, b := testRelease(t, "2")
	if _, err := lib.Publish("", first); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Publish(a, second); err != nil {
		t.Fatal(err)
	}
	healthy, removed := receivingRepo(t), receivingRepo(t)
	for _, dir := range []string{healthy, removed} {
		if _, err := lib.Register(dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := lib.CodexSetup(false); err != nil {
		t.Fatal(err)
	}
	router := testGet(t, home, "AGENTS.md")
	testPut(t, home, "AGENTS.md", strings.Replace(router, nativeEnd, "Human edit", 1))
	if err := lib.SelectPrimary(a, b); !errors.Is(err, ErrAgentRefresh) {
		t.Fatalf("expected recoverable native setup error: %v", err)
	}
	testPut(t, home, "AGENTS.md", router)
	if err := lib.SelectPrimary(b, b); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, home, "AGENTS.md"); !strings.Contains(got, b) {
		t.Fatal("retry left native instructions stale")
	}
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(removed, moved); err != nil {
		t.Fatal(err)
	}
	if err := lib.SelectPrimary(b, a); err != nil {
		t.Fatal(err)
	}
	c, err := lib.Catalog()
	if err != nil || len(c.Repositories) != 2 {
		t.Fatalf("missing registration was lost: %+v %v", c.Repositories, err)
	}
	if got := testGet(t, home, "AGENTS.md"); !strings.Contains(got, a) || !strings.Contains(got, c.Repositories[0].Path) || strings.Contains(got, c.Repositories[1].Path) {
		t.Fatal("native setup did not isolate the missing checkout")
	}
	if err := os.Mkdir(c.Repositories[1].Path, 0755); err != nil {
		t.Fatal(err)
	}
	// A leftover folder without Git metadata must not block the selection.
	if err := lib.SelectPrimary(a, b); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, home, "AGENTS.md"); !strings.Contains(got, b) || strings.Contains(got, c.Repositories[1].Path) {
		t.Fatal("native setup did not isolate the former checkout")
	}
	testPut(t, c.Repositories[1].Path, ".git", "damaged")
	if err := lib.SelectPrimary(b, a); err == nil {
		t.Fatal("damaged Git metadata was silently skipped")
	}
	if err := os.RemoveAll(c.Repositories[1].Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moved, c.Repositories[1].Path); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Register(c.Repositories[1].Path); err != nil {
		t.Fatal(err)
	}
	if got := testGet(t, home, "AGENTS.md"); !strings.Contains(got, c.Repositories[1].Path) || !strings.Contains(got, b) {
		t.Fatal("native setup did not restore a returned checkout")
	}
}

func TestLaunchMergesExplicitUserInstructionsAndHonorsIgnore(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("Codex is not installed")
	}
	lib := fixtureLibrary(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	testPut(t, home, "config.toml", "developer_instructions = \"Host settings\"\n")
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	repo := receivingRepo(t)
	if _, err := lib.Register(repo); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		args             []string
		expected, absent string
	}{
		{[]string{"exec", "-c", "developer_instructions=\"User instruction\""}, "User instruction", "Host settings"},
		{[]string{"exec", "--ignore-user-config", "--config", "developer_instructions=\"User instruction\""}, "User instruction", "Host settings"},
		{[]string{"exec", "--ignore-user-config"}, "selected the vbear primary", "Host settings"},
	} {
		_, _, args, err := lib.PersonalLaunch(t.Context(), repo, "codex", test.args)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		if strings.Count(joined, "developer_instructions=") != 1 || !strings.Contains(joined, test.expected) || strings.Contains(joined, test.absent) || !strings.Contains(joined, "selected the vbear primary") || !strings.Contains(joined, "run `vbear harness context`") {
			t.Fatal(args)
		}
	}
}

func TestPinnedCodexKeepsItsEditionAndUserSettings(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("Codex is not installed")
	}
	lib := fixtureLibrary(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	repo := receivingRepo(t)
	pin, a := testRelease(t, "1")
	if _, err := lib.Publish("", pin); err != nil {
		t.Fatal(err)
	}
	mustInstall(t, repo, pin, a)
	primary, _ := testRelease(t, "2")
	primary.Files[2] = File{Path: "skills/personal-only/SKILL.md", Content: projectSkillDoc("personal-only", "different edition")}
	b, err := lib.Publish(a, primary)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := lib.materializePrimary(b, primary)
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.exposePrimary(projection); err != nil {
		t.Fatal(err)
	}
	for _, skill := range []string{"human-guide", "muted-guide"} {
		testPut(t, home, "skills/"+skill+"/SKILL.md", projectSkillDoc(skill, "human skill"))
	}
	muted, err := filepath.EvalSymlinks(filepath.Join(home, "skills", "muted-guide", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	args, err := lib.PinnedCodexArgs(repo, []string{"-c", "skills={config=[{path=" + tomlString(muted) + ",enabled=false}]}", "-c", "developer_instructions=\"Keep my instructions\""})
	if err != nil {
		t.Fatal(err)
	}
	enabled := map[string]bool{}
	err = withCodexRPC(repo, args, func(call codexCall) error {
		var config struct{ Config personalCodexSettings }
		if err := call("config/read", map[string]string{"cwd": repo}, &config); err != nil {
			return err
		}
		if config.Config.Instructions != "Keep my instructions" {
			t.Fatalf("pinned instructions changed: %q", config.Config.Instructions)
		}
		var response struct {
			Data []struct{ Skills []codexSkillSetting }
		}
		if err := call("skills/list", map[string]any{"cwds": []string{repo}, "forceReload": true}, &response); err != nil {
			return err
		}
		for _, entry := range response.Data {
			for _, skill := range entry.Skills {
				enabled[skill.Name] = skill.Enabled
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for skill, want := range map[string]bool{"check-results": true, "personal-only": false, "human-guide": true, "muted-guide": false} {
		if observed, ok := enabled[skill]; !ok || observed != want {
			t.Fatalf("%s: present=%t enabled=%t want=%t", skill, ok, observed, want)
		}
	}
}

func TestPinnedCodexLeavesUnmanagedDiscoveryAlone(t *testing.T) {
	lib := fixtureLibrary(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	// Do not parse or probe Codex unless this library has an active projection.
	input := []string{"exec", "-c"}
	check := func() {
		t.Helper()
		got, err := lib.PinnedCodexArgs(t.TempDir(), input)
		if err != nil || !sameJSON(got, input) {
			t.Fatal(got, err)
		}
	}
	check()
	testSkillLink(t, home, "skills/vbear-primary", t.TempDir())
	check()
}
