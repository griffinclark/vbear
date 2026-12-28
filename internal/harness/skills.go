// Adding, updating, removing and undoing skills that came from a file. A place is
// where a skill can go: the primary harness, a shared subharness, or one
// project's own rules. Every change saves a new version of each place.
package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	// PrimaryTarget names the harness that every project follows.
	PrimaryTarget = "primary"
	// SharedTarget starts the ID of a shared subharness.
	SharedTarget = sharedLayer
)

// SkillPlace is one place that can hold a skill, as the page shows it.
type SkillPlace struct {
	ID          string   `json:"id"` // primary, shared/NAME or a project
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Kind        string   `json:"kind"` // primary, shared or project
	Digest      string   `json:"digest"`
	Projects    []string `json:"projects"`
	// Problem says why nothing can be saved here.
	Problem string `json:"problem,omitempty"`
	// Copy is the skill of the same name that this place already has.
	Copy *SkillCopy `json:"copy,omitempty"`
	// Clashes are other places that are on together with this one and would keep
	// a different copy.
	Clashes []SkillClash `json:"clashes"`
	files   []File
}

// SkillCopy describes a skill that a place has now.
type SkillCopy struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// FromFile is false for a skill that someone wrote in vbear.
	FromFile bool   `json:"from_file"`
	Source   string `json:"source"`
	Version  string `json:"version"`
	// Edited lists the files that changed since the skill was added.
	Edited []string `json:"edited"`
	// Same and Relation compare it with the file under review.
	Same     bool   `json:"same"`
	Relation string `json:"relation,omitempty"` // newer, older, same or different
	Files    []File `json:"files,omitempty"`
}

type SkillClash struct {
	Place   string `json:"place"`
	Title   string `json:"title"`
	Project string `json:"project"`
}

// SkillReview is everything a person needs to decide where a skill goes.
type SkillReview struct {
	Skill  SkillPackage `json:"skill"`
	Here   string       `json:"here"`
	Places []SkillPlace `json:"places"`
	// Pinned projects keep their own release, so the primary harness and what it
	// gains don't reach them.
	Pinned   []string `json:"pinned"`
	Selected []string `json:"selected"`
}

// InstalledSkill is one skill that came from a file, in one place.
type InstalledSkill struct {
	SkillCopy
	Place    string   `json:"place"`
	Title    string   `json:"title"`
	Digest   string   `json:"digest"`
	Projects []string `json:"projects"`
}

// SkillTarget is a place that the person chose, as they saw it.
type SkillTarget struct {
	Place    string   `json:"place"`
	Digest   string   `json:"digest"`
	Projects []string `json:"projects"`
}

// SavedSkill records what changed in one place, which is what undo needs.
type SavedSkill struct {
	Place    string   `json:"place"`
	Title    string   `json:"title"`
	Version  string   `json:"version"`
	Projects []string `json:"projects"`
	Removed  bool     `json:"removed,omitempty"`
	Before   string   `json:"before"`
	After    string   `json:"after"`
	off      bool     // a removed project's own rules were switched off
	current  string   // the newest release before a change to the primary harness
}

// SkillChange is the result of adding, updating or removing a skill.
type SkillChange struct {
	Name    string       `json:"name"`
	Version string       `json:"version"`
	Saved   []SavedSkill `json:"saved"`
	// Kept are places that have the person's own changes, which were left alone.
	Kept     []string `json:"kept"`
	Warnings []string `json:"warnings"`
}

// SkillTargetID turns a name from the command line into a place's ID.
func (l Library) SkillTargetID(name, here string) (string, error) {
	switch {
	case name == PrimaryTarget || name == GeneralHarness:
		return PrimaryTarget, nil
	case name == ProjectExtension:
		if here == "" {
			return "", errors.New("this folder is not in a checkout with an origin remote; name the project, such as github.com/owner/repo")
		}
		return here, nil
	case !strings.HasPrefix(name, SharedTarget) && ValidRepositoryID(name):
		return name, nil
	}
	x, err := l.sharedIndex()
	if err != nil {
		return "", err
	}
	name = strings.TrimPrefix(name, SharedTarget)
	if _, ok := x.find(name); !ok {
		names := []string{PrimaryTarget, ProjectExtension}
		for _, ref := range x.Extensions {
			names = append(names, ref.Name)
		}
		return "", fmt.Errorf("there is no subharness %q; available: %s", name, strings.Join(names, ", "))
	}
	return SharedTarget + name, nil
}

// SkillTargetName is how a person names a place on the command line.
func SkillTargetName(id string) string {
	if name := strings.TrimPrefix(id, SharedTarget); name != PrimaryTarget {
		return name
	}
	return id
}

// skillPlaces lists every place a skill can go, with its files. The current
// project and the projects in also are included before they have any rules.
func (l Library) skillPlaces(here string, also ...string) ([]SkillPlace, error) {
	catalog, err := l.Catalog()
	if err != nil {
		return nil, err
	}
	if catalog.Primary == "" {
		return nil, errors.New("there is no harness on this computer yet. Run vbear init in one of your projects, then try again")
	}
	release, err := l.Read(catalog.Primary)
	if err != nil {
		return nil, err
	}
	primary := SkillPlace{ID: PrimaryTarget, Title: "Primary harness", Kind: "primary", Digest: catalog.Primary, Projects: []string{}, files: release.Files}
	for _, row := range catalog.Repositories {
		if row.Mode == PersonalMode {
			primary.Projects = append(primary.Projects, filepath.Base(row.Path))
		}
	}
	places := []SkillPlace{primary}
	list, _, err := l.Subharnesses()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, s := range list {
		place := SkillPlace{ID: s.Name, Title: s.Title, Description: s.Description, Kind: s.Scope, Digest: s.Digest, Projects: s.Projects}
		if s.Scope == "shared" {
			place.ID = SharedTarget + s.Name
			var bundle Shared
			bundle, err = l.ReadShared(s.Name, s.Digest)
			place.files = bundle.Files
		} else {
			var own Extension
			own, err = l.ReadExtension(s.Name, s.Digest)
			place.files = own.Files
		}
		if err != nil {
			place.Problem = damaged(s.Name, err).Error()
		}
		known[place.ID] = true
		places = append(places, place)
	}
	for _, id := range append([]string{here}, also...) {
		if ValidRepositoryID(id) && !strings.HasPrefix(id, SharedTarget) && !known[id] {
			known[id] = true
			places = append(places, SkillPlace{ID: id, Title: projectTitle(id), Description: projectDescription, Kind: "project", Projects: []string{id}})
		}
	}
	rank := func(p SkillPlace) int {
		switch {
		case p.Kind == "primary":
			return 0
		case p.Kind == "shared":
			return 1
		case p.ID == here:
			return 2
		}
		return 3
	}
	sort.SliceStable(places, func(i, j int) bool {
		if a, b := rank(places[i]), rank(places[j]); a != b {
			return a < b
		}
		return strings.ToLower(places[i].Title) < strings.ToLower(places[j].Title)
	})
	for i := range places {
		places[i].Clashes = []SkillClash{}
	}
	return places, nil
}

// skillFiles returns the files of the skill kept in directory name, with paths
// relative to it, and what vbear remembers about the file it came from.
func skillFiles(bundle []File, name string) ([]File, *skillSourceData) {
	files := []File{}
	var record *skillSourceData
	for _, f := range bundle {
		rel, ok := strings.CutPrefix(f.Path, "skills/"+name+"/")
		if !ok {
			continue
		}
		if rel == skillSourceFile {
			record = &skillSourceData{}
			if json.Unmarshal([]byte(f.Content), record) != nil {
				record = &skillSourceData{}
			}
			continue
		}
		f.Path = rel
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, record
}

func (p SkillPlace) skill(name string) *SkillCopy {
	files, record := skillFiles(p.files, name)
	if len(files) == 0 {
		return nil
	}
	found := &SkillCopy{Name: name, Edited: []string{}, Files: files}
	if i := slices.IndexFunc(files, func(f File) bool { return f.Path == "SKILL.md" }); i >= 0 {
		found.Description = skillDescription(files[i].Content)
	}
	if record != nil {
		found.FromFile, found.Source, found.Version = true, record.Source, record.Version
		now := skillChecksums(files)
		for file, sum := range now {
			if record.Files[file] != sum {
				found.Edited = append(found.Edited, file)
			}
		}
		for file := range record.Files {
			if now[file] == "" {
				found.Edited = append(found.Edited, file)
			}
		}
		sort.Strings(found.Edited)
	}
	return found
}

// ReviewSkill describes each place the skill can go. The places in selected are
// ticked, which decides nothing.
func (l Library) ReviewSkill(pkg SkillPackage, here string, selected []string) (SkillReview, error) {
	review := SkillReview{Skill: pkg, Here: here, Pinned: []string{}, Selected: append([]string{}, selected...)}
	places, err := l.skillPlaces(here, selected...)
	if err != nil {
		return review, err
	}
	catalog, err := l.Catalog()
	if err != nil {
		return review, err
	}
	for _, row := range catalog.Repositories {
		if row.Mode != PersonalMode {
			review.Pinned = append(review.Pinned, filepath.Base(row.Path))
		}
	}
	for i := range places {
		found := places[i].skill(pkg.Name)
		if found == nil {
			continue
		}
		found.Same = skillDigest(found.Files) == pkg.Digest
		if found.FromFile && found.Source == pkg.Source && pkg.Source != "" {
			found.Relation = compareVersions(found.Version, pkg.Version)
		}
		places[i].Copy = found
	}
	for i := range places {
		for _, other := range places {
			if places[i].Kind != "shared" || other.Kind != "shared" || other.ID == places[i].ID || other.Copy == nil || other.Copy.Same {
				continue
			}
			for _, id := range places[i].Projects {
				if slices.Contains(other.Projects, id) {
					places[i].Clashes = append(places[i].Clashes, SkillClash{other.ID, other.Title, id})
				}
			}
		}
	}
	review.Places = places
	return review, nil
}

// Overrides says where agents choose between the skill in one of the places ids
// and a different skill of the same name. A project's own rules win, then shared
// subharnesses, then the primary harness.
func (r SkillReview) Overrides(ids []string) []string {
	notes := []string{}
	differs := func(p SkillPlace) bool { return p.Copy != nil && !p.Copy.Same && !slices.Contains(ids, p.ID) }
	for _, place := range r.Places {
		if place.Kind == "primary" || !slices.Contains(ids, place.ID) {
			continue
		}
		for _, other := range r.Places {
			if !differs(other) {
				continue
			}
			switch {
			case other.Kind == "primary":
				notes = append(notes, fmt.Sprintf("Where %s is on, agents now use this %s instead of the one in the primary harness.", place.Title, r.Skill.Name))
			case place.Kind == "project" && other.Kind == "shared" && slices.Contains(other.Projects, place.ID):
				notes = append(notes, fmt.Sprintf("In %s, agents now use this %s instead of the one in %s.", path.Base(place.ID), r.Skill.Name, other.Title))
			case place.Kind == "shared" && other.Kind == "project" && slices.Contains(place.Projects, other.ID) && slices.Contains(other.Projects, other.ID):
				notes = append(notes, fmt.Sprintf("%s has its own %s, so agents there keep using that one.", other.Title, r.Skill.Name))
			}
		}
	}
	return notes
}

// InstalledSkills lists the skills that came from a file, in every place.
func (l Library) InstalledSkills() ([]InstalledSkill, error) {
	installed := []InstalledSkill{}
	if catalog, err := l.Catalog(); err != nil || catalog.Primary == "" {
		return installed, err
	}
	places, err := l.skillPlaces("")
	if err != nil {
		return nil, err
	}
	for _, place := range places {
		for _, f := range place.files {
			if !isSkillSource(f.Path) {
				continue
			}
			if found := place.skill(path.Base(path.Dir(f.Path))); found != nil {
				found.Files = nil
				installed = append(installed, InstalledSkill{*found, place.ID, place.Title, place.Digest, place.Projects})
			}
		}
	}
	sort.SliceStable(installed, func(i, j int) bool { return installed[i].Name < installed[j].Name })
	return installed, nil
}

// AddSkill saves a reviewed skill in each target. It never replaces the person's
// own skill or edits unless replace is set; keep then leaves those places alone
// and saves the others.
func (l Library) AddSkill(pkg SkillPackage, targets []SkillTarget, replace, keep bool) (SkillChange, error) {
	change := SkillChange{Name: pkg.Name, Version: pkg.Version, Saved: []SavedSkill{}, Kept: []string{}, Warnings: []string{}}
	ids := []string{}
	for _, target := range targets {
		ids = append(ids, target.Place)
	}
	review, err := l.ReviewSkill(pkg, "", ids)
	if err != nil {
		return change, err
	}
	chosen, err := chosenPlaces(review.Places, targets)
	if err != nil {
		return change, err
	}
	files, err := pkg.stored()
	if err != nil {
		return change, err
	}
	saving := []SkillPlace{}
	for _, place := range chosen {
		if own := place.Copy; own != nil && !own.Same && !replace && (len(own.Edited) > 0 || own.Relation != "newer") {
			if !keep {
				return change, changed("%s has its own %s, which would be replaced", place.Title, pkg.Name)
			}
			change.Kept = append(change.Kept, place.ID)
			continue
		}
		saving = append(saving, place)
	}
	for _, place := range saving {
		for _, other := range place.Clashes {
			if !slices.ContainsFunc(saving, func(p SkillPlace) bool { return p.ID == other.Place }) {
				return change, clash(fmt.Sprintf("%s has a different %s, and %s uses both. Add it to both, or switch one off in %s", other.Title, pkg.Name, path.Base(other.Project), path.Base(other.Project)))
			}
		}
	}
	err = l.saveSkill(&change, saving, targets, files)
	return change, err
}

// RemoveSkill takes a skill that came from a file out of each target.
func (l Library) RemoveSkill(name string, targets []SkillTarget) (SkillChange, error) {
	change := SkillChange{Name: name, Saved: []SavedSkill{}, Kept: []string{}, Warnings: []string{}}
	places, err := l.skillPlaces("")
	if err != nil {
		return change, err
	}
	chosen, err := chosenPlaces(places, targets)
	if err != nil {
		return change, err
	}
	for _, place := range chosen {
		found := place.skill(name)
		if found == nil {
			return change, fmt.Errorf("%s has no skill called %s", place.Title, name)
		}
		if !found.FromFile {
			return change, fmt.Errorf("%s in %s was written in vbear and didn't come from a file, so change it there", name, place.Title)
		}
		change.Version = found.Version
	}
	err = l.saveSkill(&change, chosen, targets, nil)
	return change, err
}

// chosenPlaces matches targets with the places as they are now. It refuses a
// place that changed since the person saw it.
func chosenPlaces(places []SkillPlace, targets []SkillTarget) ([]SkillPlace, error) {
	chosen := []SkillPlace{}
	for _, target := range targets {
		i := slices.IndexFunc(places, func(p SkillPlace) bool { return p.ID == target.Place })
		if i < 0 {
			return nil, changed("%s is not there anymore", SkillTargetName(target.Place))
		}
		place := places[i]
		if place.Problem != "" {
			return nil, errors.New(place.Problem)
		}
		if place.Digest != target.Digest {
			return nil, changed("%s changed since you opened it", place.Title)
		}
		if place.Kind == "shared" {
			for _, id := range place.Projects {
				if !slices.Contains(target.Projects, id) {
					return nil, changed("%s is now also on in %s", place.Title, path.Base(id))
				}
			}
		}
		if slices.ContainsFunc(chosen, func(p SkillPlace) bool { return p.ID == place.ID }) {
			return nil, fmt.Errorf("%s is named twice", SkillTargetName(place.ID))
		}
		chosen = append(chosen, place)
	}
	if len(chosen) == 0 {
		return nil, errors.New("choose at least one place")
	}
	if len(chosen) > 1 && slices.ContainsFunc(chosen, func(p SkillPlace) bool { return p.Kind == "primary" }) {
		return nil, errors.New("the primary harness already reaches every project, so it can't be combined with other places")
	}
	return chosen, nil
}

// saveSkill gives each place a new version with the skill's files replaced by
// next. It checks every place before it changes the first one.
func (l Library) saveSkill(change *SkillChange, places []SkillPlace, targets []SkillTarget, next []File) error {
	seen := map[string][]string{}
	for _, target := range targets {
		seen[target.Place] = target.Projects
	}
	shared, reach, saved, own := []sharedChange{}, Reach{}, []SavedSkill{}, []Extension{}
	for _, place := range places {
		files := slices.DeleteFunc(slices.Clone(place.files), func(f File) bool { return strings.HasPrefix(f.Path, "skills/"+change.Name+"/") })
		files = append(files, next...)
		if skillDigest(files) == skillDigest(place.files) {
			continue // This place already has it.
		}
		record := SavedSkill{Place: place.ID, Title: place.Title, Projects: place.Projects, Removed: next == nil, Before: place.Digest}
		if place.Kind == "primary" {
			return l.savePrimarySkill(change, record, files)
		}
		reach.Also = append(reach.Also, seen[place.ID]...)
		name := strings.TrimPrefix(place.ID, SharedTarget)
		var err error
		if record.Version, err = l.nextStoredVersion(name); err != nil {
			return err
		}
		if place.Kind == "shared" {
			shared = append(shared, sharedChange{Shared{name, record.Version, files}, place.Digest})
		} else {
			extension := Extension{name, record.Version, files}
			// Without files there are no rules left to keep a version of.
			if len(files) > 0 {
				if _, err = extension.Digest(); err != nil {
					return err
				}
			}
			own = append(own, extension)
		}
		saved = append(saved, record)
	}
	if err := l.checkSharedChanges(shared, reach); err != nil {
		return err
	}
	// A project's own rules live in another file than the shared subharnesses,
	// so these are two writes. Adding again finishes an interrupted one.
	done := func(id, digest string) {
		i := slices.IndexFunc(saved, func(s SavedSkill) bool { return s.Place == id })
		saved[i].After = digest
		change.Saved = append(change.Saved, saved[i])
	}
	partly := func(err error) error {
		if len(change.Saved) == 0 {
			return err
		}
		names := []string{}
		for _, s := range change.Saved {
			names = append(names, s.Title)
		}
		return fmt.Errorf("%w. Only %s changed; do it again to finish", err, strings.Join(names, " and "))
	}
	for _, extension := range own {
		i := slices.IndexFunc(saved, func(s SavedSkill) bool { return s.Place == extension.Repository })
		digest, err := "", error(nil)
		if len(extension.Files) > 0 {
			digest, err = l.SaveExtension(extension, saved[i].Before)
		} else {
			var gone DeletedSubharness
			gone, err = l.deleteProjectRules(extension.Repository, saved[i].Before, Reach{Here: extension.Repository})
			saved[i].off = len(gone.Projects) == 0
		}
		if err = change.note(err); err != nil {
			return partly(err)
		}
		done(extension.Repository, digest)
	}
	if len(shared) > 0 {
		digests, err := l.saveSharedTogether(shared, reach)
		if err != nil {
			return partly(err)
		}
		for _, s := range shared {
			done(SharedTarget+s.bundle.Name, digests[s.bundle.Name])
		}
	}
	return nil
}

func (l Library) savePrimarySkill(change *SkillChange, record SavedSkill, files []File) error {
	catalog, err := l.Catalog()
	if err != nil {
		return err
	}
	if catalog.Primary != record.Before {
		return ErrConflict
	}
	release, err := l.Read(record.Before)
	if err != nil {
		return err
	}
	used := []string{}
	for _, r := range catalog.Releases {
		used = append(used, r.Version)
	}
	record.current = catalog.Current
	record.Version = NextVersion(time.Now(), used)
	record.After, err = l.publishPrimary(catalog.Current, record.Before, Release{Name: release.Name, Version: record.Version, Source: "Edited in vbear from " + record.Before, Files: files})
	if err = change.note(err); err != nil {
		return err
	}
	change.Saved = append(change.Saved, record)
	return nil
}

// note keeps a failed refresh of an agent as a warning, because the change
// itself was saved.
func (change *SkillChange) note(err error) error {
	if !errors.Is(err, ErrAgentRefresh) {
		return err
	}
	warning := "Saved, but an agent didn't refresh. Run vbear init to try again. " + err.Error()
	if !slices.Contains(change.Warnings, warning) {
		change.Warnings = append(change.Warnings, warning)
	}
	return nil
}

// changedError is ErrConflict in words that say what changed.
type changedError string

func (e changedError) Error() string        { return string(e) }
func (e changedError) Is(target error) bool { return target == ErrConflict }

func changed(format string, args ...any) error { return changedError(fmt.Sprintf(format, args...)) }

// UndoSkill returns every place to the version it had before the change. It does
// nothing when one of them changed again since.
func (l Library) UndoSkill(change SkillChange) (SkillChange, error) {
	undone := SkillChange{Name: change.Name, Version: change.Version, Saved: []SavedSkill{}, Kept: []string{}, Warnings: []string{}}
	ids := []string{}
	for _, s := range change.Saved {
		ids = append(ids, s.Place)
	}
	places, err := l.skillPlaces("", ids...)
	if err != nil {
		return undone, err
	}
	shared, others := []SavedSkill{}, []SavedSkill{}
	for _, s := range change.Saved {
		i := slices.IndexFunc(places, func(p SkillPlace) bool { return p.ID == s.Place })
		if i < 0 || places[i].Digest != s.After {
			return undone, changed("%s changed since, so undoing this would lose that change", s.Title)
		}
		if strings.HasPrefix(s.Place, SharedTarget) {
			shared = append(shared, s)
		} else {
			others = append(others, s)
		}
	}
	if len(shared) > 0 {
		if err := l.undoShared(shared); err != nil {
			return undone, err
		}
	}
	for _, s := range others {
		if err := undone.note(l.writeCatalog(func(c *Catalog) error { return l.undoInCatalog(c, s) })); err != nil {
			return undone, err
		}
		if s.off {
			if err := l.writeShared(func(x *sharedIndex) error { x.switchProject(s.Place, true); return nil }); err != nil {
				return undone, err
			}
		}
	}
	for _, s := range change.Saved {
		s.Before, s.After, s.Removed = s.After, s.Before, !s.Removed
		undone.Saved = append(undone.Saved, s)
	}
	return undone, nil
}

func (l Library) undoShared(saved []SavedSkill) error {
	return l.writeShared(func(x *sharedIndex) error {
		bundles := []Shared{}
		for _, s := range saved {
			name := strings.TrimPrefix(s.Place, SharedTarget)
			if current, ok := x.find(name); !ok || current.Digest != s.After {
				return ErrConflict
			}
			bundle, err := l.ReadShared(name, s.Before)
			if err != nil {
				return err
			}
			bundles = append(bundles, bundle)
		}
		if err := l.checkUsers(*x, bundles...); err != nil {
			return err
		}
		for i, bundle := range bundles {
			x.remove(bundle.Name)
			x.Extensions = append(x.Extensions, SharedRef{Name: bundle.Name, Version: bundle.Version, Digest: saved[i].Before})
		}
		return nil
	})
}

func (l Library) undoInCatalog(c *Catalog, s SavedSkill) error {
	if s.Place == PrimaryTarget {
		if c.Primary != s.After {
			return ErrConflict
		}
		if _, err := l.Read(s.Before); err != nil {
			return err
		}
		c.Primary = s.Before
		if c.Current == s.After {
			c.Current = s.current
		}
		return nil
	}
	if ref, _ := c.FindExtension(s.Place); ref.Digest != s.After {
		return ErrConflict
	}
	c.Extensions = slices.DeleteFunc(c.Extensions, func(ref ExtensionRef) bool { return ref.Repository == s.Place })
	if s.Before == "" {
		return nil
	}
	before, err := l.ReadExtension(s.Place, s.Before)
	if err != nil {
		return err
	}
	c.Extensions = append(c.Extensions, ExtensionRef{Repository: s.Place, Digest: s.Before, Version: before.Version})
	sort.Slice(c.Extensions, func(i, j int) bool { return c.Extensions[i].Repository < c.Extensions[j].Repository })
	return nil
}

// InstalledSkill returns a skill as one place has it now, ready to go to another
// place. It keeps what vbear remembers about the file, so edits stay known.
func (l Library) InstalledSkill(name, id string) (SkillPackage, error) {
	places, err := l.skillPlaces("", id)
	if err != nil {
		return SkillPackage{}, err
	}
	i := slices.IndexFunc(places, func(p SkillPlace) bool { return p.ID == id })
	if i < 0 {
		return SkillPackage{}, changed("%s is not there anymore", SkillTargetName(id))
	}
	files, record := skillFiles(places[i].files, name)
	if record == nil {
		return SkillPackage{}, fmt.Errorf("%s has no skill called %s that came from a file", places[i].Title, name)
	}
	pkg, err := newSkillPackage(files, name)
	if err != nil {
		return pkg, err
	}
	pkg.Name, pkg.Source, pkg.Version, pkg.record = name, record.Source, record.Version, *record
	return pkg, nil
}

// MoveSkill adds a skill to the places in add before it takes it out of the
// places in remove, so an interrupted move never loses it.
func (l Library) MoveSkill(pkg SkillPackage, add, remove []SkillTarget, replace bool) (SkillChange, error) {
	change := SkillChange{Name: pkg.Name, Version: pkg.Version, Saved: []SavedSkill{}, Kept: []string{}, Warnings: []string{}}
	var err error
	if len(add) > 0 {
		if change, err = l.AddSkill(pkg, add, replace, false); err != nil {
			return change, err
		}
	}
	for _, targets := range splitPrimary(remove) {
		removed, err := l.RemoveSkill(pkg.Name, targets)
		change.Saved = append(change.Saved, removed.Saved...)
		change.Warnings = append(change.Warnings, removed.Warnings...)
		if err != nil && len(change.Saved) == 0 {
			return change, err
		} else if err != nil {
			change.Warnings = append(change.Warnings, "Not everything was removed: "+err.Error())
		}
	}
	return change, nil
}

// splitPrimary keeps the primary harness apart, because it is saved on its own.
func splitPrimary(targets []SkillTarget) [][]SkillTarget {
	primary, others, groups := []SkillTarget{}, []SkillTarget{}, [][]SkillTarget{}
	for _, target := range targets {
		if target.Place == PrimaryTarget {
			primary = append(primary, target)
		} else {
			others = append(others, target)
		}
	}
	for _, group := range [][]SkillTarget{primary, others} {
		if len(group) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

// ExportSkill packs a skill for other people. Without a place, every copy of it
// has to be the same.
func (l Library) ExportSkill(name, from string) ([]byte, error) {
	places, err := l.skillPlaces("")
	if err != nil {
		return nil, err
	}
	var files []File
	titles, digest := []string{}, ""
	for _, place := range places {
		found := place.skill(name)
		if found == nil || from != "" && from != place.ID {
			continue
		}
		if now := skillDigest(found.Files); digest != "" && digest != now {
			return nil, fmt.Errorf("the copies of %s in %s and %s differ; choose one with --from", name, strings.Join(titles, ", "), SkillTargetName(place.ID))
		} else if digest == "" {
			files, digest = found.Files, now
		}
		titles = append(titles, SkillTargetName(place.ID))
	}
	if files == nil {
		return nil, fmt.Errorf("there is no skill called %s; vbear harness subharness list shows where skills can be", name)
	}
	if links := outsideLinks(files); len(links) > 0 {
		return nil, fmt.Errorf("%s has links to files that other people won't have:\n  %s", name, strings.Join(links, "\n  "))
	}
	data, err := packSkill(name, files)
	if err != nil {
		return nil, err
	}
	if _, err := ReadSkillFile(name+".zip", data); err != nil {
		return nil, fmt.Errorf("vbear couldn't add this file again: %w", err)
	}
	return data, nil
}
