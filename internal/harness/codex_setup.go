package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
)

const nativeStart = "<!-- vbear:personal-codex -->"
const nativeEnd = "<!-- /vbear:personal-codex -->"

// Stored privately per (local library, Codex profile). A record is written
// before the first host mutation, so an interrupted setup can resume or undo.
type nativeSetup struct {
	AppliedCatalog string           `json:"applied_catalog,omitempty"`
	Home           string           `json:"home"`
	File           string           `json:"file"`
	HadSkillConfig bool             `json:"had_skill_config,omitempty"`
	OriginalLink   string           `json:"original_link"`
	Owned          map[string]*bool `json:"owned_settings"`
	Router         string           `json:"router"`
	PreviousRouter string           `json:"previous_router,omitempty"`
	Link           string           `json:"link"`
}

func codexHome() (string, error) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(user, ".codex")
	}
	return filepath.Abs(home)
}

func (l Library) nativeRecord(home string) string {
	return filepath.Join(l.Dir, "codex-setup-"+checksum([]byte(home))+".json")
}

func (l Library) CodexSetup(undo bool) error {
	lock, err := config.AcquireLock(filepath.Join(l.Dir, "catalog.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	c, err := l.Catalog()
	if err != nil {
		return err
	}
	return l.updateNative(c, undo, false, nil)
}

type registeredSources struct {
	roots  []string
	legacy map[string]bool
}

// checkoutPresent reports whether an enrolled path still holds a checkout. A
// checkout can move, sit on a disconnected volume, or leave its old folder
// behind to group other repositories. Callers skip it and keep the enrollment,
// because it can return. A path with damaged Git metadata still reports errors.
func checkoutPresent(path string) (bool, error) {
	_, err := os.Lstat(filepath.Join(path, ".git"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// registeredSources lists the projects that Codex should use the harness in.
// Choosing another primary must leave each project usable, so it fails when
// c.Primary breaks a project that works with previous. A project with its own
// problem reports it there and doesn't stop the others.
func (l Library) registeredSources(c Catalog, previous string) (*registeredSources, error) {
	sources := &registeredSources{legacy: map[string]bool{}}
	for _, row := range c.Repositories {
		if row.Mode != PersonalMode {
			continue
		}
		if present, err := checkoutPresent(row.Path); err != nil {
			return nil, err
		} else if !present {
			continue
		}
		repo, err := openRepo(row.Path)
		if err != nil {
			return nil, fmt.Errorf("read enrolled repository %s: %w", row.Path, err)
		}
		view, err := l.resolve(repo, c.Primary)
		breaks := false
		if err != nil && previous != "" && previous != c.Primary {
			_, before := l.resolve(repo, previous)
			breaks = before == nil
		}
		repo.lock.Release()
		if breaks {
			return nil, fmt.Errorf("this change does not fit your project %s: %w", row.Path, err)
		}
		sources.roots = append(sources.roots, repo.root)
		for _, p := range view.Legacy {
			resolved, err := filepath.EvalSymlinks(p)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			relative, err := filepath.Rel(filepath.Join(repo.root, harnessDir, "skills"), resolved)
			if err != nil || !safeRelative(filepath.ToSlash(relative)) || filepath.Base(relative) != "SKILL.md" {
				return nil, fmt.Errorf("legacy skill resolves outside its owned directory: %s", p)
			}
			sources.legacy[resolved] = true
		}
	}
	sort.Strings(sources.roots)
	return sources, nil
}

func nativeCatalogKey(c Catalog) (string, error) {
	var available []Repository
	for _, row := range c.Repositories {
		if row.Mode != PersonalMode {
			continue
		}
		if present, err := checkoutPresent(row.Path); err != nil {
			return "", err
		} else if !present {
			continue
		}
		available = append(available, row)
	}
	sort.Slice(available, func(i, j int) bool { return available[i].Path < available[j].Path })
	raw, _ := json.Marshal(struct {
		Primary      string
		Repositories []Repository
	}{c.Primary, available})
	return checksum(raw), nil
}

// projectContextRequest reaches agents that start without vbear's startup
// context, which names the project's subharnesses and their skills.
const projectContextRequest = "Unless this chat already has a vbear startup context, run `vbear harness context` in the project before your first action there and follow it. It lists the project's own rules and the subharnesses that are on, with the skills they add. Read what it names with `vbear harness context --read PATH`, or with the vbear read_document and read_skill tools when they are available."

func (l Library) updateNative(c Catalog, undo, onlyEnrolled bool, sources *registeredSources) error {
	home, err := codexHome()
	if err != nil {
		return err
	}
	statePath := l.nativeRecord(home)
	raw, err := readOptional(statePath, 4<<20)
	if err != nil {
		return err
	}
	if raw == nil && (undo || onlyEnrolled) {
		return nil
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		return err
	}
	catalogKey := ""
	if !undo {
		catalogKey, err = nativeCatalogKey(c)
		if err != nil {
			return err
		}
	}
	state := nativeSetup{Home: home, File: "AGENTS.md", Owned: map[string]*bool{}}
	link := filepath.Join(home, "skills", "vbear-primary")
	if raw != nil {
		if err := json.Unmarshal(raw, &state); err != nil {
			return err
		}
		if state.Home != home || (state.File != "AGENTS.md" && state.File != "AGENTS.override.md") || state.Owned == nil {
			return errors.New("invalid native Codex setup receipt")
		}
		if onlyEnrolled && state.AppliedCatalog == catalogKey {
			return nil
		}
	} else {
		if b, err := os.ReadFile(filepath.Join(home, "AGENTS.override.md")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		} else if len(bytes.TrimSpace(b)) != 0 {
			state.File = "AGENTS.override.md"
		}
		value, err := os.Readlink(link)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("preserve existing Codex skill entry %s: %w", link, err)
		}
		state.OriginalLink = value
	}
	lock, err := config.AcquireLock(filepath.Join(real, ".vbear-personal-setup.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	if !undo {
		current, err := os.Readlink(link)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("preserve existing Codex skill entry %s: %w", link, err)
		}
		if err == nil && l.projectedCodexDigest(current) == "" {
			return fmt.Errorf("preserve unmanaged Codex skill link %s", link)
		}
	}
	want := map[string]bool{}
	router, projection := "", ""
	if !undo {
		if sources == nil {
			sources, err = l.registeredSources(c, "")
			if err != nil {
				return err
			}
		}
		want = sources.legacy
		release, err := l.Read(c.Primary)
		if err != nil {
			return err
		}
		projection, err = l.materializePrimary(c.Primary, release)
		if err != nil {
			return err
		}
		if _, err := primarySkills(release); err != nil {
			return err
		}
		if len(sources.roots) > 0 {
			registered, _ := json.Marshal(sources.roots)
			router = fmt.Sprintf("\n%s\nFor direct Codex sessions, the following registered Git checkout roots use the user's personal vbear harness, %q version %q: %s. When asked which vbear harness is active in one of them, give that name and version. Apply this rule within those checkouts and in a grouping directory whose .agents/skills link resolves to one of their .agents/skills directories. In that scope, read the primary instructions at %q and resolve the portable skills, tools and guidance from that edition. Use the working repository for project.md, project.json, project instructions, repository additions and local work records. An older installed .agent-harness provides its checkout adapter while the selected primary supplies portable guidance. %s\n%s\n", nativeStart, release.Name, release.Version, registered, filepath.Join(projection, "files", "AGENTS.md"), projectContextRequest, nativeEnd)
		}
	}
	// Dotfile managers link the folder or this file. Edit the real file.
	agents := filepath.Join(real, state.File)
	if target, err := filepath.EvalSymlinks(agents); err == nil {
		agents = target
	}
	current, err := readOptional(agents, 2<<20)
	if err != nil {
		return err
	}
	info, err := os.Lstat(agents)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	mode := fs.FileMode(0600)
	if info != nil {
		if !info.Mode().IsRegular() {
			return errors.New("expected regular Codex instructions")
		}
		mode = info.Mode().Perm()
	}
	if router != "" && bytes.Contains(current, []byte("<!-- vbear:codex-plugin-startup -->")) {
		route := fmt.Sprintf("The registered primary digest is %s. Apply the startup guidance when it identifies this release. If startup supplies no guidance or reports another digest, read the registered primary instructions at", c.Primary)
		router = strings.Replace(router, "In that scope, read the primary instructions at", route, 1)
	}
	if bytes.Contains(current, []byte("\r\n")) {
		router = strings.ReplaceAll(router, "\n", "\r\n")
	}
	old := ""
	if bytes.Contains(current, []byte(nativeStart)) || bytes.Contains(current, []byte(nativeEnd)) {
		if bytes.Count(current, []byte(nativeStart)) != 1 || bytes.Count(current, []byte(nativeEnd)) != 1 {
			return errors.New("native Codex instruction markers were edited")
		}
		for _, known := range []string{state.Router, state.PreviousRouter} {
			if known != "" && bytes.Contains(current, []byte(known)) {
				old = known
				break
			}
		}
		if old == "" {
			return errors.New("native Codex instruction block was edited; preserve it and reconcile before refreshing")
		}
	}
	updated := bytes.Clone(current)
	if old != "" {
		updated = bytes.Replace(updated, []byte(old), []byte(router), 1)
	} else {
		updated = append(updated, []byte(router)...)
	}
	return withCodexRPC(real, nil, func(call codexCall) error {
		var cfg struct {
			Layers []struct {
				Name struct {
					Type, File string
					Profile    *string
				}
				Version string
				Config  struct {
					Skills struct{ Config []map[string]any }
				}
			}
		}
		if err := call("config/read", map[string]bool{"includeLayers": true}, &cfg); err != nil {
			return err
		}
		configFile := filepath.Join(real, "config.toml")
		for _, layer := range cfg.Layers {
			if layer.Name.Type != "user" || layer.Name.Profile != nil || layer.Name.File != configFile {
				continue
			}
			list := layer.Config.Skills.Config
			if raw == nil {
				state.HadSkillConfig = list != nil
			}
			next, owned, err := mergeNativeSkills(list, want, state.Owned)
			if err != nil {
				return err
			}
			if len(next) == 0 && !state.HadSkillConfig {
				next = nil
			}
			state.AppliedCatalog = ""
			state.PreviousRouter = old
			state.Router = router
			// Keep restoration data until all writes succeeded, including an interrupted undo.
			for p, v := range owned {
				state.Owned[p] = v
			}
			if !undo {
				state.Link = filepath.Join(projection, "files", "skills")
			}
			save := func() error {
				b, err := json.Marshal(state)
				if err != nil {
					return err
				}
				return config.AtomicWrite(statePath, b, 0600)
			}
			if err := save(); err != nil {
				return err
			}
			if !sameJSON(list, next) {
				if err := call("config/value/write", map[string]any{"keyPath": "skills.config", "mergeStrategy": "replace", "filePath": configFile, "expectedVersion": layer.Version, "value": next}, nil); err != nil {
					return err
				}
			}
			if !bytes.Equal(updated, current) {
				if err := config.AtomicWriteIfUnchanged(agents, updated, mode, info, current); err != nil {
					return err
				}
			}
			if undo {
				current, err := os.Readlink(link)
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return fmt.Errorf("preserve changed Codex skills entry: %w", err)
				}
				if current == state.Link && current != "" && current != state.OriginalLink {
					if state.OriginalLink == "" {
						if err := os.Remove(link); err != nil {
							return err
						}
					} else {
						previous := filepath.Dir(filepath.Dir(state.OriginalLink))
						if err := l.exposePrimary(previous); err != nil {
							return err
						}
					}
				}
				return os.Remove(statePath)
			}
			if err := l.exposePrimary(projection); err != nil {
				return err
			}
			state.Owned = owned
			state.AppliedCatalog = catalogKey
			state.PreviousRouter = ""
			return save()
		}
		return errors.New("Codex did not report the requested user configuration layer")
	})
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// Record only changes made by vbear. A user's pre-existing disabled path
// remains disabled when they undo setup, and other selectors retain all fields.
func mergeNativeSkills(list []map[string]any, want map[string]bool, owned map[string]*bool) ([]map[string]any, map[string]*bool, error) {
	next := make([]map[string]any, 0, len(list)+len(want))
	retained := map[string]*bool{}
	seen := map[string]bool{}
	for _, item := range list {
		raw, _ := item["path"].(string)
		path := raw
		if raw != "" {
			if real, err := filepath.EvalSymlinks(raw); err == nil {
				path = real
			}
		}
		prev, ours := owned[path]
		if !ours && !want[path] {
			next = append(next, item)
			continue
		}
		if seen[path] {
			return nil, nil, fmt.Errorf("multiple existing Codex selectors for %s", raw)
		}
		seen[path] = true
		enabled, ok := item["enabled"].(bool)
		if !ok {
			return nil, nil, fmt.Errorf("unexpected Codex setting for %s", raw)
		}
		if want[path] {
			if !ours && enabled {
				prior := enabled
				prev = &prior
				ours = true
			}
			if ours {
				retained[path] = prev
			}
			copy := maps.Clone(item)
			copy["enabled"] = false
			next = append(next, copy)
		} else if enabled {
			next = append(next, item)
		} else if prev != nil {
			copy := maps.Clone(item)
			copy["enabled"] = *prev
			next = append(next, copy)
		}
	}
	for _, p := range sortedNames(want) {
		if seen[p] {
			continue
		}
		retained[p] = owned[p]
		next = append(next, map[string]any{"path": p, "enabled": false})
	}
	if len(next) == 0 && list == nil {
		next = nil
	}
	return next, retained, nil
}
