// A subharness is an extension the user manages by name: a shared extension, or
// one repository's own rules, named by the repository. This file holds what the
// create, update and delete commands need beyond reading and switching.
package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/griffinclark/vbear/internal/config"
)

// AllProjects in Reach.Also covers every project.
const AllProjects = "all"

// Reach says which projects the user has agreed to change: the one the command
// runs in, and any others they named. A change that goes further is refused.
type Reach struct {
	Here string
	Also []string
}

// Check refuses a change to name that reaches projects outside r.
func (r Reach) Check(name string, projects ...string) error {
	missing := []string{}
	for _, id := range projects {
		if id != r.Here && !slices.Contains(r.Also, id) && !slices.Contains(r.Also, AllProjects) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	what := "changing " + name + " would also change " + strings.Join(missing, ", ")
	if len(missing) == 1 && missing[0] == name {
		what = name + " is not the current project"
	}
	return fmt.Errorf("%s. If the user agreed to that, repeat with --also %s", what, strings.Join(missing, ","))
}

// Subharness describes a shared extension or one repository's own rules.
type Subharness struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Scope       string   `json:"scope"`
	Version     string   `json:"version"`
	Digest      string   `json:"digest"`
	Projects    []string `json:"projects"`
}

// DeletedSubharness records what a deletion switched off, for restoring it.
type DeletedSubharness struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Digest   string   `json:"digest"`
	Projects []string `json:"projects"`
}

// StoredVersion is one immutable version kept in the library.
type StoredVersion struct {
	Version string    `json:"version"`
	Digest  string    `json:"digest"`
	Saved   time.Time `json:"saved"`
}

// Subharnesses lists every subharness, the projects each applies to, and the
// deleted ones that can be restored.
func (l Library) Subharnesses() ([]Subharness, []DeletedSubharness, error) {
	catalog, err := l.Catalog()
	if err != nil {
		return nil, nil, err
	}
	x, err := l.sharedIndex()
	if err != nil {
		return nil, nil, err
	}
	list, live := []Subharness{}, map[string]bool{}
	for _, ref := range x.Extensions {
		info := l.describe(ref)
		live[ref.Name] = true
		list = append(list, Subharness{ref.Name, info.Title, info.Description, "shared", ref.Version, ref.Digest, x.projectsUsing(ref.Name)})
	}
	for _, ref := range catalog.Extensions {
		projects := []string{ref.Repository}
		if x.Projects[ref.Repository].ProjectOff {
			projects = []string{}
		}
		live[ref.Repository] = true
		list = append(list, Subharness{ref.Repository, projectTitle(ref.Repository), projectDescription, "project", ref.Version, ref.Digest, projects})
	}
	deleted := []DeletedSubharness{}
	for _, d := range x.Deleted {
		if !live[d.Name] {
			deleted = append(deleted, d)
		}
	}
	return list, deleted, nil
}

// describe returns a shared extension's title and description. A damaged one
// says so instead of failing, so that it can still be switched off, deleted or
// replaced and never hides the others.
func (l Library) describe(ref SharedRef) SharedInfo {
	s, err := l.ReadShared(ref.Name, ref.Digest)
	if err == nil {
		var info SharedInfo
		if info, err = s.Info(); err == nil {
			return info
		}
	}
	return SharedInfo{Title: ref.Name + " · Damaged", Description: damaged(ref.Name, err).Error()}
}

func damaged(name string, err error) error {
	return fmt.Errorf("subharness %s is damaged (%w); switch it off, or restore a version listed by vbear harness subharness show %s", name, err, name)
}

const projectDescription = "Rules, skills, documents and tools for this project only."

func projectTitle(id string) string { return path.Base(id) + " rules" }

// StoredVersions lists a subharness's kept versions, newest first.
func (l Library) StoredVersions(name string) ([]StoredVersion, error) {
	dir := filepath.Join(l.sharedDir(), name)
	if ValidRepositoryID(name) {
		dir = filepath.Join(l.Dir, "extensions", RepositorySlug(name))
	} else if !sharedName.MatchString(name) {
		return nil, fmt.Errorf("invalid subharness name %q", name)
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []StoredVersion{}, nil
	}
	if err != nil {
		return nil, err
	}
	versions := []StoredVersion{}
	for _, entry := range entries {
		digest, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !digestPattern.MatchString(digest) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		data, err := config.ReadPinnedRegularFile(filepath.Join(dir, entry.Name()), 6*MaxBytes)
		if err != nil {
			return nil, err
		}
		var stored struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(data, &stored) != nil {
			continue // Damaged, so it can't be restored.
		}
		versions = append(versions, StoredVersion{stored.Version, digest, info.ModTime().UTC()})
	}
	sort.SliceStable(versions, func(i, j int) bool { return versions[i].Saved.After(versions[j].Saved) })
	return versions, nil
}

// NextVersion returns today's next free version, such as 2026.12.27.3.
func NextVersion(now time.Time, used []string) string {
	day, last := now.Format("2006.01.02"), 0
	for _, version := range used {
		if n, err := strconv.Atoi(strings.TrimPrefix(version, day+".")); err == nil && strings.HasPrefix(version, day+".") {
			last = max(last, n)
		}
	}
	return fmt.Sprintf("%s.%d", day, last+1)
}

// DeleteSubharness switches a subharness off everywhere and takes it off the
// list. Its stored versions stay, and the deletion can be restored.
func (l Library) DeleteSubharness(name string, reach Reach) (DeletedSubharness, error) {
	if ValidRepositoryID(name) {
		return l.deleteProjectRules(name, "", reach)
	}
	var gone DeletedSubharness
	err := l.writeShared(func(x *sharedIndex) error {
		ref, ok := x.find(name)
		if !ok {
			return x.unknown(name)
		}
		users := x.projectsUsing(name)
		if err := reach.Check(name, users...); err != nil {
			return err
		}
		for _, id := range users {
			project := x.Projects[id]
			project.On = without(project.On, name)
			x.Projects[id] = project
		}
		x.remove(name)
		gone = DeletedSubharness{name, ref.Version, ref.Digest, users}
		x.record(gone)
		return nil
	})
	return gone, err
}

// deleteProjectRules refuses rules that differ from the version in seen, unless
// seen is empty.
func (l Library) deleteProjectRules(id, seen string, reach Reach) (DeletedSubharness, error) {
	var gone DeletedSubharness
	if err := reach.Check(id, id); err != nil {
		return gone, err
	}
	// Record first: a record for rules that are still there is ignored.
	err := l.writeShared(func(x *sharedIndex) error {
		catalog, err := l.Catalog()
		if err != nil {
			return err
		}
		ref, ok := catalog.FindExtension(id)
		if !ok {
			return fmt.Errorf("%s has no project rules", id)
		}
		if seen != "" && ref.Digest != seen {
			return ErrConflict
		}
		gone = DeletedSubharness{id, ref.Version, ref.Digest, []string{id}}
		if x.Projects[id].ProjectOff {
			gone.Projects = []string{}
		}
		x.record(gone)
		return nil
	})
	if err != nil {
		return gone, err
	}
	err = l.writeCatalog(func(c *Catalog) error {
		if ref, ok := c.FindExtension(id); !ok || ref.Digest != gone.Digest {
			return ErrConflict
		}
		c.Extensions = slices.DeleteFunc(c.Extensions, func(ref ExtensionRef) bool { return ref.Repository == id })
		return nil
	})
	// The switch belonged to the deleted rules. Left behind, it would keep the
	// project's next rules off.
	return gone, errors.Join(err, l.writeShared(func(x *sharedIndex) error {
		catalog, err := l.Catalog()
		if err != nil {
			return err
		}
		if _, live := catalog.FindExtension(id); !live {
			x.switchProject(id, false)
		}
		return nil
	}))
}

// RestoreSubharness brings back a deleted subharness where it was on, or makes
// a stored version current. An empty digest means the version last deleted. A
// nonempty only replaces the projects that a deleted shared one returns to.
func (l Library) RestoreSubharness(name, digest string, only []string, reach Reach) (Subharness, error) {
	restore := l.restoreShared
	if ValidRepositoryID(name) {
		restore = l.restoreProjectRules
	}
	if err := restore(name, digest, only, reach); err != nil {
		return Subharness{Name: name}, err
	}
	return l.subharness(name)
}

func (l Library) restoreShared(name, digest string, only []string, reach Reach) error {
	return l.writeShared(func(x *sharedIndex) error {
		_, live := x.find(name)
		gone, err := x.restorable(name, &digest, live)
		if err != nil {
			return err
		}
		s, err := l.ReadShared(name, digest)
		if err != nil {
			return err
		}
		if live && len(only) > 0 {
			return fmt.Errorf("%s is not deleted, so it stays on where it is; switch it with vbear harness config", name)
		}
		if len(only) == 0 && !live {
			only = gone.Projects
		}
		for _, id := range only {
			if !ValidRepositoryID(id) {
				return fmt.Errorf("invalid repository identity %q", id)
			}
			project := x.Projects[id]
			project.On = append(without(project.On, name), name)
			sort.Strings(project.On)
			x.Projects[id] = project
		}
		users := x.projectsUsing(name)
		if err := reach.Check(name, users...); err != nil {
			return err
		}
		if err := l.checkUsers(*x, s); err != nil {
			return err
		}
		x.remove(name)
		x.Extensions = append(x.Extensions, SharedRef{name, s.Version, digest})
		x.forget(name)
		return nil
	})
}

func (l Library) restoreProjectRules(id, digest string, only []string, reach Reach) error {
	if len(only) > 0 {
		return errors.New("a project's own rules can only return to that project")
	}
	if err := reach.Check(id, id); err != nil {
		return err
	}
	var e Extension
	current := ""
	err := l.writeShared(func(x *sharedIndex) error {
		catalog, err := l.Catalog()
		if err != nil {
			return err
		}
		ref, live := catalog.FindExtension(id)
		current = ref.Digest
		gone, err := x.restorable(id, &digest, live)
		if err != nil {
			return err
		}
		if e, err = l.ReadExtension(id, digest); err != nil {
			return err
		}
		if !live && gone.Name != "" {
			x.switchProject(id, len(gone.Projects) == 0)
		}
		return nil
	})
	if err != nil {
		return err
	}
	_, err = l.SaveExtension(e, current)
	return err
}

// restorable returns the deletion record, if there is one, and fills in an
// empty digest from it.
func (x sharedIndex) restorable(name string, digest *string, live bool) (DeletedSubharness, error) {
	gone, ok := x.deleted(name)
	if *digest == "" {
		if live || !ok {
			return gone, fmt.Errorf("%s was not deleted; choose a version from vbear harness subharness show %s with --digest", name, name)
		}
		*digest = gone.Digest
	}
	return gone, nil
}

func (x *sharedIndex) forget(name string) {
	x.Deleted = slices.DeleteFunc(x.Deleted, func(d DeletedSubharness) bool { return d.Name == name })
}

func (x *sharedIndex) record(gone DeletedSubharness) {
	x.forget(gone.Name)
	x.Deleted = append(x.Deleted, gone)
}

// switchProject turns a project's own rules on or off.
func (x *sharedIndex) switchProject(id string, off bool) {
	project := x.Projects[id]
	project.ProjectOff = off
	x.Projects[id] = project
}

// writeVersion stores an immutable version. A version that is already stored
// keeps its file, whose time says when it was first saved.
func writeVersion(file string, data []byte) error {
	if stored, err := os.ReadFile(file); err == nil && bytes.Equal(stored, data) {
		return nil
	}
	return config.AtomicWrite(file, data, 0600)
}

// SavedGeneral describes a new general harness. NotIncluded names a newer
// library release that was not in use, whose changes the new one leaves out.
type SavedGeneral struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Digest      string `json:"digest"`
	NotIncluded string `json:"not_included,omitempty"`
}

// SaveGeneral stores the files in dir as the next general harness and starts
// using it. The base must be the release in use, which after a rollback is not
// the library's newest.
func (l Library) SaveGeneral(dir, version, base string, reach Reach) (SavedGeneral, error) {
	saved := SavedGeneral{Name: GeneralHarness}
	if !slices.Contains(reach.Also, AllProjects) {
		return saved, errors.New("the general harness applies to every project. If the user agreed to that, repeat with --also all")
	}
	catalog, err := l.Catalog()
	if err != nil {
		return saved, err
	}
	if base != catalog.Primary {
		return saved, ErrConflict
	}
	current, err := l.Read(base)
	if err != nil {
		return saved, err
	}
	used := []string{}
	for _, r := range catalog.Releases {
		used = append(used, r.Version)
		if r.Digest == catalog.Current && r.Digest != base {
			saved.NotIncluded = r.Version
		}
	}
	if version == "" {
		version = NextVersion(time.Now(), used)
	}
	files, err := ReleaseFiles(dir)
	if err != nil {
		return saved, err
	}
	saved.Version = version
	saved.Digest, err = l.publishPrimary(catalog.Current, base, Release{Name: current.Name, Version: version, Source: "Edited in vbear from " + base, Files: files})
	return saved, err
}

// ReleaseFiles reads an exported general harness.
func ReleaseFiles(dir string) ([]File, error) { return readBundleDirectory(dir) }

// ExportGeneral writes the general harness below an empty or new directory.
func (l Library) ExportGeneral(dir string) (string, error) {
	catalog, err := l.Catalog()
	if err != nil {
		return "", err
	}
	release, err := l.Read(catalog.Primary)
	if err != nil {
		return "", err
	}
	return catalog.Primary, writeBundleDirectory(release.Files, dir)
}

// SaveSubharness stores the files in dir as a new version of a shared extension
// or of one repository's own rules, and makes it current.
func (l Library) SaveSubharness(name, version, dir, base string, reach Reach) (Subharness, error) {
	failed := Subharness{Name: name}
	if ValidRepositoryID(name) {
		if err := reach.Check(name, name); err != nil {
			return failed, err
		}
		e, err := ExtensionFromDirectory(name, version, dir)
		if err != nil {
			return failed, err
		}
		if _, err = l.SaveExtension(e, base); err != nil {
			return failed, err
		}
	} else {
		s, err := SharedFromDirectory(name, version, dir)
		if err != nil {
			return failed, err
		}
		if _, err = l.SaveShared(s, base, reach); err != nil {
			return failed, err
		}
	}
	return l.subharness(name)
}

func (l Library) subharness(name string) (Subharness, error) {
	list, _, err := l.Subharnesses()
	if err != nil {
		return Subharness{Name: name}, err
	}
	for _, s := range list {
		if s.Name == name {
			return s, nil
		}
	}
	return Subharness{Name: name}, fmt.Errorf("there is no subharness %q", name)
}
