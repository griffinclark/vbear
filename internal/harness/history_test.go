package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func readHistory(t *testing.T, l Library) map[string]VersionChanges {
	t.Helper()
	w := httptest.NewRecorder()
	l.api(w, httptest.NewRequest(http.MethodGet, apiBase+"/history", nil))
	var answer struct {
		Versions []VersionChanges `json:"versions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	byDigest := map[string]VersionChanges{}
	for _, v := range answer.Versions {
		byDigest[v.Digest] = v
	}
	return byDigest
}

func TestHistorySaysWhatEachVersionChanged(t *testing.T) {
	l := fixtureLibrary(t)
	if got := readHistory(t, l); len(got) != 0 {
		t.Fatalf("an empty library has the versions %v", got)
	}
	r, _ := testRelease(t, "1")
	publish := func(base string) string {
		t.Helper()
		digest, err := l.Publish(base, r)
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	r.Files = append(r.Files, File{Path: "guides/old.md", Content: "# Old guide\n"}, File{Path: "tools/run.sh", Content: "#!/bin/sh\n"})
	first := publish("")
	r.Version = "2"
	r.Files = slices.DeleteFunc(slices.Clone(r.Files), func(f File) bool { return f.Path == "guides/old.md" })
	for i := range r.Files {
		switch r.Files[i].Path {
		case "AGENTS.md":
			r.Files[i].Content = "# New rules\n"
		case "tools/run.sh":
			r.Files[i].Executable = true
		}
	}
	r.Files = append(r.Files, File{Path: "guides/new.md", Content: "# New guide\n"})
	second := publish(first)
	r.Version = "3"
	third := publish(second)
	other := Release{Name: "Another harness", Version: "9", Source: "test", Files: []File{{Path: "AGENTS.md", Content: "a"}, {Path: "lifecycle.md", Content: "b"}}}
	imported, err := l.Publish(third, other)
	if err != nil {
		t.Fatal(err)
	}

	got := readHistory(t, l)
	want := map[string]VersionChanges{
		first: {Digest: first, First: true, Changes: []FileChange{}},
		second: {Digest: second, Changes: []FileChange{
			{Path: "AGENTS.md", Title: "New rules", How: "changed"},
			{Path: "guides/new.md", Title: "New guide", How: "new"},
			{Path: "guides/old.md", Title: "Old guide", How: "removed"},
			{Path: "tools/run.sh", How: "changed"},
		}},
		third:    {Digest: third, Changes: []FileChange{}},
		imported: {Digest: imported, First: true, Changes: []FileChange{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

// One damaged release must not hide what the others changed.
func TestHistorySkipsAReleaseItCannotRead(t *testing.T) {
	l := fixtureLibrary(t)
	digests := []string{""}
	for _, version := range []string{"1", "2", "3", "4"} {
		r, _ := testRelease(t, version)
		digest, err := l.Publish(digests[len(digests)-1], r)
		if err != nil {
			t.Fatal(err)
		}
		digests = append(digests, digest)
	}
	if err := os.Remove(filepath.Join(l.Dir, "releases", digests[2]+".json")); err != nil {
		t.Fatal(err)
	}
	got := readHistory(t, l)
	if len(got) != 4 || !got[digests[2]].Unknown || !got[digests[3]].Unknown || got[digests[4]].Unknown || len(got[digests[4]].Changes) != 1 || !got[digests[1]].First {
		t.Fatalf("got %+v", got)
	}
}
