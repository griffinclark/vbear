package harness

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const otherID = "github.com/owner/other"

func TestChangesStopAtProjectsTheUserDidNotAgreeTo(t *testing.T) {
	l := fixtureLibrary(t)
	first := saveShared(t, l, testShared("open-source", "1"), "")
	switchOn(t, l, testSharedID, "open-source")
	if _, err := l.SaveShared(testShared("open-source", "2"), first, Reach{Here: testSharedID}); err != nil {
		t.Fatalf("asked about the current project: %v", err)
	}
	switchOn(t, l, otherID, "open-source")
	second, _ := testShared("open-source", "2").Digest()
	for name, change := range map[string]func(Reach) error{
		"save":    func(r Reach) error { _, err := l.SaveShared(testShared("open-source", "3"), second, r); return err },
		"restore": func(r Reach) error { _, err := l.RestoreSubharness("open-source", first, nil, r); return err },
		"delete":  func(r Reach) error { _, err := l.DeleteSubharness("open-source", r); return err },
	} {
		err := change(Reach{Here: testSharedID, Also: []string{"github.com/owner/unrelated"}})
		if err == nil || !strings.Contains(err.Error(), "--also "+otherID) || strings.Contains(err.Error(), testSharedID) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	x, err := l.sharedIndex()
	if ref, ok := x.find("open-source"); err != nil || !ok || ref.Version != "2" || len(x.projectsUsing("open-source")) != 2 {
		t.Fatalf("a refused change was partly saved: %+v %v", x, err)
	}
	if _, err := l.SaveShared(testShared("open-source", "3"), second, Reach{Here: testSharedID, Also: []string{otherID}}); err != nil {
		t.Fatal(err)
	}
}

func TestDeletedSharedSubharnessComesBackWhereItWasOn(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	saveShared(t, l, testShared("open-source", "1"), "")
	saveShared(t, l, testShared("security", "1"), "")
	switchOn(t, l, testSharedID, "open-source", "security")
	switchOn(t, l, otherID, "open-source")
	all := Reach{Also: []string{AllProjects}}
	gone, err := l.DeleteSubharness("open-source", all)
	if err != nil || gone.Version != "1" || strings.Join(gone.Projects, ",") != otherID+","+testSharedID {
		t.Fatalf("%+v %v", gone, err)
	}
	sel, err := l.Select(repo)
	if err != nil || len(sel.Extensions) != 1 || sel.Extensions[0].Name != "security" {
		t.Fatalf("%+v %v", sel.Extensions, err)
	}
	if _, deleted, err := l.Subharnesses(); err != nil || len(deleted) != 1 {
		t.Fatalf("%v %v", deleted, err)
	}
	if _, err := l.RestoreSubharness("open-source", "", nil, Reach{Here: testSharedID}); err == nil {
		t.Fatal("restored into another project without agreement")
	}
	back, err := l.RestoreSubharness("open-source", "", nil, all)
	if err != nil || back.Title == "" || back.Scope != "shared" || len(back.Projects) != 2 {
		t.Fatalf("%+v %v", back, err)
	}
	if sel, _ = l.Select(repo); len(sel.Extensions) != 2 {
		t.Fatalf("not restored: %+v", sel.Extensions)
	}
	if _, deleted, _ := l.Subharnesses(); len(deleted) != 0 {
		t.Fatalf("still listed as deleted: %v", deleted)
	}
	if _, err := l.RestoreSubharness("open-source", "", nil, all); err == nil || !strings.Contains(err.Error(), "--digest") {
		t.Fatalf("restored something that is not deleted: %v", err)
	}
}

func TestProjectRulesCanBeDeletedAndRestored(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	before, err := l.Select(repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.DeleteSubharness(testSharedID, Reach{Here: otherID}); err == nil {
		t.Fatal("deleted another project's rules without agreement")
	}
	if _, err := l.DeleteSubharness(testSharedID, Reach{Here: testSharedID}); err != nil {
		t.Fatal(err)
	}
	if sel, err := l.Select(repo); err != nil || sel.Extension != nil {
		t.Fatalf("rules still apply: %+v %v", sel.Extension, err)
	}
	if _, err := l.DeleteSubharness(testSharedID, Reach{Here: testSharedID}); err == nil {
		t.Fatal("deleted rules twice")
	}
	if _, err := l.RestoreSubharness(testSharedID, "", nil, Reach{Here: testSharedID}); err != nil {
		t.Fatal(err)
	}
	if sel, err := l.Select(repo); err != nil || sel.ExtensionDigest != before.ExtensionDigest {
		t.Fatalf("restored %s, want %s: %v", sel.ExtensionDigest, before.ExtensionDigest, err)
	}
}

func TestEarlierVersionCanBeMadeCurrent(t *testing.T) {
	l := fixtureLibrary(t)
	first := saveShared(t, l, testShared("open-source", "1"), "")
	saveShared(t, l, testShared("open-source", "2"), first)
	if versions, err := l.StoredVersions("open-source"); err != nil || len(versions) != 2 {
		t.Fatalf("%v %v", versions, err)
	}
	restored, err := l.RestoreSubharness("open-source", first, nil, Reach{})
	if err != nil || restored.Version != "1" {
		t.Fatalf("%+v %v", restored, err)
	}
	if list, _ := l.SharedExtensions(); len(list) != 1 || list[0].Digest != first {
		t.Fatalf("%+v", list)
	}
	if _, err := l.RestoreSubharness("open-source", strings.Repeat("0", 64), nil, Reach{}); err == nil {
		t.Fatal("restored a version that is not stored")
	}
}

func TestNextVersion(t *testing.T) {
	day := time.Date(2026, 12, 27, 9, 0, 0, 0, time.Local)
	for want, used := range map[string][]string{
		"2026.12.27.1":  {"2026.12.26.9", "2026.12.27.x", "draft"},
		"2026.12.27.11": {"2026.12.27.2", "2026.12.27.10"},
	} {
		if got := NextVersion(day, used); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}

func TestGeneralHarnessSaveNeedsAgreementAndTheCurrentBase(t *testing.T) {
	l := fixtureLibrary(t)
	r, digest := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "general")
	if got, err := l.ExportGeneral(dir); err != nil || got != digest {
		t.Fatalf("%s %v", got, err)
	}
	testPut(t, dir, "lifecycle.md", "Changed.")
	all := Reach{Also: []string{AllProjects}}
	if _, err := l.SaveGeneral(dir, "", digest, Reach{Here: testSharedID}); err == nil || !strings.Contains(err.Error(), "--also all") {
		t.Fatalf("changed every project without agreement: %v", err)
	}
	if _, err := l.SaveGeneral(dir, "", strings.Repeat("0", 64), all); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale base: %v", err)
	}
	next, err := l.SaveGeneral(dir, "", digest, all)
	if err != nil {
		t.Fatal(err)
	}
	saved := next.Digest
	c, err := l.Catalog()
	if err != nil || c.Primary != saved || c.Current != saved || next.Version == "1" || next.NotIncluded != "" {
		t.Fatalf("not in use: %+v %v", c, err)
	}
	stored, err := l.Read(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range stored.Files {
		if f.Path == "lifecycle.md" && f.Content != "Changed." || f.Path == "tools/bug" && !f.Executable {
			t.Fatalf("wrong %s", f.Path)
		}
	}
}

func TestGeneralHarnessSaveAfterRollback(t *testing.T) {
	l := fixtureLibrary(t)
	r, first := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	newer, second := testRelease(t, "2")
	if _, err := l.Publish(first, newer); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "general")
	if got, err := l.ExportGeneral(dir); err != nil || got != first {
		t.Fatalf("exported %s, want the release in use: %v", got, err)
	}
	testPut(t, dir, "lifecycle.md", "Changed.")
	all := Reach{Also: []string{AllProjects}}
	if _, err := l.SaveGeneral(dir, "2", first, all); err == nil {
		t.Fatal("reused a version label")
	}
	saved, err := l.SaveGeneral(dir, "3", first, all)
	if err != nil || saved.NotIncluded != "2" {
		t.Fatalf("%+v %v", saved, err)
	}
	if c, err := l.Catalog(); err != nil || c.Primary != saved.Digest || c.Current != saved.Digest || saved.Digest == second {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestRefusedGeneralHarnessSavePublishesNothing(t *testing.T) {
	l := fixtureLibrary(t)
	r, digest := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "general")
	if _, err := l.ExportGeneral(dir); err != nil {
		t.Fatal(err)
	}
	// Two packages that claim one skill name cannot be selected.
	for _, folder := range []string{"one", "two"} {
		testPut(t, dir, "skills/"+folder+"/SKILL.md", "---\nname: deploy\ndescription: Deploy.\n---\nDeploy.")
	}
	all := Reach{Also: []string{AllProjects}}
	if _, err := l.SaveGeneral(dir, "", digest, all); err == nil {
		t.Fatal("saved a release that cannot be used")
	}
	if c, err := l.Catalog(); err != nil || c.Current != digest || c.Primary != digest || len(c.Releases) != 1 {
		t.Fatalf("a refused save changed the library: %+v %v", c, err)
	}
}

func TestRestoreOnlyInChosenProjects(t *testing.T) {
	l := fixtureLibrary(t)
	saveShared(t, l, testShared("open-source", "1"), "")
	switchOn(t, l, testSharedID, "open-source")
	switchOn(t, l, otherID, "open-source")
	if _, err := l.DeleteSubharness("open-source", Reach{Also: []string{AllProjects}}); err != nil {
		t.Fatal(err)
	}
	back, err := l.RestoreSubharness("open-source", "", []string{testSharedID}, Reach{Here: testSharedID})
	if err != nil || strings.Join(back.Projects, ",") != testSharedID {
		t.Fatalf("%+v %v", back, err)
	}
	if _, err := l.RestoreSubharness("open-source", back.Digest, []string{otherID}, Reach{Also: []string{AllProjects}}); err == nil {
		t.Fatal("ignored --only for a subharness that is not deleted")
	}
}

func TestDeletedProjectRulesTakeTheirSwitchWithThem(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	here := Reach{Here: testSharedID}
	on := func() bool {
		sel, err := l.Select(repo)
		if err != nil {
			t.Fatal(err)
		}
		return sel.Extension != nil
	}
	if err := l.SwitchExtensions(testSharedID, nil, []string{ProjectExtension}); err != nil {
		t.Fatal(err)
	}
	gone, err := l.DeleteSubharness(testSharedID, here)
	if err != nil || len(gone.Projects) != 0 {
		t.Fatalf("recorded rules that were off as on: %+v %v", gone, err)
	}
	if _, err := l.RestoreSubharness(testSharedID, "", nil, here); err != nil {
		t.Fatal(err)
	}
	if on() {
		t.Fatal("restoring switched on rules that were off")
	}
	if _, err := l.DeleteSubharness(testSharedID, here); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	testPut(t, dir, "project.md", "New rules.")
	saved, err := l.SaveSubharness(testSharedID, "9", dir, "", here)
	if err != nil || len(saved.Projects) != 1 || !on() {
		t.Fatalf("new rules start switched off: %+v %v", saved, err)
	}
}

func TestForkKeepsUpstreamIdentityWithNothingOn(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	gitTest(t, repo, "remote", "rename", "origin", "upstream")
	gitTest(t, repo, "remote", "add", "origin", "https://github.com/me/repo.git")
	is := func(step string) {
		t.Helper()
		if id, err := l.ResolveRepository(repo); err != nil || id != testSharedID {
			t.Fatalf("%s: %s %v", step, id, err)
		}
	}
	is("with rules")
	if _, err := l.DeleteSubharness(testSharedID, Reach{Here: testSharedID}); err != nil {
		t.Fatal(err)
	}
	is("after deleting the rules")
	saveShared(t, l, testShared("open-source", "1"), "")
	switchOn(t, l, testSharedID, "open-source")
	if err := l.SwitchExtensions(testSharedID, nil, []string{"open-source"}); err != nil {
		t.Fatal(err)
	}
	is("after switching the last one off")
}

func TestParallelProjectSavesWaitTheirTurn(t *testing.T) {
	l := fixtureLibrary(t)
	errs := make(chan error)
	for i := range 8 {
		go func() {
			id := fmt.Sprintf("github.com/owner/repo%d", i)
			_, err := l.SaveExtension(Extension{Repository: id, Version: "1", Files: []File{{"project.md", "Rules.", false}}}, "")
			errs <- err
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if c, err := l.Catalog(); err != nil || len(c.Extensions) != 8 {
		t.Fatalf("%d %v", len(c.Extensions), err)
	}
}

func TestRestoredVersionKeepsItsPlaceInHistory(t *testing.T) {
	l := fixtureLibrary(t)
	save := func(version, base string) string {
		t.Helper()
		digest, err := l.SaveExtension(Extension{Repository: testSharedID, Version: version, Files: []File{{"project.md", version, false}}}, base)
		if err != nil {
			t.Fatal(err)
		}
		saved := time.Now().Add(-time.Hour)
		if version == "2" {
			saved = saved.Add(time.Minute)
		}
		if err := os.Chtimes(l.extensionFile(testSharedID, digest), saved, saved); err != nil {
			t.Fatal(err)
		}
		return digest
	}
	first := save("1", "")
	save("2", first)
	if _, err := l.RestoreSubharness(testSharedID, first, nil, Reach{Here: testSharedID}); err != nil {
		t.Fatal(err)
	}
	if versions, err := l.StoredVersions(testSharedID); err != nil || len(versions) != 2 || versions[0].Version != "2" {
		t.Fatalf("%+v %v", versions, err)
	}
}

func TestRepeatedDeleteInAForkStopsAtTheFork(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	fork := "github.com/me/repo"
	for _, args := range [][]string{{"remote", "rename", "origin", "upstream"}, {"remote", "add", "origin", "https://" + fork + ".git"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	for _, id := range []string{testSharedID, fork} {
		catalog, err := l.Catalog()
		if err != nil {
			t.Fatal(err)
		}
		current, _ := catalog.FindExtension(id)
		if _, err := l.SaveExtension(Extension{Repository: id, Version: "9", Files: []File{{Path: "project.md", Content: "# " + id}}}, current.Digest); err != nil {
			t.Fatal(err)
		}
	}
	here := func() string {
		t.Helper()
		id, err := l.ResolveRepository(repo)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if here() != fork {
		t.Fatalf("the fork's rules are ignored: %s", here())
	}
	if _, err := l.DeleteSubharness(fork, Reach{Here: here()}); err != nil {
		t.Fatal(err)
	}
	if here() != fork {
		t.Fatalf("the current project became %s", here())
	}
	if _, err := l.DeleteSubharness(here(), Reach{Here: here()}); err == nil {
		t.Fatal("deleted again")
	}
	if catalog, _ := l.Catalog(); !slices.ContainsFunc(catalog.Extensions, func(r ExtensionRef) bool { return r.Repository == testSharedID }) {
		t.Fatal("the upstream project lost its rules")
	}
	if back, err := l.RestoreSubharness(here(), "", nil, Reach{Here: here()}); err != nil || back.Name != fork {
		t.Fatalf("%+v %v", back, err)
	}
}

func TestDamagedSubharnessCanBeHandledAndHidesNoOther(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	first := saveShared(t, l, testShared("broken", "1"), "")
	second := saveShared(t, l, testShared("broken", "2"), first)
	saveShared(t, l, testShared("sound", "1"), "")
	switchOn(t, l, testSharedID, "broken")
	if err := os.WriteFile(filepath.Join(l.sharedDir(), "broken", second+".json"), []byte(`{"name":`), 0600); err != nil {
		t.Fatal(err)
	}
	here := Reach{Here: testSharedID}
	list, _, err := l.Subharnesses()
	if err != nil || len(list) < 2 || !strings.HasSuffix(list[0].Title, "Damaged") || !strings.Contains(list[0].Description, "broken is damaged") {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := l.ProjectConfig(testSharedID); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Select(repo); err == nil || !strings.Contains(err.Error(), "subharness broken is damaged") {
		t.Fatalf("the damaged one is not named: %v", err)
	}
	if err := l.SwitchExtensions(testSharedID, nil, []string{"broken"}); err != nil {
		t.Fatal(err)
	}
	switchOn(t, l, testSharedID, "sound")
	if _, err := l.DeleteSubharness("broken", here); err != nil {
		t.Fatal(err)
	}
	if versions, err := l.StoredVersions("broken"); err != nil || len(versions) != 1 || versions[0].Digest != first {
		t.Fatalf("%+v %v", versions, err)
	}
	if back, err := l.RestoreSubharness("broken", first, nil, here); err != nil || back.Version != "1" {
		t.Fatalf("%+v %v", back, err)
	}
}

func TestFailedRestoreKeepsTheSwitch(t *testing.T) {
	l := fixtureLibrary(t)
	extensionCheckout(t, l)
	here := Reach{Here: testSharedID}
	if err := l.SwitchExtensions(testSharedID, nil, []string{ProjectExtension}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.DeleteSubharness(testSharedID, here); err != nil {
		t.Fatal(err)
	}
	if _, err := l.RestoreSubharness(testSharedID, strings.Repeat("a", 64), nil, here); err == nil {
		t.Fatal("restored a version that is not stored")
	}
	if x, err := l.sharedIndex(); err != nil || x.Projects[testSharedID].ProjectOff {
		t.Fatalf("the project's next rules would be off: %+v %v", x.Projects, err)
	}
}
