package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

type layersAPI struct {
	t *testing.T
	l Library
}

func (a layersAPI) post(route string, body map[string]any, want int) []byte {
	a.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, apiBase+"/repositories/"+route, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.l.api(w, r)
	if w.Code != want {
		a.t.Fatalf("%s expected %d got %d: %s", route, want, w.Code, w.Body.String())
	}
	return w.Body.Bytes()
}

func (a layersAPI) layers(route string, body map[string]any) ProjectLayers {
	a.t.Helper()
	var view ProjectLayers
	if err := json.Unmarshal(a.post(route, body, 200), &view); err != nil {
		a.t.Fatal(err)
	}
	return view
}

func layerNamed(t *testing.T, view ProjectLayers, id string) Layer {
	t.Helper()
	i := slices.IndexFunc(view.Layers, func(layer Layer) bool { return layer.ID == id })
	if i < 0 {
		t.Fatalf("no layer %s in %+v", id, view.Layers)
	}
	return view.Layers[i]
}

func fileNamed(t *testing.T, layer Layer, name string) LayerFile {
	t.Helper()
	i := slices.IndexFunc(layer.Files, func(f LayerFile) bool { return f.Path == name })
	if i < 0 {
		t.Fatalf("no file %s in %+v", name, layer.Files)
	}
	return layer.Files[i]
}

func layersFixture(t *testing.T) (layersAPI, string) {
	t.Helper()
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	saveShared(t, l, testShared("open-source", "1",
		File{Path: "skills/file-bug/SKILL.md", Content: "---\nname: file-bug\ndescription: Shared.\n---\nShared bug."},
		File{Path: "skills/file-bug/template.md", Content: "Shared template."},
		File{Path: "tools/bug", Content: "#!/bin/sh\necho shared\n", Executable: true}), "")
	saveShared(t, l, testShared("house-style", "1",
		File{Path: "tools/bug", Content: "#!/bin/sh\necho house\n", Executable: true}), "")
	return layersAPI{t, l}, repo
}

func TestLayersFollowTheOrderAgentsUse(t *testing.T) {
	api, repo := layersFixture(t)
	view := api.layers("layers", map[string]any{"path": repo})
	order := []string{}
	for _, layer := range view.Layers {
		order = append(order, layer.ID)
	}
	if want := []string{"project", "shared/house-style", "shared/open-source", "release"}; !slices.Equal(order, want) || view.Repository != testSharedID {
		t.Fatalf("order %v for %s", order, view.Repository)
	}
	if shared := layerNamed(t, view, "shared/open-source"); shared.On || len(shared.Files) != 6 || shared.Files[0].ReplacedBy != "" {
		t.Fatalf("a layer that is off must stay readable: %+v", shared)
	}
	if own := layerNamed(t, view, "project"); !own.On || own.Title != "repo rules" {
		t.Fatalf("project layer %+v", own)
	}

	view = api.layers("layers/switch", map[string]any{"path": repo, "repository": testSharedID, "on": []string{"open-source"}})
	primary, shared := layerNamed(t, view, "release"), layerNamed(t, view, "shared/open-source")
	if fileNamed(t, primary, "tools/bug").ReplacedBy != "Good open-source" || fileNamed(t, primary, "skills/check-results/SKILL.md").ReplacedBy != "repo rules" ||
		fileNamed(t, primary, "AGENTS.md").ReplacedBy != "" || fileNamed(t, shared, "skills/file-bug/SKILL.md").ReplacedBy != "repo rules" ||
		fileNamed(t, shared, "skills/file-bug/template.md").ReplacedBy != "repo rules" || fileNamed(t, shared, "rules.md").ReplacedBy != "" {
		t.Fatalf("replacements %+v %+v", primary.Files, shared.Files)
	}
	// What the page calls active is exactly what agents are served.
	sel, err := api.l.Select(repo)
	if err != nil {
		t.Fatal(err)
	}
	shown, served := map[string]string{}, map[string]string{}
	for _, layer := range view.Layers {
		for _, f := range layer.Files {
			if !layer.On || f.ReplacedBy != "" {
				continue
			}
			name := f.Path
			if layer.ID == "shared/open-source" && !strings.HasPrefix(name, "skills/") && !strings.HasPrefix(name, "tools/") {
				name = "extensions/open-source/" + name
			}
			shown[name] = f.Revision
		}
	}
	for name, f := range sel.Files() {
		served[name] = documentRevision(f.Content, f.Executable)
	}
	if !maps.Equal(shown, served) {
		t.Fatalf("page shows %v, agents get %v", shown, served)
	}

	view = api.layers("layers/switch", map[string]any{"path": repo, "repository": testSharedID, "off": []string{"project"}})
	if layerNamed(t, view, "project").On || fileNamed(t, layerNamed(t, view, "release"), "skills/check-results/SKILL.md").ReplacedBy != "" {
		t.Fatal("rules that are off still replace the primary harness")
	}
}

func TestLayerClashIsNamedAndSwappedInOneStep(t *testing.T) {
	api, repo := layersFixture(t)
	body := func(on, off []string) map[string]any {
		return map[string]any{"path": repo, "repository": testSharedID, "on": on, "off": off}
	}
	view := api.layers("layers/switch", body([]string{"open-source"}, nil))
	house := layerNamed(t, view, "shared/house-style")
	if len(house.Clashes) != 1 || house.Clashes[0].Name != "open-source" || house.Clashes[0].Item != "tools/bug" {
		t.Fatalf("clashes %+v", house.Clashes)
	}
	// One that clashes with two others names both.
	saveShared(t, api.l, testShared("notes", "1", File{Path: "skills/notes/SKILL.md", Content: "---\nname: notes\ndescription: Notes.\n---\n"}), "")
	saveShared(t, api.l, testShared("both", "1", File{Path: "skills/notes/SKILL.md", Content: "---\nname: notes\ndescription: Both.\n---\n"},
		File{Path: "tools/bug", Content: "#!/bin/sh\n", Executable: true}), "")
	view = api.layers("layers/switch", body([]string{"notes"}, nil))
	if both := layerNamed(t, view, "shared/both"); len(both.Clashes) != 2 {
		t.Fatalf("clashes %+v", both.Clashes)
	}
	api.layers("layers/switch", body(nil, []string{"notes"}))
	api.post("layers/switch", body([]string{"house-style"}, nil), 400)
	view = api.layers("layers/switch", body([]string{"house-style"}, []string{"open-source"}))
	if !layerNamed(t, view, "shared/house-style").On || layerNamed(t, view, "shared/open-source").On {
		t.Fatal("swap was not applied")
	}
	stale := body([]string{"open-source"}, []string{"house-style"})
	stale["repository"] = "github.com/owner/other"
	api.post("layers/switch", stale, 409)
}

func TestLayerSavesKeepOtherWorkAndStopAtAgreedProjects(t *testing.T) {
	api, repo := layersFixture(t)
	switchOn(t, api.l, testSharedID, "open-source")
	switchOn(t, api.l, "github.com/owner/other", "open-source")
	view := api.layers("layers", map[string]any{"path": repo})
	shared := layerNamed(t, view, "shared/open-source")
	if !slices.Equal(shared.Projects, []string{"github.com/owner/other", testSharedID}) {
		t.Fatalf("projects %v", shared.Projects)
	}
	save := map[string]any{"path": repo, "repository": testSharedID, "layer": shared.ID, "file": "rules.md",
		"content": "# New rules\n", "base": fileNamed(t, shared, "rules.md").Revision}
	// The page's own project counts too: it may have been switched on elsewhere
	// after the save dialog listed the projects.
	for _, listed := range [][]string{nil, {testSharedID}, {"github.com/owner/other"}, {AllProjects}} {
		save["projects"] = listed
		if refusal := string(api.post("layers/save", save, 400)); strings.Contains(refusal, "--also") {
			t.Fatalf("the page shows command-line advice: %s", refusal)
		}
	}
	if sel, err := api.l.Select(repo); err != nil || sel.Files()["extensions/open-source/rules.md"].Content != "# Shared rules 1" {
		t.Fatalf("a refused save reached agents: %v", err)
	}
	save["projects"] = []string{"github.com/owner/other", testSharedID}
	stale := maps.Clone(save)
	stale["repository"] = "github.com/owner/moved"
	api.post("layers/save", stale, 409)
	view = api.layers("layers/save", save)
	if sel, err := api.l.Select(repo); err != nil || sel.Files()["extensions/open-source/rules.md"].Content != "# New rules\n" {
		t.Fatalf("agents do not get the saved rules: %v", err)
	}
	if again := api.layers("layers/save", save); layerNamed(t, again, shared.ID).Version != layerNamed(t, view, shared.ID).Version {
		t.Fatal("a repeated save made another version")
	}
	save["content"] = "# Stale\n"
	api.post("layers/save", save, 409)

	// Another file in the layer changing is not a conflict.
	guide := map[string]any{"path": repo, "repository": testSharedID, "layer": shared.ID, "file": "documents/guide.md",
		"content": "Newer guide.", "base": fileNamed(t, shared, "documents/guide.md").Revision, "projects": save["projects"]}
	view = api.layers("layers/save", guide)
	var doc Document
	if err := json.Unmarshal(api.post("layers/document", map[string]any{"path": repo, "layer": shared.ID, "file": "rules.md"}, 200), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Content != "# New rules\n" || doc.Revision != fileNamed(t, layerNamed(t, view, shared.ID), "rules.md").Revision {
		t.Fatalf("document %+v", doc)
	}
	tool := map[string]any{"path": repo, "repository": testSharedID, "layer": "project", "file": "tools/hello", "content": "#!/bin/sh\necho hi\n",
		"base": fileNamed(t, layerNamed(t, view, "project"), "tools/hello").Revision}
	if view = api.layers("layers/save", tool); !fileNamed(t, layerNamed(t, view, "project"), "tools/hello").Executable {
		t.Fatal("saving a tool dropped its executable bit")
	}
	tool["base"], tool["executable"] = fileNamed(t, layerNamed(t, view, "project"), "tools/hello").Revision, false
	if view = api.layers("layers/save", tool); fileNamed(t, layerNamed(t, view, "project"), "tools/hello").Executable {
		t.Fatal("the page's executable setting was ignored")
	}
	api.post("layers/save", map[string]any{"path": repo, "repository": testSharedID, "layer": "release", "file": "AGENTS.md", "content": "x", "base": ""}, 400)
	api.post("layers/save", map[string]any{"path": repo, "repository": testSharedID, "layer": "project", "file": "../x", "content": "x", "base": ""}, 400)
	api.post("layers/document", map[string]any{"path": repo, "layer": "project", "file": "absent.md"}, 404)
}

func TestDamagedSubharnessCanBeSwitchedOffFromThePage(t *testing.T) {
	api, repo := layersFixture(t)
	switchOn(t, api.l, testSharedID, "house-style")
	refs, err := api.l.SharedExtensions()
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		if err := os.WriteFile(api.l.sharedFile(ref.Name, ref.Digest), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	view := api.layers("layers", map[string]any{"path": repo})
	house, other, release := layerNamed(t, view, "shared/house-style"), layerNamed(t, view, "shared/open-source"), layerNamed(t, view, "release")
	if !house.On || house.Problem == "" || other.On || other.Problem == "" || release.Problem == "" || !layerNamed(t, view, "project").On {
		t.Fatalf("damage is not explained: %+v", view.Layers)
	}
	view = api.layers("layers/switch", map[string]any{"path": repo, "repository": testSharedID, "off": []string{"house-style"}})
	release = layerNamed(t, view, "release")
	if layerNamed(t, view, "shared/house-style").On || release.Problem != "" || len(release.Files) == 0 {
		t.Fatalf("the project did not recover: %+v", view.Layers)
	}
}

func TestFirstProjectRulesAndCheckoutFiles(t *testing.T) {
	l := fixtureLibrary(t)
	api := layersAPI{t, l}
	r, _ := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	repo := receivingRepo(t)
	if _, err := l.Register(repo); err != nil {
		t.Fatal(err)
	}
	if view := api.layers("layers", map[string]any{"path": repo}); view.Repository != "" || len(view.Layers) != 0 {
		t.Fatalf("a checkout with no remote has no switchable layers: %+v", view)
	}
	gitTest(t, repo, "remote", "add", "origin", "git@github.com:Owner/Repo.git")
	testPut(t, repo, ".harness/extensions/documents/local.md", "In Git.")
	view := api.layers("layers", map[string]any{"path": repo})
	if own := layerNamed(t, view, "project"); len(own.Files) != 0 || !own.On {
		t.Fatalf("empty project layer %+v", own)
	}
	view = api.layers("layers/save", map[string]any{"path": repo, "repository": testSharedID, "layer": "project", "file": "project.md", "content": "# Rules\n", "base": ""})
	if sel, err := l.Select(repo); err != nil || sel.Files()["project.md"].Content != "# Rules\n" || len(layerNamed(t, view, "project").Files) != 1 {
		t.Fatalf("first rules did not reach agents: %v", err)
	}
	local := fileNamed(t, layerNamed(t, view, "checkout"), "documents/local.md")
	if local.Source != "checkout" {
		t.Fatalf("a checkout file names layer %q", local.Source)
	}
	api.post("layers/document", map[string]any{"path": repo, "layer": "checkout", "file": "AGENTS.md"}, 404)
	save := map[string]any{"path": repo, "repository": testSharedID, "layer": "checkout", "file": "documents/local.md", "content": "Edited.", "base": local.Revision}
	api.layers("layers/save", save)
	if testGet(t, repo, ".harness/extensions/documents/local.md") != "Edited." {
		t.Fatal("checkout file was not saved")
	}
	api.layers("layers/save", save)

	// Pages reread on focus, so readers of one checkout overlap.
	var group sync.WaitGroup
	failures := make(chan string, 24)
	for range 12 {
		group.Go(func() {
			view, err := l.ProjectLayers(repo)
			if err != nil || layerIndex(view, "checkout") < 0 || view.Layers[layerIndex(view, "checkout")].Problem != "" {
				failures <- fmt.Sprintf("%v %+v", err, view.Layers)
			}
			if _, err := l.LayerDocument(repo, "checkout", "documents/local.md"); err != nil {
				failures <- err.Error()
			}
		})
	}
	group.Wait()
	close(failures)
	for failure := range failures {
		t.Fatal(failure)
	}
}

func layerIndex(view ProjectLayers, id string) int {
	return slices.IndexFunc(view.Layers, func(layer Layer) bool { return layer.ID == id })
}

func TestRuntimeAnnouncesLayers(t *testing.T) {
	w := httptest.NewRecorder()
	fixtureLibrary(t).api(w, httptest.NewRequest(http.MethodGet, apiBase+"/runtime", nil))
	if !strings.Contains(w.Body.String(), `"layers":true`) || !strings.Contains(w.Body.String(), `"local":true`) {
		t.Fatal(w.Body.String())
	}
}

// Pads name and sort files by title before anyone opens them, so every list of a
// project's files has to say the title.
func TestProjectFileListsNameTheTitleOfEachFile(t *testing.T) {
	api, repo := layersFixture(t)
	saveShared(t, api.l, testShared("titles", "1",
		File{Path: "documents/a-guide.md", Content: "Intro.\r\n# Zebra crossing \r\n\r\n# Later\r\n"},
		File{Path: "documents/plain.md", Content: "No heading.\n"},
		File{Path: "tools/check.py", Content: "# not a title\n"}), "")
	shared := layerNamed(t, api.layers("layers", map[string]any{"path": repo}), "shared/titles")
	for name, want := range map[string]string{
		"rules.md": "Shared rules 1", "documents/a-guide.md": "Zebra crossing", "documents/plain.md": "", "tools/check.py": "",
	} {
		if got := fileNamed(t, shared, name).Title; got != want {
			t.Errorf("%s is titled %q, want %q", name, got, want)
		}
	}
	doc, err := api.l.LayerDocument(repo, "shared/titles", "documents/a-guide.md")
	if err != nil || doc.Title != "Zebra crossing" {
		t.Errorf("read %q, %v", doc.Title, err)
	}
	if _, err := api.l.Register(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := api.l.SaveDocument(repo, "documents/local.md", "# Local guide\n", "", nil); err != nil {
		t.Fatal(err)
	}
	view, err := api.l.editorView(repo)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(view.Documents, func(d DocumentInfo) bool { return d.Path == "documents/local.md" }); i < 0 || view.Documents[i].Title != "Local guide" {
		t.Errorf("listed %+v", view.Documents)
	}
}
