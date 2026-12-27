// Shared extensions are reusable bundles of rules, skills, documents and tools
// that any repository can switch on. Bundles and switches live in the private
// library, in their own index: older vbear binaries rewrite catalog.json and
// would drop fields they do not know. Switches are keyed like repository
// extensions, so every clone and worktree of a repository shares them.
package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/griffinclark/vbear/internal/config"
)

// ProjectExtension names a repository's own extension in switches.
const ProjectExtension = "project"

// GeneralHarness names the personal release that applies to every project.
const GeneralHarness = "general"

const sharedMetadata = "extension.json"

var sharedName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var sharedTop = map[string]bool{"skills": true, "documents": true, "tools": true}

// Shared is an immutable shared extension bundle.
type Shared struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Files   []File `json:"files"`
}

// SharedInfo is a bundle's extension.json. Brief reaches agents at session
// start, so it holds the few rules that must apply even before rules.md is read.
type SharedInfo struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Brief       string `json:"brief,omitempty"`
	// Suggest lists groups of file patterns. The extension is suggested for a
	// checkout that has a match for every group.
	Suggest [][]string `json:"suggest,omitempty"`
}

// SharedRef identifies the current version of a shared extension.
type SharedRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Digest  string `json:"digest"`
}

// ActiveExtension is a shared extension that applies to a selection.
type ActiveExtension struct {
	SharedRef
	SharedInfo
	files []File
}

func (e ActiveExtension) source() string    { return "extension:" + e.Name }
func (e ActiveExtension) directory() string { return "extensions/" + e.Name + "/" }

// rules returns the path and content of the extension's rules, if it has any.
func (e ActiveExtension) rules() (string, string) {
	for _, f := range e.files {
		if f.Path == "rules.md" {
			return e.directory() + f.Path, f.Content
		}
	}
	return "", ""
}

type projectSwitches struct {
	On         []string `json:"on,omitempty"`
	ProjectOff bool     `json:"project_off,omitempty"`
}

type sharedIndex struct {
	Extensions []SharedRef                `json:"extensions"`
	Projects   map[string]projectSwitches `json:"projects"`
	Deleted    []DeletedSubharness        `json:"deleted,omitempty"`
}

// deleted finds the record of a deleted subharness.
func (x sharedIndex) deleted(name string) (DeletedSubharness, bool) {
	for _, d := range x.Deleted {
		if d.Name == name {
			return d, true
		}
	}
	return DeletedSubharness{}, false
}

// projectsUsing lists the repositories that have a shared extension on.
func (x sharedIndex) projectsUsing(name string) []string {
	users := []string{}
	for id, project := range x.Projects {
		if slices.Contains(project.On, name) {
			users = append(users, id)
		}
	}
	sort.Strings(users)
	return users
}

func (x sharedIndex) find(name string) (SharedRef, bool) {
	for _, ref := range x.Extensions {
		if ref.Name == name {
			return ref, true
		}
	}
	return SharedRef{}, false
}

// Info parses and validates the bundle's metadata.
func (s Shared) Info() (SharedInfo, error) {
	var info SharedInfo
	for _, f := range s.Files {
		if f.Path != sharedMetadata {
			continue
		}
		if err := readJSON(strings.NewReader(f.Content), &info); err != nil {
			return info, fmt.Errorf("invalid %s: %w", sharedMetadata, err)
		}
		for _, field := range []struct {
			name, value string
			limit       int
			required    bool
		}{{"title", info.Title, 80, true}, {"description", info.Description, 200, true}, {"brief", info.Brief, 600, false}} {
			if (field.required && strings.TrimSpace(field.value) == "") || len(field.value) > field.limit || strings.ContainsAny(field.value, "\x00\r\n") {
				return info, fmt.Errorf("%s needs a single-line %s of at most %d bytes", sharedMetadata, field.name, field.limit)
			}
		}
		for _, group := range info.Suggest {
			if len(group) == 0 {
				return info, fmt.Errorf("%s has an empty suggest group", sharedMetadata)
			}
			for _, pattern := range group {
				if _, err := path.Match(pattern, ""); err != nil || !fs.ValidPath(pattern) {
					return info, fmt.Errorf("invalid suggest pattern %q", pattern)
				}
			}
		}
		return info, nil
	}
	return info, fmt.Errorf("a shared extension needs %s", sharedMetadata)
}

// Digest validates the bundle and returns its identity.
func (s Shared) Digest() (string, error) {
	if !sharedName.MatchString(s.Name) || s.Name == ProjectExtension || s.Name == GeneralHarness {
		return "", fmt.Errorf("invalid shared extension name %q; use lowercase letters, digits and dashes", s.Name)
	}
	if _, err := s.Info(); err != nil {
		return "", err
	}
	if len(s.Files) < 2 {
		return "", errors.New("a shared extension needs rules.md, a skill, a document or a tool")
	}
	return bundleDigest("vbear-shared-extension-1", s.Name, s.Version, s.Files, func(p string) error {
		if p == sharedMetadata || p == "rules.md" {
			return nil
		}
		if err := validateBundlePath(p); err != nil {
			return err
		}
		if !sharedTop[strings.SplitN(p, "/", 2)[0]] || !strings.Contains(p, "/") {
			return fmt.Errorf("shared extension path %q must be %s, rules.md or below skills/, documents/ or tools/", p, sharedMetadata)
		}
		return nil
	})
}

func (l Library) sharedDir() string { return filepath.Join(l.Dir, "shared") }

func (l Library) sharedFile(name, digest string) string {
	return filepath.Join(l.sharedDir(), name, digest+".json")
}

func (l Library) sharedIndex() (sharedIndex, error) {
	x := sharedIndex{Extensions: []SharedRef{}, Projects: map[string]projectSwitches{}}
	data, err := config.ReadPinnedRegularFile(filepath.Join(l.sharedDir(), "index.json"), MaxBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return x, nil
	}
	if err != nil {
		return x, err
	}
	if err = json.Unmarshal(data, &x); err != nil {
		return x, fmt.Errorf("invalid shared extension index: %w", err)
	}
	if x.Projects == nil {
		x.Projects = map[string]projectSwitches{}
	}
	return x, nil
}

func (l Library) writeShared(change func(*sharedIndex) error) error {
	if err := os.MkdirAll(l.sharedDir(), 0700); err != nil {
		return err
	}
	// Several chats may change their projects at once, so wait for a turn.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := config.AcquireLockContext(ctx, filepath.Join(l.sharedDir(), "index.lock"), 0)
	if err != nil {
		return err
	}
	defer lock.Release()
	x, err := l.sharedIndex()
	if err != nil {
		return err
	}
	if err = change(&x); err != nil {
		return err
	}
	sort.Slice(x.Extensions, func(i, j int) bool { return x.Extensions[i].Name < x.Extensions[j].Name })
	data, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		return err
	}
	return config.AtomicWrite(filepath.Join(l.sharedDir(), "index.json"), data, 0600)
}

// SharedFromDirectory reads a directory tree as a shared extension bundle.
func SharedFromDirectory(name, version, dir string) (Shared, error) {
	files, err := readBundleDirectory(dir)
	s := Shared{Name: name, Version: version, Files: files}
	if err == nil {
		_, err = s.Digest()
	}
	return s, err
}

// WriteSharedDirectory writes the bundle's files below an empty or new directory.
func WriteSharedDirectory(s Shared, dir string) error { return writeBundleDirectory(s.Files, dir) }

// SharedExtensions lists the current version of every shared extension.
func (l Library) SharedExtensions() ([]SharedRef, error) {
	x, err := l.sharedIndex()
	return x.Extensions, err
}

// SaveShared stores an immutable version and makes it current for every project
// that has the extension on. A nonempty base must equal the current digest, and
// reach must cover those projects.
func (l Library) SaveShared(s Shared, base string, reach Reach) (string, error) {
	digest, err := s.Digest()
	if err != nil {
		return "", err
	}
	sort.Slice(s.Files, func(i, j int) bool { return s.Files[i].Path < s.Files[j].Path })
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "", err
	}
	err = l.writeShared(func(x *sharedIndex) error {
		current, ok := x.find(s.Name)
		if base != "" && (!ok || current.Digest != base) {
			return ErrConflict
		}
		if base == "" && ok && current.Digest != digest {
			return fmt.Errorf("%w: %s is already at %s; pass --base", ErrConflict, s.Name, current.Digest)
		}
		users := x.projectsUsing(s.Name)
		if err := reach.Check(s.Name, users...); err != nil {
			return err
		}
		if err := l.checkUsers(*x, s, users); err != nil {
			return err
		}
		file := l.sharedFile(s.Name, digest)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		if err := writeVersion(file, data); err != nil {
			return err
		}
		x.remove(s.Name)
		x.Extensions = append(x.Extensions, SharedRef{Name: s.Name, Version: s.Version, Digest: digest})
		return nil
	})
	return digest, err
}

// ReadShared loads and verifies a stored shared extension.
func (l Library) ReadShared(name, digest string) (Shared, error) {
	var s Shared
	if !sharedName.MatchString(name) || !digestPattern.MatchString(digest) {
		return s, errors.New("invalid shared extension reference")
	}
	data, err := config.ReadPinnedRegularFile(l.sharedFile(name, digest), 6*MaxBytes)
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if got, err := s.Digest(); err != nil || got != digest || s.Name != name {
		return Shared{}, fmt.Errorf("shared extension %s failed verification", name)
	}
	return s, nil
}

// checkUsers refuses a version that clashes with what a project already has on.
func (l Library) checkUsers(x sharedIndex, s Shared, users []string) error {
	for _, id := range users {
		others, err := l.readActive(x, without(x.Projects[id].On, s.Name))
		if err != nil {
			return err
		}
		if err := checkClashes(append(others, ActiveExtension{SharedRef: SharedRef{Name: s.Name}, files: s.Files})); err != nil {
			return fmt.Errorf("in %s: %w", id, err)
		}
	}
	return nil
}

func (x *sharedIndex) remove(name string) {
	for i, ref := range x.Extensions {
		if ref.Name == name {
			x.Extensions = append(x.Extensions[:i:i], x.Extensions[i+1:]...)
			return
		}
	}
}

func (x sharedIndex) unknown(name string) error {
	names := []string{}
	for _, ref := range x.Extensions {
		names = append(names, ref.Name)
	}
	return fmt.Errorf("unknown shared extension %q; available: %s", name, strings.Join(names, ", "))
}

// SwitchExtensions turns extensions on and off for one repository in a single
// step. The name "project" stands for the repository's own extension.
func (l Library) SwitchExtensions(id string, on, off []string) error {
	if !ValidRepositoryID(id) {
		return fmt.Errorf("invalid repository identity %q", id)
	}
	return l.writeShared(func(x *sharedIndex) error {
		project := x.Projects[id]
		for _, name := range append(append([]string{}, on...), off...) {
			if slices.Contains(on, name) && slices.Contains(off, name) {
				return fmt.Errorf("%s is listed as both on and off", name)
			}
			if name == ProjectExtension {
				catalog, err := l.Catalog()
				if err != nil {
					return err
				}
				if _, ok := catalog.FindExtension(id); !ok {
					return fmt.Errorf("%s has no project rules yet", id)
				}
				project.ProjectOff = slices.Contains(off, name)
				continue
			}
			if _, ok := x.find(name); !ok {
				return x.unknown(name)
			}
			project.On = without(project.On, name)
			if slices.Contains(on, name) {
				project.On = append(project.On, name)
			}
		}
		sort.Strings(project.On)
		// Switching off can't clash, and must work when a subharness is damaged.
		if len(on) > 0 {
			active, err := l.readActive(*x, project.On)
			if err != nil {
				return err
			}
			if err := checkClashes(active); err != nil {
				return err
			}
		}
		// An entry with nothing on still says that this project was set up.
		x.Projects[id] = project
		return nil
	})
}

func (l Library) readActive(x sharedIndex, names []string) ([]ActiveExtension, error) {
	active := []ActiveExtension{}
	for _, name := range names {
		ref, ok := x.find(name)
		if !ok {
			return nil, x.unknown(name)
		}
		s, err := l.ReadShared(name, ref.Digest)
		if err != nil {
			return nil, damaged(name, err)
		}
		info, err := s.Info()
		if err != nil {
			return nil, damaged(name, err)
		}
		active = append(active, ActiveExtension{ref, info, s.Files})
	}
	return active, nil
}

// checkClashes refuses two shared extensions that supply the same skill or
// tool, because neither has a reason to win.
func checkClashes(active []ActiveExtension) error {
	owner := map[string]string{}
	for _, ext := range active {
		for _, f := range ext.files {
			parts := strings.SplitN(f.Path, "/", 3)
			if len(parts) < 2 || parts[0] == "documents" {
				continue
			}
			key := strings.ToLower(parts[0] + "/" + parts[1])
			if other, ok := owner[key]; ok && other != ext.Name {
				return fmt.Errorf("%s and %s both supply %s; switch one off", other, ext.Name, key)
			}
			owner[key] = ext.Name
		}
	}
	return nil
}

// ResolveRepository returns the identity whose extensions apply to the checkout
// containing dir. That is origin, unless only the upstream remote has any: in a
// fork, origin is the fork and upstream is the project the rules were set for.
// A project keeps its entry when its last rule goes, so that repeating a command
// in a fork never moves on to the upstream project.
func (l Library) ResolveRepository(dir string) (string, error) {
	catalog, err := l.Catalog()
	if err != nil {
		return "", err
	}
	x, err := l.sharedIndex()
	if err != nil {
		return "", err
	}
	return resolveRepository(CheckoutRoot(dir), catalog, x)
}

// resolveRepository fails only when the checkout has no usable remote.
func resolveRepository(root string, catalog Catalog, x sharedIndex) (string, error) {
	origin, originErr := remoteID(root, "origin")
	upstream, upstreamErr := remoteID(root, "upstream")
	configured := func(id string) bool {
		_, own := catalog.FindExtension(id)
		_, switched := x.Projects[id]
		return own || switched
	}
	if originErr == nil && configured(origin) {
		return origin, nil
	}
	if upstreamErr == nil && configured(upstream) {
		return upstream, nil
	}
	return origin, originErr
}

// ProjectExtensionState is one row of a project's extension list.
type ProjectExtensionState struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Scope       string `json:"scope"`
	Version     string `json:"version"`
	On          bool   `json:"on"`
	Suggested   bool   `json:"suggested"`
}

// ProjectConfig lists every extension a project can use and what is on.
type ProjectConfig struct {
	Repository string                  `json:"repository"`
	Checkout   string                  `json:"checkout,omitempty"`
	Extensions []ProjectExtensionState `json:"extensions"`
}

// ProjectConfig reads the extension list for a project, named by a directory in
// a checkout or by its repository identity. Only a checkout gets suggestions.
func (l Library) ProjectConfig(project string) (ProjectConfig, error) {
	c := ProjectConfig{Repository: project, Extensions: []ProjectExtensionState{}}
	if !ValidRepositoryID(project) {
		id, err := l.ResolveRepository(project)
		if err != nil {
			return c, err
		}
		c.Repository, c.Checkout = id, CheckoutRoot(project)
	}
	return l.projectConfig(c)
}

func (l Library) projectConfig(c ProjectConfig) (ProjectConfig, error) {
	id := c.Repository
	x, err := l.sharedIndex()
	if err != nil {
		return c, err
	}
	project := x.Projects[id]
	for _, ref := range x.Extensions {
		info := l.describe(ref)
		c.Extensions = append(c.Extensions, ProjectExtensionState{Name: ref.Name, Title: info.Title, Description: info.Description,
			Scope: "shared", Version: ref.Version, On: slices.Contains(project.On, ref.Name), Suggested: suggested(c.Checkout, info.Suggest)})
	}
	catalog, err := l.Catalog()
	if err != nil {
		return c, err
	}
	if ref, ok := catalog.FindExtension(id); ok {
		c.Extensions = append(c.Extensions, ProjectExtensionState{Name: ProjectExtension, Title: projectTitle(id),
			Description: projectDescription, Scope: "project", Version: ref.Version, On: !project.ProjectOff})
	}
	return c, nil
}

func suggested(root string, groups [][]string) bool {
	if root == "" {
		return false
	}
	tree := os.DirFS(root)
	for _, group := range groups {
		found := false
		for _, pattern := range group {
			if names, err := fs.Glob(tree, pattern); err == nil && len(names) > 0 {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return len(groups) > 0
}

func without(list []string, value string) []string {
	out := []string{}
	for _, item := range list {
		if item != value {
			out = append(out, item)
		}
	}
	return out
}
