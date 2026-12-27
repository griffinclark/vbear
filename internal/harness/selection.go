// Selection resolves the harness that applies to a working directory for
// agent integrations: the project pin, or the personal primary, plus the
// repository extension selected for the checkout's origin.
package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
)

// Selection is the effective harness for one workspace.
type Selection struct {
	Mode            string `json:"mode"`
	Workspace       string `json:"workspace"`
	Digest          string `json:"digest"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Repository      string `json:"repository,omitempty"`
	ExtensionDigest string `json:"extension_digest,omitempty"`
	// Extensions are the shared extensions switched on for the repository.
	Extensions []ActiveExtension `json:"extensions,omitempty"`
	Extension  *Extension        `json:"-"`
	Release    Release           `json:"-"`
}

// EffectiveFile is a file served to agents with the scope that supplies it.
type EffectiveFile struct {
	File
	Source string
}

var skillFile = regexp.MustCompile(`^skills/([^/]+)/SKILL\.md$`)

// Select resolves the effective harness for workspace, which must be absolute.
func (l Library) Select(workspace string) (Selection, error) {
	if !filepath.IsAbs(workspace) {
		return Selection{}, errors.New("provide the absolute working directory of the current project")
	}
	cwd, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return Selection{}, err
	}
	if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
		return Selection{}, errors.New("the workspace must be a directory")
	}
	catalog, err := l.Catalog()
	if err != nil {
		return Selection{}, err
	}
	primary := catalog.Primary
	if primary == "" {
		primary = catalog.Current
	}
	personal := map[string]bool{}
	for _, repo := range catalog.Repositories {
		if repo.Mode == PersonalMode {
			personal[repo.Path] = true
		}
	}
	home, _ := os.UserHomeDir()
	sel := Selection{Mode: PersonalMode, Workspace: cwd, Digest: primary}
	var pinned string
	for folder := cwd; ; folder = filepath.Dir(folder) {
		if personal[folder] {
			sel.Workspace = folder
			break
		}
		data, err := config.ReadPinnedRegularFile(filepath.Join(folder, filepath.FromSlash(receiptPath)), 2<<20)
		if err == nil {
			var pin receipt
			if err := json.Unmarshal(data, &pin); err != nil {
				return Selection{}, fmt.Errorf("invalid installation receipt in %s: %w", folder, err)
			}
			sel = Selection{Mode: "project", Workspace: folder, Digest: pin.Digest}
			pinned = folder
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Selection{}, err
		}
		if _, err := os.Lstat(filepath.Join(folder, ".git")); err == nil || folder == home || filepath.Dir(folder) == folder {
			break
		}
	}
	if !digestPattern.MatchString(sel.Digest) {
		if pinned != "" {
			return Selection{}, errors.New("the project pin is invalid")
		}
		return Selection{}, errors.New("select a personal harness in vbear")
	}
	release, err := l.Read(sel.Digest)
	if err != nil && pinned != "" {
		// A new checkout on this machine: verify the pinned files in the
		// checkout without importing them into the user's library.
		release, err = ImportCheckout(pinned)
		if err == nil {
			var got string
			if got, err = release.Digest(); err == nil && got != sel.Digest {
				err = errors.New("the checkout's installed files do not match its pin")
			}
		}
	}
	if err != nil {
		if pinned == "" {
			return Selection{}, fmt.Errorf("the selected personal release is unavailable: %w", err)
		}
		return Selection{}, err
	}
	sel.Release, sel.Name, sel.Version = release, release.Name, release.Version
	x, err := l.sharedIndex()
	if err != nil {
		return Selection{}, err
	}
	if id, err := resolveRepository(CheckoutRoot(cwd), catalog, x); err == nil {
		sel.Repository = id
		if sel.Extensions, err = l.readActive(x, x.Projects[id].On); err != nil {
			return Selection{}, err
		}
		if !x.Projects[id].ProjectOff {
			if sel.Extension, sel.ExtensionDigest, err = l.SelectedExtension(id); err != nil {
				return Selection{}, fmt.Errorf("read the project rules for %s: %w", id, err)
			}
		}
	}
	return sel, nil
}

// Files merges the release, the shared extensions and the repository extension.
// Later layers take precedence, and a skill replaces the whole earlier package
// of that name. Shared rules and documents are served below extensions/NAME/,
// so they never hide another layer's documents.
func (s Selection) Files() map[string]EffectiveFile {
	files := map[string]EffectiveFile{}
	layer := func(source, documents string, add []File) {
		for _, f := range add {
			if m := skillFile.FindStringSubmatch(f.Path); m != nil {
				for p, existing := range files {
					if strings.HasPrefix(p, "skills/"+m[1]+"/") && existing.Source != source {
						delete(files, p)
					}
				}
			}
		}
		for _, f := range add {
			if !strings.HasPrefix(f.Path, "skills/") && !strings.HasPrefix(f.Path, "tools/") {
				f.Path = documents + f.Path
			}
			files[f.Path] = EffectiveFile{f, source}
		}
	}
	layer("primary", "", s.Release.Files)
	for _, ext := range s.Extensions {
		layer(ext.source(), ext.directory(), ext.files)
	}
	if s.Extension != nil {
		layer("repository", "", s.Extension.Files)
	}
	return files
}

// Skills lists effective skill names and their scopes.
func (s Selection) Skills() map[string]string {
	skills := map[string]string{}
	for p, f := range s.Files() {
		if m := skillFile.FindStringSubmatch(p); m != nil {
			skills[m[1]] = f.Source
		}
	}
	return skills
}

// Tools lists runnable tools directly below tools/ and their scopes: executable
// files and scripts with a known interpreter.
func (s Selection) Tools() map[string]string {
	tools := map[string]string{}
	for p, f := range s.Files() {
		name := strings.TrimPrefix(p, "tools/")
		if name != p && !strings.Contains(name, "/") && (f.Executable || toolInterpreter(name) != nil) {
			tools[name] = f.Source
		}
	}
	return tools
}

// toolInterpreter returns the command that runs a non-executable script.
func toolInterpreter(name string) []string {
	switch {
	case strings.HasSuffix(name, ".py"):
		return []string{"python3"}
	case strings.HasSuffix(name, ".mjs"), strings.HasSuffix(name, ".js"):
		return []string{"node"}
	case strings.HasSuffix(name, ".ts"):
		return []string{"node", "--experimental-strip-types"}
	case strings.HasSuffix(name, ".sh"):
		return []string{"bash"}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
