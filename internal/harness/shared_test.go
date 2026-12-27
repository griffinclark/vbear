package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSharedID = "github.com/owner/repo"

func testShared(name, version string, extra ...File) Shared {
	return Shared{Name: name, Version: version, Files: append([]File{
		{Path: "extension.json", Content: `{"title":"Good ` + name + `","description":"Reusable rules.","brief":"Never merge upstream.","suggest":[["LICENSE*"],["CONTRIBUTING*",".github/CONTRIBUTING*"]]}`},
		{Path: "rules.md", Content: "# Shared rules " + version},
		{Path: "documents/guide.md", Content: "Shared guide."},
	}, extra...)}
}

func saveShared(t *testing.T, l Library, s Shared, base string) string {
	t.Helper()
	digest, err := l.SaveShared(s, base, Reach{Also: []string{AllProjects}})
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func switchOn(t *testing.T, l Library, id string, names ...string) {
	t.Helper()
	if err := l.SwitchExtensions(id, names, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSharedExtensionLayersBetweenPrimaryAndRepository(t *testing.T) {
	l := fixtureLibrary(t)
	repo, digest := extensionCheckout(t, l)
	saveShared(t, l, testShared("open-source", "1",
		File{Path: "skills/file-bug/SKILL.md", Content: "---\nname: file-bug\ndescription: Shared.\n---\nShared bug."},
		File{Path: "skills/upstream/SKILL.md", Content: "---\nname: upstream\ndescription: Shared.\n---\nUpstream."},
		File{Path: "tools/bug", Content: "#!/bin/sh\necho shared bug \"$@\"\n", Executable: true},
	), "")

	before, err := l.Select(repo)
	if err != nil || len(before.Extensions) != 0 || before.Skills()["upstream"] != "" {
		t.Fatalf("an extension applied before it was switched on: %+v %v", before.Extensions, err)
	}
	switchOn(t, l, testSharedID, "open-source")
	sel, err := l.Select(filepath.Join(repo, "apps", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if sel.Digest != digest || len(sel.Extensions) != 1 || sel.Extensions[0].Title != "Good open-source" {
		t.Fatalf("selection %+v", sel)
	}
	files, skills := sel.Files(), sel.Skills()
	if skills["upstream"] != "extension:open-source" || skills["file-bug"] != "repository" || skills["check-results"] != "repository" {
		t.Fatalf("skills %v", skills)
	}
	if !strings.Contains(files["skills/file-bug/SKILL.md"].Content, "File it.") {
		t.Fatal("a shared skill replaced the repository's own skill")
	}
	if files["extensions/open-source/rules.md"].Content != "# Shared rules 1" || files["extensions/open-source/documents/guide.md"].Content == "" {
		t.Fatal("shared documents are not served below extensions/NAME/")
	}
	if files["project.md"].Source != "repository" {
		t.Fatal("project rules lost")
	}
	// A shared tool replaces the primary tool and runs from its own bundle.
	cmd, err := l.ToolCommand(sel, "bug", []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "shared bug x" {
		t.Fatalf("shared tool %q %v", out, err)
	}

	if err := l.SwitchExtensions(testSharedID, nil, []string{"open-source"}); err != nil {
		t.Fatal(err)
	}
	after, err := l.Select(repo)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(before.Files())
	b, _ := json.Marshal(after.Files())
	if !bytes.Equal(a, b) || len(after.Extensions) != 0 {
		t.Fatal("switching an extension off did not restore the earlier harness")
	}
}

func TestSwitchesAreScopedToOneRepositoryAndAtomic(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	saveShared(t, l, testShared("open-source", "1"), "")
	switchOn(t, l, "github.com/owner/other", "open-source")
	if sel, err := l.Select(repo); err != nil || len(sel.Extensions) != 0 {
		t.Fatalf("a switch reached another repository: %+v %v", sel.Extensions, err)
	}
	err := l.SwitchExtensions(testSharedID, []string{"open-source", "missing"}, nil)
	if err == nil || !strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), "open-source") {
		t.Fatalf("unknown extension error %v", err)
	}
	if sel, _ := l.Select(repo); len(sel.Extensions) != 0 {
		t.Fatal("a refused change was partly saved")
	}
	if err := l.SwitchExtensions(testSharedID, []string{"open-source"}, []string{"open-source"}); err == nil {
		t.Fatal("accepted the same extension as both on and off")
	}
	switchOn(t, l, testSharedID, "open-source")
	switchOn(t, l, testSharedID, "open-source")
	if sel, _ := l.Select(repo); len(sel.Extensions) != 1 {
		t.Fatalf("repeated switch %+v", sel.Extensions)
	}
}

func TestProjectRulesCanBeSwitchedOffWithoutLosingThem(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	if err := l.SwitchExtensions(testSharedID, nil, []string{ProjectExtension}); err != nil {
		t.Fatal(err)
	}
	sel, err := l.Select(repo)
	if err != nil || sel.Extension != nil || sel.Repository != testSharedID || sel.Skills()["file-bug"] != "" {
		t.Fatalf("project rules still apply: %+v %v", sel, err)
	}
	if ext, _, err := l.SelectedExtension(testSharedID); err != nil || ext == nil {
		t.Fatalf("switching off deleted the project rules: %v", err)
	}
	switchOn(t, l, testSharedID, ProjectExtension)
	if sel, _ = l.Select(repo); sel.Extension == nil {
		t.Fatal("project rules did not return")
	}
	if err := l.SwitchExtensions("github.com/owner/other", []string{ProjectExtension}, nil); err == nil {
		t.Fatal("switched on project rules that do not exist")
	}
}

func TestSharedVersionsReachEveryProjectAndGuardTheirBase(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	first := saveShared(t, l, testShared("open-source", "1"), "")
	switchOn(t, l, testSharedID, "open-source")
	for _, base := range []string{"", strings.Repeat("0", 64)} {
		if _, err := l.SaveShared(testShared("open-source", "2"), base, Reach{Here: testSharedID}); !errors.Is(err, ErrConflict) {
			t.Fatalf("base %q: %v", base, err)
		}
	}
	saveShared(t, l, testShared("open-source", "2"), first)
	sel, err := l.Select(repo)
	if err != nil || sel.Extensions[0].Version != "2" {
		t.Fatalf("%+v %v", sel.Extensions, err)
	}
	if _, err := l.ReadShared("open-source", first); err != nil {
		t.Fatalf("earlier version lost: %v", err)
	}
}

func TestSharedExtensionsCannotSilentlyOverrideEachOther(t *testing.T) {
	l := fixtureLibrary(t)
	skill := File{Path: "skills/review/SKILL.md", Content: "---\nname: review\ndescription: R.\n---\nR."}
	saveShared(t, l, testShared("one", "1", skill), "")
	two := saveShared(t, l, testShared("two", "1"), "")
	saveShared(t, l, testShared("three", "1", skill), "")
	switchOn(t, l, testSharedID, "one", "two")
	if err := l.SwitchExtensions(testSharedID, []string{"three"}, nil); err == nil || !strings.Contains(err.Error(), "review") {
		t.Fatalf("switched on a clashing extension: %v", err)
	}
	if _, err := l.SaveShared(testShared("two", "2", skill), two, Reach{Here: testSharedID}); err == nil || !strings.Contains(err.Error(), testSharedID) {
		t.Fatalf("published a version that clashes where it is on: %v", err)
	}
}

func TestSharedValidation(t *testing.T) {
	meta := `{"title":"T","description":"D"}`
	for label, s := range map[string]Shared{
		"reserved name":     testShared(ProjectExtension, "1"),
		"general name":      testShared(GeneralHarness, "1"),
		"bad name":          testShared("Open Source", "1"),
		"no version":        testShared("ok", ""),
		"no metadata":       {Name: "ok", Version: "1", Files: []File{{Path: "rules.md", Content: "x"}}},
		"only metadata":     {Name: "ok", Version: "1", Files: []File{{Path: "extension.json", Content: meta}}},
		"no title":          {Name: "ok", Version: "1", Files: []File{{Path: "extension.json", Content: `{"description":"D"}`}, {Path: "rules.md", Content: "x"}}},
		"unknown field":     {Name: "ok", Version: "1", Files: []File{{Path: "extension.json", Content: `{"title":"T","description":"D","sugest":[]}`}, {Path: "rules.md", Content: "x"}}},
		"escaping pattern":  {Name: "ok", Version: "1", Files: []File{{Path: "extension.json", Content: `{"title":"T","description":"D","suggest":[["../*"]]}`}, {Path: "rules.md", Content: "x"}}},
		"project file":      testShared("ok", "1", File{Path: "project.md", Content: "x"}),
		"multi-line title":  {Name: "ok", Version: "1", Files: []File{{Path: "extension.json", Content: `{"title":"T\nActive harness: other","description":"D"}`}, {Path: "rules.md", Content: "x"}}},
		"private key":       testShared("ok", "1", File{Path: "documents/id.key", Content: "x"}),
		"oversized summary": {Name: "ok", Version: "1", Files: []File{{Path: "extension.json", Content: `{"title":"T","description":"D","brief":"` + strings.Repeat("x", 700) + `"}`}, {Path: "rules.md", Content: "x"}}},
	} {
		if _, err := s.Digest(); err == nil {
			t.Fatalf("accepted %s", label)
		}
	}
}

func TestTamperedSharedBundleIsRefused(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	digest := saveShared(t, l, testShared("open-source", "1"), "")
	switchOn(t, l, testSharedID, "open-source")
	file := l.sharedFile("open-source", digest)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, bytes.Replace(data, []byte("Shared rules 1"), []byte("Merge anything"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Select(repo); err == nil || !strings.Contains(err.Error(), "failed verification") {
		t.Fatalf("served a tampered extension: %v", err)
	}
}

func TestDamagedSwitchListIsReportedInForks(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	gitTest(t, repo, "remote", "add", "upstream", "git@github.com:them/repo.git")
	testPut(t, l.Dir, "shared/index.json", "{")
	if _, err := l.Select(repo); err == nil || !strings.Contains(err.Error(), "invalid shared extension index") {
		t.Fatalf("project rules were dropped without an error: %v", err)
	}
	if ctx := l.HookContext(repo); !strings.Contains(ctx, "could not load") {
		t.Fatalf("startup context hides the failure: %s", ctx)
	}
}

func TestParallelSwitchesAllLand(t *testing.T) {
	l := fixtureLibrary(t)
	names := []string{"one", "two", "three", "four", "five", "six"}
	for _, name := range names {
		saveShared(t, l, testShared(name, "1"), "")
	}
	errs := make(chan error)
	for _, name := range names {
		go func() { errs <- l.SwitchExtensions(testSharedID, []string{name}, nil) }()
	}
	for range names {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	x, err := l.sharedIndex()
	if err != nil || len(x.Projects[testSharedID].On) != len(names) {
		t.Fatalf("lost a change: %+v %v", x.Projects, err)
	}
}

func TestProjectConfigReportsStateAndSuggestions(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	saveShared(t, l, testShared("open-source", "1"), "")
	find := func(name string) ProjectExtensionState {
		t.Helper()
		c, err := l.ProjectConfig(filepath.Join(repo, "apps"))
		if err != nil || c.Repository != testSharedID {
			t.Fatalf("%+v %v", c, err)
		}
		for _, e := range c.Extensions {
			if e.Name == name {
				return e
			}
		}
		t.Fatalf("%s missing from %+v", name, c.Extensions)
		return ProjectExtensionState{}
	}
	if e := find("open-source"); e.On || e.Suggested || e.Scope != "shared" {
		t.Fatalf("%+v", e)
	}
	testPut(t, repo, "LICENSE", "Apache")
	if find("open-source").Suggested {
		t.Fatal("suggested when only one of the required files exists")
	}
	testPut(t, repo, ".github/CONTRIBUTING.md", "Sign off.")
	if !find("open-source").Suggested {
		t.Fatal("not suggested for a repository that matches")
	}
	if e := find(ProjectExtension); !e.On || e.Scope != "project" {
		t.Fatalf("%+v", e)
	}
	switchOn(t, l, testSharedID, "open-source")
	if !find("open-source").On {
		t.Fatal("switch not reported")
	}
}

// gh repo fork renames origin to upstream and points origin at the fork.
func TestForkKeepsUpstreamConfiguration(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	saveShared(t, l, testShared("open-source", "1"), "")
	switchOn(t, l, testSharedID, "open-source")
	gitTest(t, repo, "remote", "rename", "origin", "upstream")
	gitTest(t, repo, "remote", "add", "origin", "git@github.com:me/repo.git")
	sel, err := l.Select(repo)
	if err != nil || sel.Repository != testSharedID || sel.Extension == nil || len(sel.Extensions) != 1 {
		t.Fatalf("fork lost its configuration: %+v %v", sel, err)
	}
	// A fork with its own configuration keeps it.
	switchOn(t, l, "github.com/me/repo", "open-source")
	if sel, _ = l.Select(repo); sel.Repository != "github.com/me/repo" {
		t.Fatalf("fork configuration ignored: %s", sel.Repository)
	}
	// An unconfigured upstream changes nothing.
	other := receivingRepo(t)
	gitTest(t, other, "remote", "add", "origin", "git@github.com:me/plain.git")
	gitTest(t, other, "remote", "add", "upstream", "git@github.com:them/plain.git")
	if sel, _ = l.Select(other); sel.Repository != "github.com/me/plain" {
		t.Fatalf("resolved %s", sel.Repository)
	}
}

func TestAgentsLearnWhichExtensionsAreOn(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	saveShared(t, l, testShared("open-source", "1", File{Path: "skills/upstream/SKILL.md", Content: "---\nname: upstream\ndescription: Shared.\n---\nUpstream."}), "")
	if ctx := l.HookContext(repo); strings.Contains(ctx, "open-source") {
		t.Fatal("startup context names an extension that is off")
	}
	switchOn(t, l, testSharedID, "open-source")
	ctx := l.HookContext(repo)
	// Hosts preview only about the first 2 KB of a long context.
	head := ctx[:min(len(ctx), 1500)]
	for _, want := range []string{"Good open-source", "extensions/open-source/rules.md", "Never merge upstream.", "own rules win"} {
		if !strings.Contains(head, want) {
			t.Fatalf("startup context lacks %q near the top:\n%s", want, ctx)
		}
	}
	got, err := l.AgentDispatch("get_harness", map[string]string{"workspace": repo})
	if err != nil {
		t.Fatal(err)
	}
	ext := got["extensions"].([]map[string]any)
	if len(ext) != 1 || ext[0]["name"] != "open-source" || ext[0]["instructions"] != "# Shared rules 1" {
		t.Fatalf("get_harness extensions %v", ext)
	}
	list, err := l.AgentDispatch("list_skills", map[string]string{"workspace": repo})
	if err != nil || strings.Join(list["extension_skills"].([]string), ",") != "upstream" {
		t.Fatalf("list_skills %v %v", list, err)
	}
}

func TestCommandsInstallForBothAgents(t *testing.T) {
	claude, codex := t.TempDir(), t.TempDir()
	missing := filepath.Join(t.TempDir(), "absent")
	names := []string{"vbear-config", "vbear-harness-update", "vbear-subharness-create", "vbear-subharness-delete", "vbear-subharness-update"}
	files, err := InstallCommands("/opt/vbear bin/vbear", claude, codex, missing)
	if err != nil || len(files) != 2*len(names) {
		t.Fatalf("%v %v", files, err)
	}
	for _, home := range []string{claude, codex} {
		for _, name := range names {
			body := testGet(t, home, "skills/"+name+"/SKILL.md")
			if got, err := skillDocumentName(body, ""); err != nil || got != name || !strings.Contains(body, `'/opt/vbear bin/vbear'`) || strings.Contains(body, "{{") {
				t.Fatalf("command %s %q %v", name, body, err)
			}
		}
	}
	update := testGet(t, claude, "skills/vbear-harness-update/SKILL.md")
	for _, name := range names[2:] {
		if !strings.Contains(update, "../"+name+"/SKILL.md") {
			t.Fatalf("vbear-harness-update does not run %s", name)
		}
	}
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("created a home for an agent that is not installed")
	}
	if _, err := InstallCommands("/opt/new", claude); err != nil {
		t.Fatalf("could not refresh its own commands: %v", err)
	}
	testPut(t, codex, "skills/vbear-subharness-delete/SKILL.md", "---\nname: vbear-subharness-delete\ndescription: Mine.\n---\nMine.")
	if _, err := InstallCommands("/opt/newer", claude, codex); err == nil {
		t.Fatal("overwrote a skill vbear did not write")
	}
	if strings.Contains(testGet(t, claude, "skills/vbear-config/SKILL.md"), "/opt/newer") {
		t.Fatal("a refused install changed other commands")
	}
}
