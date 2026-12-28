package harness

import (
	"slices"
	"strings"
	"sync"
)

// FileChange says that a version added, changed or removed a file.
type FileChange struct {
	Path  string `json:"path"`
	Title string `json:"title,omitempty"`
	How   string `json:"how"` // new, changed or removed
}

// VersionChanges compares a version with the one published before it under the
// same name. The first one has nothing to compare with, and Unknown says that
// one of the two can't be read.
type VersionChanges struct {
	Digest  string       `json:"digest"`
	First   bool         `json:"first,omitempty"`
	Unknown bool         `json:"unknown,omitempty"`
	Changes []FileChange `json:"changes"`
}

// A release never changes, so neither does the difference between two of them.
var knownChanges sync.Map

type releasePair struct{ dir, before, after string }

// History lists what every version in the catalog changed, newest first.
func (l Library) History() ([]VersionChanges, error) {
	c, err := l.Catalog()
	if err != nil {
		return nil, err
	}
	versions := make([]VersionChanges, 0, len(c.Releases))
	// Each release is compared twice, so keep the last one that was read.
	var last struct {
		digest string
		files  []File
		err    error
	}
	read := func(digest string) ([]File, error) {
		if last.digest != digest {
			r, err := l.Read(digest)
			last.digest, last.files, last.err = digest, r.Files, err
		}
		return last.files, last.err
	}
	for i, release := range c.Releases {
		version := VersionChanges{Digest: release.Digest, Changes: []FileChange{}}
		older := slices.IndexFunc(c.Releases[i+1:], func(s Summary) bool { return s.Name == release.Name })
		if older < 0 {
			version.First = true
			versions = append(versions, version)
			continue
		}
		pair := releasePair{l.Dir, c.Releases[i+1+older].Digest, release.Digest}
		if known, ok := knownChanges.Load(pair); ok {
			version.Changes = known.([]FileChange)
		} else {
			after, err := read(pair.after)
			before, beforeErr := read(pair.before)
			if version.Unknown = err != nil || beforeErr != nil; !version.Unknown {
				version.Changes = compareFiles(before, after)
				knownChanges.Store(pair, version.Changes)
			}
		}
		versions = append(versions, version)
	}
	return versions, nil
}

func compareFiles(before, after []File) []FileChange {
	old := map[string]File{}
	for _, f := range before {
		old[f.Path] = f
	}
	changes := []FileChange{}
	add := func(f File, how string) {
		changes = append(changes, FileChange{f.Path, documentTitle(f), how})
	}
	for _, f := range after {
		previous, existed := old[f.Path]
		delete(old, f.Path)
		if !existed {
			add(f, "new")
		} else if previous != f {
			add(f, "changed")
		}
	}
	for _, f := range old {
		add(f, "removed")
	}
	slices.SortFunc(changes, func(a, b FileChange) int { return strings.Compare(a.Path, b.Path) })
	return changes
}
