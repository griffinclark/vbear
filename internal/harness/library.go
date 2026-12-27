// Package harness manages immutable portable coding harness releases.
package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/griffinclark/vbear/internal/config"
)

type File struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	Executable bool   `json:"executable,omitempty"`
}

type Release struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"`
	Files   []File `json:"files"`
}

type Summary struct {
	Digest     string    `json:"digest"`
	Name       string    `json:"name"`
	Version    string    `json:"version"`
	Source     string    `json:"source"`
	FileCount  int       `json:"file_count"`
	SkillCount int       `json:"skill_count"`
	CreatedAt  time.Time `json:"created_at"`
}

type Repository struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
	Mode   string `json:"mode,omitempty"`
}

type Catalog struct {
	Current      string         `json:"current"`
	Primary      string         `json:"primary"`
	Releases     []Summary      `json:"releases"`
	Repositories []Repository   `json:"repositories,omitempty"`
	Extensions   []ExtensionRef `json:"extensions,omitempty"`
	Local        bool           `json:"local"`
}

const MaxBytes = 8 << 20

// MaxJSONBytes allows for JSON escapes, which can take six bytes for one, and
// for the names of up to 4096 files.
const MaxJSONBytes = 6*MaxBytes + (1 << 20)

var digestPattern = regexp.MustCompile("^[a-f0-9]{64}$")
var reservedDevice = regexp.MustCompile(`^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\..*)?$`)
var portablePath = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$")
var ErrConflict = errors.New("the library changed; reload before publishing")

// ErrAgentRefresh reports that a change was saved but an agent was not updated.
var ErrAgentRefresh = errors.New("saved, but an agent still has the earlier setup; run vbear init to refresh it")

func checksum(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func validatePortablePath(p string) error {
	if !portablePath.MatchString(p) || !fs.ValidPath(p) || len(p) > 512 {
		return fmt.Errorf("invalid file path %q", p)
	}
	for _, part := range strings.Split(p, "/") {
		lowerPart := strings.ToLower(part)
		switch path.Ext(lowerPart) {
		case ".sqlite", ".sqlite3", ".db", ".key", ".p12", ".pfx":
			return fmt.Errorf("private file %q", p)
		}
		if len(part) > 255 || reservedDevice.MatchString(lowerPart) || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") {
			return fmt.Errorf("hidden or ambiguous file path %q", p)
		}
	}
	lower := strings.ToLower(p)
	if (strings.HasSuffix(lower, ".pem") && !strings.HasSuffix(lower, ".pub.pem")) || lower == "telemetry.json" || lower == "products.json" || lower == "state" || strings.HasPrefix(lower, "state/") || lower == "project.json" || lower == "project.md" {
		return fmt.Errorf("reserved installation path %q", p)
	}
	return nil
}

// Digest validates the portable tree and returns its language-independent identity.
func (r Release) Digest() (string, error) {
	h := sha256.New()
	size := 0
	write := func(s string) { h.Write([]byte(s)); h.Write([]byte{0}); size += len(s) + 1 }
	for _, field := range []string{r.Name, r.Version, r.Source} {
		if strings.TrimSpace(field) == "" || len(field) > 512 || strings.ContainsAny(field, "\x00\r\n") || !utf8.ValidString(field) {
			return "", errors.New("name, version and source must be nonempty single-line text (up to 512 bytes)")
		}
		write(field)
	}
	if len(r.Files) < 2 || len(r.Files) > 4096 {
		return "", errors.New("invalid file count")
	}
	files := append([]File(nil), r.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	names := map[string]string{}
	parents := map[string]string{}
	for _, f := range files {
		p := f.Path
		if err := validatePortablePath(p); err != nil {
			return "", err
		}
		lower := strings.ToLower(p)
		if _, ok := names[lower]; ok {
			return "", fmt.Errorf("duplicate file %q", p)
		}
		if _, ok := parents[lower]; ok {
			return "", fmt.Errorf("file conflicts with directory %q", p)
		}
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			key := strings.ToLower(dir)
			if orig, ok := parents[key]; ok && orig != dir {
				return "", fmt.Errorf("ambiguous directory %q", dir)
			}
			if _, ok := names[key]; ok {
				return "", fmt.Errorf("file conflicts with directory %q", dir)
			}
			parents[key] = dir
		}
		names[lower] = p
		if !utf8.ValidString(f.Content) || strings.IndexByte(f.Content, 0) >= 0 {
			return "", fmt.Errorf("file must be UTF-8 text: %s", p)
		}
		write(p)
		if f.Executable {
			write("1")
		} else {
			write("0")
		}
		write(f.Content)
		if size > MaxBytes {
			return "", errors.New("release exceeds 8 MiB")
		}
	}
	if names["agents.md"] != "AGENTS.md" || names["lifecycle.md"] != "lifecycle.md" {
		return "", errors.New("release requires AGENTS.md and lifecycle.md")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type Library struct{ Dir string }

func OpenLibrary() (Library, error) {
	dir, err := config.DataDir()
	if err != nil {
		return Library{}, err
	}
	root := filepath.Join(dir, "harness-library")
	if err := os.MkdirAll(filepath.Join(root, "releases"), 0700); err != nil {
		return Library{}, err
	}
	return Library{Dir: root}, nil
}

func (l Library) Catalog() (Catalog, error) {
	c := Catalog{Local: true, Releases: []Summary{}}
	data, err := os.ReadFile(filepath.Join(l.Dir, "catalog.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &c)
		// Upgrade an existing single-head catalog without changing installed pins.
		if c.Primary == "" {
			c.Primary = c.Current
		}
	}
	return c, err
}

func (l Library) Read(digest string) (Release, error) {
	var r Release
	if !digestPattern.MatchString(digest) {
		return r, errors.New("invalid release digest")
	}
	b, err := os.ReadFile(filepath.Join(l.Dir, "releases", digest+".json"))
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	actual, err := r.Digest()
	if err != nil {
		return r, err
	}
	if actual != digest {
		return r, errors.New("saved release failed its integrity check")
	}
	return r, nil
}

func (l Library) writeCatalog(fn func(*Catalog) error) error {
	changed, err := l.commitCatalog(fn)
	if err != nil && !errors.Is(err, ErrAgentRefresh) {
		return err
	}
	// Claude Code can take a while, so other chats don't wait for it.
	if refresh := l.refreshClaude(changed); refresh != nil {
		if err == nil {
			err = ErrAgentRefresh
		}
		err = fmt.Errorf("%w: %w", err, refresh)
	}
	return err
}

// commitCatalog reports whether the primary harness changed.
func (l Library) commitCatalog(fn func(*Catalog) error) (bool, error) {
	// Several chats may save at once, so wait for a turn.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := config.AcquireLockContext(ctx, filepath.Join(l.Dir, "catalog.lock"), 0)
	if err != nil {
		return false, err
	}
	defer lock.Release()
	c, err := l.Catalog()
	if err != nil {
		return false, err
	}
	oldPrimary := c.Primary
	if err = fn(&c); err != nil {
		return false, err
	}
	// Composition conflicts must leave the old selection usable in every
	// reachable checkout. Reuse these preflight results for native setup.
	var registrations *registeredSources
	if c.Primary != oldPrimary {
		registrations, err = l.registeredSources(c, oldPrimary)
		if err != nil {
			return false, err
		}
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return false, err
	}
	if err := config.AtomicWrite(filepath.Join(l.Dir, "catalog.json"), b, 0600); err != nil {
		return false, err
	}
	// A previous native refresh may have failed after the catalog committed.
	// Its receipt records the last completed projection, including on retries.
	changed := c.Primary != oldPrimary
	if err = l.updateNative(c, false, true, registrations); err != nil {
		return changed, fmt.Errorf("%w: %w", ErrAgentRefresh, err)
	}
	return changed, nil
}

func (l Library) Publish(base string, r Release) (string, error) {
	digest, _, err := l.saveRelease(r, &base, nil)
	return digest, err
}

// publishPrimary stores a release and starts using it in one step, so that a
// refused selection leaves nothing published.
func (l Library) publishPrimary(current, primary string, r Release) (string, error) {
	if _, err := primarySkills(r); err != nil {
		return "", err
	}
	digest, _, err := l.saveRelease(r, &current, &primary)
	return digest, err
}

func (l Library) saveRelease(r Release, base, primaryBase *string) (string, bool, error) {
	digest, err := r.Digest()
	if err != nil {
		return "", false, err
	}
	var current bool
	err = l.writeCatalog(func(c *Catalog) error {
		if primaryBase != nil {
			if c.Primary != *primaryBase && c.Primary != digest {
				return ErrConflict
			}
			c.Primary = digest
		}
		if c.Current == digest {
			current = true
			_, err := l.Read(digest)
			return err
		}
		if base != nil && c.Current != *base {
			return ErrConflict
		}
		found := false
		for _, s := range c.Releases {
			if s.Digest == digest {
				found = true
			}
			if (primaryBase == nil || base != nil) && s.Version == r.Version && s.Digest != digest {
				return fmt.Errorf("version %q already exists; choose a new version", r.Version)
			}
		}
		if !found && base != nil {
			var previous Release
			if c.Current != "" {
				previous, err = l.Read(c.Current)
				if err != nil {
					return err
				}
			}
			if err = validateNewRoles(previous, r); err != nil {
				return err
			}
		}
		if !found {
			sort.Slice(r.Files, func(i, j int) bool { return r.Files[i].Path < r.Files[j].Path })
			b, err := json.Marshal(r)
			if err != nil {
				return err
			}
			if err = config.AtomicWrite(filepath.Join(l.Dir, "releases", digest+".json"), b, 0600); err != nil {
				return err
			}
			skills := 0
			for _, f := range r.Files {
				parts := strings.Split(f.Path, "/")
				if len(parts) == 3 && parts[0] == "skills" && parts[2] == "SKILL.md" {
					skills++
				}
			}
			c.Releases = append([]Summary{{digest, r.Name, r.Version, r.Source, len(r.Files), skills, time.Now().UTC()}}, c.Releases...)
		} else if _, err := l.Read(digest); err != nil {
			return err
		}
		if base != nil || primaryBase == nil && c.Current == "" {
			c.Current = digest
			current = true
		}
		if c.Primary == "" {
			c.Primary = digest
		}
		return nil
	})
	return digest, current, err
}

func (l Library) RepositoryAction(action, repo, digest string) error {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return err
	}
	return l.writeCatalog(func(c *Catalog) error {
		index := -1
		for i, row := range c.Repositories {
			if row.Path == abs {
				index = i
				break
			}
		}
		if digest == "" && action == "rollback" && index >= 0 {
			digest = c.Repositories[index].Digest
		}
		if digest == "" {
			digest = c.Primary
		}
		if action == "rollback" {
			if index < 0 {
				return errors.New("repository is not registered in this library")
			}
			if digest != "" && digest != c.Repositories[index].Digest {
				return ErrConflict
			}
			previous, err := rollbackIfCurrent(abs, digest)
			if err != nil {
				return err
			}
			if previous == "" && c.Repositories[index].Mode != PersonalMode {
				c.Repositories = append(c.Repositories[:index], c.Repositories[index+1:]...)
			} else {
				c.Repositories[index].Digest = previous
			}
			return nil
		}
		r, err := l.Read(digest)
		if err != nil {
			return err
		}
		switch action {
		case "install":
			err = Install(abs, r, digest)
		case "verify":
			err = Verify(abs, r, digest)
		default:
			return errors.New("unknown repository action")
		}
		if err != nil {
			return err
		}
		row := Repository{Path: abs, Digest: digest}
		if index >= 0 && action == "verify" {
			row.Mode = c.Repositories[index].Mode
		}
		if index < 0 {
			c.Repositories = append(c.Repositories, row)
		} else {
			c.Repositories[index] = row
		}
		return nil
	})
}
