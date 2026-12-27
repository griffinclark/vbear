package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func projectSkillDoc(name, body string) string {
	return "---\nname: " + name + "\ndescription: Test repository work.\n---\n\n" + body + "\n"
}

func testSkillLink(t *testing.T, root, rel, target string) {
	t.Helper()
	name := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
}

func TestPersonalViewUsesDeclaredSkillIdentities(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	r.Files[2] = File{Path: "skills/team/primary-dir/SKILL.md", Content: projectSkillDoc("common-guide", "baseline")}
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	path := ".agents/skills/Group/old-directory/SKILL.md"
	testPut(t, root, path, projectSkillDoc("project-guide", "initial"))
	view, err := lib.Register(root)
	if err != nil || len(view.Skills) != 2 || view.Skills[0].Name != "common-guide" || view.Skills[1].Name != "project-guide" {
		t.Fatalf("declared skill identities: %+v, %v", view, err)
	}
	doc := projectSkillDoc("project-guide", "changed")
	if _, err = lib.SaveSkill(root, "project-guide", doc, view.Skills[1].Revision); err != nil || testGet(t, root, path) != doc {
		t.Fatalf("edit existing document in place: %v", err)
	}
	testPut(t, root, path, projectSkillDoc("common-guide", "collision"))
	if _, err = lib.View(root); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected collision with primary: %v", err)
	}
	testPut(t, root, path, "# Incomplete document")
	if view, err = lib.View(root); err != nil || view.Skills[1].Name != "old-directory" {
		t.Fatalf("agents name this skill after its folder: %+v %v", view.Skills, err)
	}
}

func TestProjectSkillsThatAgentsAcceptNeverStopVbear(t *testing.T) {
	const bare = "# Notes\n"
	outside := t.TempDir()
	testPut(t, outside, "team/SKILL.md", projectSkillDoc("team", "shared"))
	for name, tc := range map[string]struct {
		files, links map[string]string
		want         []string
	}{
		"no frontmatter":        {map[string]string{".claude/skills/notes/SKILL.md": bare}, nil, []string{"check-results", "notes"}},
		"no description":        {map[string]string{".claude/skills/a/SKILL.md": "---\nname: notes\n---\n"}, nil, []string{"check-results", "notes"}},
		"broken frontmatter":    {map[string]string{".claude/skills/notes/SKILL.md": "---\ndescription: Use when: asked\n---\n"}, nil, []string{"check-results", "notes"}},
		"not text":              {map[string]string{".claude/skills/notes/SKILL.md": "\xff\xfe"}, nil, []string{"check-results"}},
		"a copy for each agent": {map[string]string{".claude/skills/notes/SKILL.md": bare, ".agents/skills/notes/SKILL.md": bare}, nil, []string{"check-results", "notes"}},
		"Claude folder first":   {map[string]string{".claude/skills/notes/SKILL.md": bare}, map[string]string{".agents/skills": "../.claude/skills"}, []string{"check-results", "notes"}},
		"one shared folder":     {map[string]string{"skills/notes/SKILL.md": bare}, map[string]string{".agents/skills": "../skills", ".claude/skills": "../skills"}, []string{"check-results", "notes"}},
		"linked agent folder":   {map[string]string{".agents/skills/notes/SKILL.md": bare}, map[string]string{".claude": ".agents"}, []string{"check-results", "notes"}},
		"linked document":       {map[string]string{"notes/SKILL.md": bare}, map[string]string{".claude/skills/notes/SKILL.md": "../../../notes/SKILL.md"}, []string{"check-results", "notes"}},
		"linked to the top":     {map[string]string{"SKILL.md": bare, "README.md": bare}, map[string]string{".claude/skills/notes/SKILL.md": "../../../SKILL.md"}, []string{"check-results", "notes"}},
		"names that differ by case": {map[string]string{".claude/skills/one/SKILL.md": projectSkillDoc("Notes", "a"), ".claude/skills/two/SKILL.md": projectSkillDoc("notes", "b"),
			".claude/skills/three/SKILL.md": projectSkillDoc("Check-Results", "c")}, nil, []string{"Check-Results", "Notes", "check-results", "notes"}},
		"a name that is another's folder": {map[string]string{".claude/skills/my-skill/SKILL.md": projectSkillDoc("My Skill", "a"), ".claude/skills/other/SKILL.md": projectSkillDoc("my-skill", "b")},
			nil, []string{"My Skill", "check-results", "my-skill"}},
		"outside the project":  {nil, map[string]string{".claude/skills/team": filepath.Join(outside, "team")}, []string{"check-results"}},
		"broken link and loop": {nil, map[string]string{".claude/skills/gone": "../gone", ".claude/skills/loop": "loop"}, []string{"check-results"}},
	} {
		t.Run(name, func(t *testing.T) {
			lib := fixtureLibrary(t)
			r, a := testRelease(t, "1")
			if _, err := lib.Publish("", r); err != nil {
				t.Fatal(err)
			}
			root := receivingRepo(t)
			for file, content := range tc.files {
				testPut(t, root, file, content)
			}
			for link, target := range tc.links {
				testSkillLink(t, root, link, target)
			}
			if _, err := ProjectSkills(root); err != nil {
				t.Fatal(err)
			}
			view, err := lib.Register(root)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, skill := range view.Skills {
				got = append(got, skill.Name)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("found %v, want %v", got, tc.want)
			}
			next, _ := testRelease(t, "2")
			b, err := lib.Publish(a, next)
			if err != nil {
				t.Fatal(err)
			}
			if err := lib.SelectPrimary(a, b); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProjectSkillsOfAnySizeNeverStopVbear(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	const skills = ".claude/skills/"
	for _, name := range []string{"small", "many", "large", "locked"} {
		testPut(t, root, skills+name+"/SKILL.md", projectSkillDoc(name, "Work."))
		testPut(t, root, skills+name+"/help.md", "Help.")
	}
	many := filepath.Join(root, skills, "many", "node_modules")
	if err := os.Mkdir(many, 0755); err != nil {
		t.Fatal(err)
	}
	for i := range 4100 {
		if err := os.WriteFile(filepath.Join(many, fmt.Sprintf("%d.js", i)), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		testPut(t, root, skills+"large/"+name, strings.Repeat("x", 5<<20))
	}
	locked := []string{"secret.md", "folder"}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		locked = nil // Neither one is refused a file by its mode.
	}
	for _, name := range locked {
		testPut(t, root, skills+"locked/"+name+"/file.md", "Private.")
		if err := os.Chmod(filepath.Join(root, skills, "locked", name), 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(filepath.Join(root, skills, "locked", name), 0755) })
	}
	view, err := lib.Register(root)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, doc := range view.Documents {
		if doc.Source == "repository" {
			got = append(got, strings.TrimPrefix(doc.Path, "skills/"))
		}
	}
	want := []string{"large/SKILL.md", "locked/SKILL.md", "locked/help.md", "many/SKILL.md", "small/SKILL.md", "small/help.md"}
	if !slices.Equal(got, want) {
		t.Fatalf("documents %v, want %v", got, want)
	}
	if _, err := lib.SaveDocument(root, "guide.md", "Added.", "", nil); err != nil {
		t.Fatalf("a large skill must leave room for the project's own rules: %v", err)
	}
}

func TestEditingASkillKeptForEachAgent(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	first := projectSkillDoc("notes", "First.")
	copies := []string{".agents/skills/notes/", ".claude/skills/notes/"}
	for _, dir := range copies {
		testPut(t, root, dir+"SKILL.md", first)
		testPut(t, root, dir+"help.md", "Help.")
	}
	same := func(file, want string) {
		t.Helper()
		for _, dir := range copies {
			if got := testGet(t, root, dir+file); got != want {
				t.Fatalf("%s%s has %q", dir, file, got)
			}
		}
	}
	if _, err := lib.Register(root); err != nil {
		t.Fatal(err)
	}
	second := projectSkillDoc("notes", "Second.")
	if _, err := lib.SaveSkill(root, "notes", second, checksum([]byte(first))); err != nil {
		t.Fatal(err)
	}
	same("SKILL.md", second)
	if _, err := lib.SaveDocument(root, "skills/notes/help.md", "More help.", documentRevision("Help.", false), nil); err != nil {
		t.Fatal(err)
	}
	same("help.md", "More help.")
	if _, err := lib.SaveDocument(root, "skills/notes/new.md", "New.", "", nil); err != nil {
		t.Fatal(err)
	}
	same("new.md", "New.")
	// Someone edited one of them, so neither is safe to replace.
	testPut(t, root, copies[1]+"SKILL.md", first)
	testPut(t, root, copies[1]+"help.md", "Mine.")
	if _, err := lib.SaveSkill(root, "notes", first+"x", checksum([]byte(second))); err == nil || !strings.Contains(err.Error(), "copies differ") {
		t.Fatalf("saved one of two different copies: %v", err)
	}
	if _, err := lib.SaveDocument(root, "skills/notes/help.md", "Third.", documentRevision("More help.", false), nil); err == nil || !strings.Contains(err.Error(), "copies differ") {
		t.Fatalf("saved one of two different files: %v", err)
	}
	if testGet(t, root, copies[0]+"SKILL.md") != second || testGet(t, root, copies[0]+"help.md") != "More help." {
		t.Fatal("a refused edit changed a file")
	}
}

func TestEditingASkillLinkedToTheTopOfTheProject(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	first := "---\ndescription: Notes.\n---\n"
	testPut(t, root, "SKILL.md", first)
	testSkillLink(t, root, ".claude/skills/notes/SKILL.md", "../../../SKILL.md")
	if _, err := lib.Register(root); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SaveSkill(root, "notes", first+"More.\n", checksum([]byte(first))); err != nil || testGet(t, root, "SKILL.md") != first+"More.\n" {
		t.Fatal(err)
	}
	if _, err := lib.SaveDocument(root, "skills/notes/help.md", "Help.", "", nil); err == nil {
		t.Fatal("a supporting file must not land at the top of the project")
	}
}

func TestAddingASkillThroughALinkToAMissingFolder(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	testSkillLink(t, root, ".claude/skills", "../.agents/skills")
	if _, err := lib.Register(root); err != nil {
		t.Fatal(err)
	}
	doc := projectSkillDoc("added", "New.")
	if _, err := lib.SaveSkill(root, "added", doc, ""); err != nil || testGet(t, root, ".claude/skills/added/SKILL.md") != doc {
		t.Fatalf("add through a link to a folder that doesn't exist yet: %v", err)
	}
}

func TestSavingAProjectSkillThatHadNoDescription(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	testPut(t, root, ".claude/skills/notes/SKILL.md", "# Notes\n")
	testSkillLink(t, root, ".agents/skills", "../.claude/skills")
	view, err := lib.Register(root)
	if err != nil {
		t.Fatal(err)
	}
	doc := projectSkillDoc("notes", "Now described.")
	if _, err := lib.SaveSkill(root, "notes", doc, view.Skills[1].Revision); err != nil || testGet(t, root, ".claude/skills/notes/SKILL.md") != doc {
		t.Fatal(err)
	}
	added := projectSkillDoc("added", "New.")
	if _, err := lib.SaveSkill(root, "added", added, ""); err != nil || testGet(t, root, ".claude/skills/added/SKILL.md") != added {
		t.Fatalf("a new skill must appear once through the linked folder: %v", err)
	}
}

func TestAProjectWithItsOwnClashDoesNotStopTheOthers(t *testing.T) {
	lib := fixtureLibrary(t)
	first, a := testRelease(t, "1")
	second, _ := testRelease(t, "2")
	if _, err := lib.Publish("", first); err != nil {
		t.Fatal(err)
	}
	b, err := lib.Publish(a, second)
	if err != nil {
		t.Fatal(err)
	}
	broken, healthy := receivingRepo(t), receivingRepo(t)
	if _, err := lib.Register(broken); err != nil {
		t.Fatal(err)
	}
	// A teammate's commit can bring a skill with the same name.
	testPut(t, broken, ".claude/skills/check-results/SKILL.md", projectSkillDoc("check-results", "teammate"))
	if _, err := lib.View(broken); !errors.Is(err, ErrConflict) {
		t.Fatalf("the project must explain its clash: %v", err)
	}
	if _, err := lib.Register(healthy); err != nil {
		t.Fatal(err)
	}
	if err := lib.SelectPrimary(a, b); err != nil {
		t.Fatalf("another project's clash blocked this change: %v", err)
	}
	c, err := lib.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	sources, err := lib.registeredSources(c, "")
	if err != nil || len(sources.roots) != 2 {
		t.Fatalf("Codex setup: %+v %v", sources, err)
	}
}

func TestProjectSkillsWithDirectoryDefaultsAndNestedLinks(t *testing.T) {
	lib := fixtureLibrary(t)
	release, _ := testRelease(t, "1")
	if _, err := lib.Publish("", release); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	doc := "---\ndescription: Description only.\n---\nRead the output."
	source := "packages/fallback/SKILL.md"
	testPut(t, root, source, doc)
	testSkillLink(t, root, ".agents/skills/group/shortcut", "../../../packages/fallback")
	testSkillLink(t, root, "packages/fallback/cycle", "../../.agents/skills/group")
	testPut(t, root, ".agents/skills/SKILL.md", projectSkillDoc("root-skill", "root"))
	view, err := lib.Register(root)
	if err != nil || len(view.Skills) != 3 || view.Skills[1].Name != "fallback" || view.Skills[2].Name != "root-skill" {
		t.Fatalf("unexpected discovery: %+v %v", view, err)
	}
	doc += "\nUpdated."
	_, err = lib.SaveSkill(root, "fallback", doc, view.Skills[1].Revision)
	if err != nil || testGet(t, root, source) != doc {
		t.Fatalf("update with a directory-derived name: %v", err)
	}
}

func TestPersonalViewDiagnosesInvalidPrimaryWithoutChangingPinnedRelease(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	const doc = "skills/check-results/SKILL.md"
	r.Files[2] = File{Path: doc, Content: "# Readable as a pinned file"}
	digest, err := lib.Publish("", r)
	if err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	if err = lib.RepositoryAction("install", root, digest); err != nil {
		t.Fatal(err)
	}
	if _, err = lib.Register(root); err == nil || !strings.Contains(err.Error(), doc) {
		t.Fatalf("expected malformed primary document path: %v", err)
	}
	if err = lib.RepositoryAction("verify", root, digest); err != nil {
		t.Fatal(err)
	}
}

func TestSelectingAndPullingConflictingPrimaryPreservesWorkingSelection(t *testing.T) {
	lib := fixtureLibrary(t)
	first, a := testRelease(t, "1")
	second, _ := testRelease(t, "2")
	second.Files = append(second.Files, File{Path: "skills/shared/SKILL.md", Content: projectSkillDoc("project-only", "conflicting release")})
	if _, err := lib.Publish("", first); err != nil {
		t.Fatal(err)
	}
	b, err := lib.Publish(a, second)
	if err != nil {
		t.Fatal(err)
	}
	dir := receivingRepo(t)
	testPut(t, dir, ".agents/skills/local/SKILL.md", projectSkillDoc("project-only", "owned"))
	if _, err := lib.Register(dir); err != nil {
		t.Fatal(err)
	}
	for _, selectRelease := range []func() error{
		func() error { return lib.SelectPrimary(a, b) },
	} {
		if err := selectRelease(); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), `both have a skill named "project-only"`) {
			t.Fatalf("expected collision before commit: %v", err)
		}
		view, err := lib.View(dir)
		if err != nil || view.Primary != a || len(view.Skills) != 2 {
			t.Fatalf("last usable selection lost: %+v, %v", view, err)
		}
	}
}

func TestPersonalPrimaryAndRepositoryOwnership(t *testing.T) {
	lib := fixtureLibrary(t)
	first, a := testRelease(t, "1")
	second, b := testRelease(t, "2")
	if _, err := lib.Publish("", first); err != nil {
		t.Fatal(err)
	}
	old, err := lib.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a pre-personal catalog with a current release and no primary field.
	raw, err := json.Marshal(map[string]any{"local": true, "releases": old.Releases, "current": a})
	if err != nil {
		t.Fatal(err)
	}
	testPut(t, lib.Dir, "catalog.json", string(raw))
	if _, err := lib.Publish(a, second); err != nil {
		t.Fatal(err)
	}
	c, err := lib.Catalog()
	if err != nil || c.Primary != a || c.Current != b {
		t.Fatalf("migrated catalog %+v: %v", c, err)
	}
	if err := lib.SelectPrimary("stale", b); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale primary edit: %v", err)
	}

	project := receivingRepo(t)
	other := receivingRepo(t)
	// Existing native layouts include two providers sharing one discovery root,
	// legacy release registrations, live additions, and retired source directories.
	testSkillLink(t, project, ".claude/skills", "../.agents/skills")
	testPut(t, project, ".agent-harness/skills/check-results/SKILL.md", "legacy")
	testSkillLink(t, project, ".agents/skills/check-results", "../../.agent-harness/skills/check-results")
	testPut(t, project, ".harness/skills/retired/SKILL.md", "not registered")
	testPut(t, project, ".harness/skills/owned/SKILL.md", projectSkillDoc("owned", "existing"))
	testSkillLink(t, project, ".agents/skills/owned", "../../.harness/skills/owned")
	v, err := lib.Register(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Legacy) != 1 || len(v.Skills) != 2 || v.Skills[1].Name != "owned" || v.Skills[1].Source != "repository" {
		t.Fatalf("scope: %+v", v)
	}
	if _, err := lib.Register(other); err != nil {
		t.Fatal(err)
	}
	doc := projectSkillDoc("local-only", "initial content")
	if _, err := lib.SaveSkill(project, "local-only", doc, ""); err != nil {
		t.Fatal(err)
	}
	testPut(t, project, ".harness/skills/local-only/references/details.md", "preserve extra files")
	change := projectSkillDoc("local-only", "revised content")
	if _, err := lib.SaveSkill(project, "local-only", change, "wrong"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}
	if _, err := lib.SaveSkill(project, "local-only", change, checksum([]byte(doc))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".agents/skills/local-only/SKILL.md", ".claude/skills/local-only/SKILL.md"} {
		if got := testGet(t, project, name); got != change {
			t.Fatalf("%s: %s", name, got)
		}
	}
	if got := testGet(t, project, ".harness/skills/local-only/references/details.md"); got != "preserve extra files" {
		t.Fatal(got)
	}
	if _, err := lib.SaveSkill(project, "check-results", projectSkillDoc("check-results", "attempt"), ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("primary edited: %v", err)
	}
	if _, err := lib.SaveSkill(project, "retired", projectSkillDoc("retired", "attempt"), ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("inactive skill was adopted: %v", err)
	}
	if err := lib.SelectPrimary(a, b); err != nil {
		t.Fatal(err)
	}
	otherView, err := lib.View(other)
	if err != nil || otherView.Primary != b || len(otherView.Skills) != 1 || otherView.Skills[0].Source != "primary" {
		t.Fatalf("other: %+v %v", otherView, err)
	}
	again, err := lib.View(project)
	if err != nil || again.Primary != b || len(again.Skills) != 3 {
		t.Fatalf("project: %+v %v", again, err)
	}
	// A second OS-user library can select an independent primary on the same checkout.
	secondUser := fixtureLibrary(t)
	if _, err := secondUser.Publish("", first); err != nil {
		t.Fatal(err)
	}
	v, err = secondUser.Register(project)
	if err != nil || v.Primary != a || len(v.Skills) != 3 {
		t.Fatalf("other user: %+v %v", v, err)
	}
	if _, err := os.Stat(filepath.Join(project, receiptPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected tracked installation receipt", err)
	}
	exported, err := lib.Read(b)
	if err != nil || len(exported.Files) != len(second.Files) {
		t.Fatalf("project skill entered release: %v", err)
	}
}

func TestProjectSkillRecovery(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	if _, err := lib.Register(root); err != nil {
		t.Fatal(err)
	}
	tx := skillWrite{Name: "job", Location: ".harness/skills/job", Content: projectSkillDoc("job", "after crash")}
	data, _ := json.Marshal(tx)
	testPut(t, root, ".git/vbear-harness/project-skill.pending.json", string(data))
	testSkillLink(t, root, ".agents/skills/job", "../../.harness/skills/job")
	for i := 0; i < 2; i++ {
		result, err := lib.View(root)
		if err != nil || len(result.Skills) != 2 || result.Skills[1].Content != tx.Content {
			t.Fatalf("recovery: %+v %v", result, err)
		}
	}
	if got := testGet(t, root, ".claude/skills/job/SKILL.md"); got != tx.Content {
		t.Fatal(got)
	}
	testPut(t, root, ".git/vbear-harness/project-skill.pending.json", string(data))
	testPut(t, root, ".harness/skills/job/SKILL.md", "human edit")
	if _, err := lib.View(root); !errors.Is(err, ErrConflict) {
		t.Fatalf("overwrote intervening edit: %v", err)
	}
	if got := testGet(t, root, ".harness/skills/job/SKILL.md"); got != "human edit" {
		t.Fatal(got)
	}
}

func TestRollingBackPinPreservesPersonalRegistration(t *testing.T) {
	lib := fixtureLibrary(t)
	release, digest := testRelease(t, "pin")
	if _, err := lib.Publish("", release); err != nil {
		t.Fatal(err)
	}
	dir := receivingRepo(t)
	if err := lib.RepositoryAction("install", dir, digest); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Register(dir); err != nil {
		t.Fatal(err)
	}
	if err := lib.RepositoryAction("rollback", dir, digest); err != nil {
		t.Fatal(err)
	}
	c, err := lib.Catalog()
	if err != nil || len(c.Repositories) != 1 || c.Repositories[0].Mode != PersonalMode || c.Repositories[0].Digest != "" {
		t.Fatal(c, err)
	}
	view, err := lib.View(dir)
	if err != nil || view.Primary != digest || len(view.Skills) != 1 {
		t.Fatal(view, err)
	}
}

func TestScopedRepositoryAPIs(t *testing.T) {
	lib := fixtureLibrary(t)
	r, a := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	root := receivingRepo(t)
	post := func(route string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, apiBase+route, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		lib.api(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d: %s", route, w.Code, want, w.Body.String())
		}
		return w
	}
	post("/primary", map[string]string{"digest": a}, 400)
	post("/primary", map[string]string{"base": a, "digest": a}, 200)
	item := map[string]string{"path": root, "name": "desk", "content": projectSkillDoc("desk", "body"), "base": ""}
	post("/repositories/skill", item, 400)
	post("/repositories/register", map[string]string{"path": root}, 200)
	post("/repositories/skill", item, 200)
	post("/repositories/skill", item, 409)
	w := post("/repositories/view", map[string]string{"path": root}, 200)
	var view RepositoryView
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || view.Primary != a || len(view.Skills) != 2 {
		t.Fatal(view, err)
	}
}
