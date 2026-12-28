package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// registeredPaths lists the projects of the library in order.
func registeredPaths(t *testing.T, l Library) []string {
	t.Helper()
	c, err := l.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, row := range c.Repositories {
		paths = append(paths, row.Path)
	}
	return paths
}

func missingFixture(t *testing.T) (layersAPI, []string) {
	t.Helper()
	l := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := l.Register(receivingRepo(t)); err != nil {
			t.Fatal(err)
		}
	}
	return layersAPI{t, l}, registeredPaths(t, l)
}

func moveFolder(t *testing.T, from string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	to, err := filepath.EvalSymlinks(to)
	if err != nil {
		t.Fatal(err)
	}
	return to
}

func TestAProjectWhoseFolderIsGoneIsNamedInPlainWords(t *testing.T) {
	api, paths := missingFixture(t)
	moveFolder(t, paths[0])
	if err := os.Rename(filepath.Join(paths[1], ".git"), filepath.Join(paths[1], "old-git")); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"moved or deleted", "no longer holds a Git project"} {
		for _, route := range []string{"layers", "view"} {
			var answer struct {
				Detail string `json:"detail"`
				Gone   bool   `json:"gone"`
			}
			if err := json.Unmarshal(api.post(route, map[string]any{"path": paths[i]}, 404), &answer); err != nil {
				t.Fatal(err)
			}
			if !answer.Gone || !strings.Contains(answer.Detail, want) || strings.Contains(answer.Detail, "lstat") {
				t.Errorf("%s of project %d: %+v", route, i, answer)
			}
		}
	}
	var there map[string]any
	if err := json.Unmarshal(api.post("view", map[string]any{"path": paths[2]}, 200), &there); err != nil || there["gone"] != nil {
		t.Fatalf("a project that is there: %v, %v", there, err)
	}
	if detail := string(api.post("register", map[string]any{"path": paths[0]}, 404)); strings.Contains(detail, "lstat") || !strings.Contains(detail, paths[0]) {
		t.Errorf("adding a folder that isn't there says %s", detail)
	}
}

func TestAProjectWhoseFolderIsGoneCanLeaveTheList(t *testing.T) {
	api, paths := missingFixture(t)
	to := moveFolder(t, paths[1])
	api.post("remove", map[string]any{"path": paths[0]}, 409)
	api.post("remove", map[string]any{"path": to}, 409)
	api.post("remove", map[string]any{"path": paths[1]}, 200)
	if got := registeredPaths(t, api.l); !slices.Equal(got, []string{paths[0], paths[2]}) {
		t.Fatalf("the list is %v", got)
	}
}

func TestAProjectWhoseFolderMovedKeepsItsPlace(t *testing.T) {
	api, paths := missingFixture(t)
	to := moveFolder(t, paths[1])
	api.post("move", map[string]any{"path": paths[0], "to": to}, 409)
	api.post("move", map[string]any{"path": paths[1], "to": t.TempDir()}, 400)
	api.post("move", map[string]any{"path": paths[1], "to": filepath.Join(to, "nowhere")}, 404)
	if got := registeredPaths(t, api.l); !slices.Equal(got, paths) {
		t.Fatalf("a refused move changed the list to %v", got)
	}
	var moved Repository
	if err := json.Unmarshal(api.post("move", map[string]any{"path": paths[1], "to": to}, 200), &moved); err != nil {
		t.Fatal(err)
	}
	if want := []string{paths[0], to, paths[2]}; moved.Path != to || moved.Mode != PersonalMode || !slices.Equal(registeredPaths(t, api.l), want) {
		t.Fatalf("moved %+v, the list is %v", moved, registeredPaths(t, api.l))
	}
	if view := api.layers("layers", map[string]any{"path": to}); view.Mode != PersonalMode {
		t.Fatalf("the moved project opens as %+v", view)
	}
	// A folder that is already on the list stays there once.
	moveFolder(t, paths[2])
	api.post("move", map[string]any{"path": paths[2], "to": to}, 200)
	if got := registeredPaths(t, api.l); !slices.Equal(got, []string{paths[0], to}) {
		t.Fatalf("the list is %v", got)
	}
}

func TestAPinnedProjectThatMovedKeepsItsRelease(t *testing.T) {
	l := fixtureLibrary(t)
	api := layersAPI{t, l}
	r, digest := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	if err := l.RepositoryAction("install", receivingRepo(t), digest); err != nil {
		t.Fatal(err)
	}
	from := registeredPaths(t, l)[0]
	to := moveFolder(t, from)
	other := receivingRepo(t)
	api.post("move", map[string]any{"path": from, "to": other}, 400)
	api.post("move", map[string]any{"path": from, "to": to}, 200)
	c, err := l.Catalog()
	if err != nil || !slices.Equal(c.Repositories, []Repository{{Path: to, Digest: digest}}) {
		t.Fatalf("the list is %+v, %v", c.Repositories, err)
	}
}
