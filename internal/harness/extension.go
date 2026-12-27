// Repository extensions hold one repository's project rules, skills, documents
// and tools in the private library instead of the checkout. They are keyed by
// the normalized origin remote, so every clone and worktree shares one scope.
package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/griffinclark/vbear/internal/config"
)

// Extension is an immutable repository extension bundle.
type Extension struct {
	Repository string `json:"repository"`
	Version    string `json:"version"`
	Files      []File `json:"files"`
}

// ExtensionRef records the selected extension bundle for one repository.
type ExtensionRef struct {
	Repository string `json:"repository"`
	Digest     string `json:"digest"`
	Version    string `json:"version"`
}

var extensionTop = map[string]bool{"skills": true, "documents": true, "tools": true, "adapters": true}
var repositoryIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(/[a-z0-9_.-]+)+$`)
var scpRemote = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):(.+)$`)

// NormalizeRemote turns a Git remote URL into a stable lowercase identity such
// as github.com/owner/repo. Credentials, ports, schemes and .git are removed.
func NormalizeRemote(remote string) (string, error) {
	value := strings.TrimSpace(remote)
	if value == "" {
		return "", errors.New("empty Git remote")
	}
	var host, rest string
	if i := strings.Index(value, "://"); i >= 0 {
		value = value[i+3:]
		if at := strings.LastIndex(strings.SplitN(value, "/", 2)[0], "@"); at >= 0 {
			value = value[at+1:]
		}
		parts := strings.SplitN(value, "/", 2)
		if len(parts) != 2 {
			return "", fmt.Errorf("unsupported Git remote %q", remote)
		}
		host, rest = parts[0], parts[1]
		if colon := strings.IndexByte(host, ':'); colon >= 0 {
			host = host[:colon]
		}
	} else if m := scpRemote.FindStringSubmatch(value); m != nil {
		host, rest = m[1], m[2]
	} else {
		return "", fmt.Errorf("unsupported Git remote %q", remote)
	}
	rest = strings.Trim(strings.TrimSuffix(strings.TrimSuffix(rest, "/"), ".git"), "/")
	id := strings.ToLower(host + "/" + rest)
	if !repositoryIDPattern.MatchString(id) || strings.Contains(id, "..") {
		return "", fmt.Errorf("unsupported Git remote %q", remote)
	}
	return id, nil
}

// ValidRepositoryID reports whether id is a normalized repository identity.
func ValidRepositoryID(id string) bool {
	return len(id) <= 255 && repositoryIDPattern.MatchString(id) && !strings.Contains(id, "..")
}

func remoteID(dir, remote string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "config", "--get", "remote."+remote+".url").Output()
	if err != nil {
		return "", fmt.Errorf("%s has no %s remote; repository extensions are keyed by origin", dir, remote)
	}
	return NormalizeRemote(string(out))
}

// CheckoutRoot returns the Git toplevel containing dir, or dir itself.
func CheckoutRoot(dir string) string {
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output(); err == nil {
		if root := strings.TrimSpace(string(out)); root != "" {
			return root
		}
	}
	return dir
}

// RepositorySlug is the directory name used for a repository's private files.
// The encoding is injective: identities never contain "%", so escaping "_" as
// "%5F" before mapping "/" to "_" keeps distinct repositories apart.
func RepositorySlug(id string) string {
	return strings.NewReplacer("_", "%5F", "/", "_").Replace(id)
}

func validateExtensionPath(p string) error {
	if err := validateBundlePath(p); err != nil {
		return err
	}
	switch p {
	case "project.md", "project.json", "products.json", "telemetry.json", "checks.json", "mutation-profiles.json":
		return nil
	}
	top := strings.SplitN(p, "/", 2)[0]
	if !extensionTop[top] || !strings.Contains(p, "/") {
		return fmt.Errorf("extension path %q must be project.md, project.json or below skills/, documents/, tools/ or adapters/", p)
	}
	return nil
}

// validateBundlePath rejects unsafe, hidden and private files in any bundle.
func validateBundlePath(p string) error {
	if !portablePath.MatchString(p) || !fs.ValidPath(p) || len(p) > 512 {
		return fmt.Errorf("invalid extension path %q", p)
	}
	for _, part := range strings.Split(p, "/") {
		lower := strings.ToLower(part)
		switch path.Ext(lower) {
		case ".sqlite", ".sqlite3", ".db", ".key", ".p12", ".pfx":
			return fmt.Errorf("private file %q", p)
		}
		if len(part) > 255 || reservedDevice.MatchString(lower) || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") {
			return fmt.Errorf("hidden or ambiguous extension path %q", p)
		}
	}
	lower := strings.ToLower(p)
	if strings.HasSuffix(lower, ".pem") && !strings.HasSuffix(lower, ".pub.pem") {
		return fmt.Errorf("private file %q", p)
	}
	return nil
}

// Digest validates the extension and returns its identity.
func (e Extension) Digest() (string, error) {
	if !ValidRepositoryID(e.Repository) {
		return "", fmt.Errorf("invalid repository identity %q", e.Repository)
	}
	return bundleDigest("vbear-extension-1", e.Repository, e.Version, e.Files, validateExtensionPath)
}

// bundleDigest validates a bundle's version and files and returns its identity.
func bundleDigest(kind, id, version string, bundle []File, validatePath func(string) error) (string, error) {
	if strings.TrimSpace(version) == "" || len(version) > 128 || strings.ContainsAny(version, "\x00\r\n") {
		return "", errors.New("extension version must be nonempty single-line text")
	}
	if len(bundle) == 0 || len(bundle) > 4096 {
		return "", errors.New("invalid extension file count")
	}
	h := sha256.New()
	size := 0
	write := func(s string) { h.Write([]byte(s)); h.Write([]byte{0}); size += len(s) + 1 }
	write(kind)
	write(id)
	write(version)
	files := append([]File(nil), bundle...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	seen := map[string]bool{}
	for _, f := range files {
		if err := validatePath(f.Path); err != nil {
			return "", err
		}
		key := strings.ToLower(f.Path)
		if seen[key] {
			return "", fmt.Errorf("duplicate file %q", f.Path)
		}
		seen[key] = true
		if !utf8.ValidString(f.Content) || strings.IndexByte(f.Content, 0) >= 0 {
			return "", fmt.Errorf("file must be UTF-8 text: %s", f.Path)
		}
		write(f.Path)
		if f.Executable {
			write("1")
		} else {
			write("0")
		}
		write(f.Content)
		if size > MaxBytes {
			return "", errors.New("extension exceeds 8 MiB")
		}
	}
	for p := range seen {
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			if seen[dir] {
				return "", fmt.Errorf("file conflicts with directory %q", dir)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (l Library) extensionFile(id, digest string) string {
	return filepath.Join(l.Dir, "extensions", RepositorySlug(id), digest+".json")
}

// FindExtension returns the selected extension reference for a repository.
func (c Catalog) FindExtension(id string) (ExtensionRef, bool) {
	for _, ref := range c.Extensions {
		if ref.Repository == id {
			return ref, true
		}
	}
	return ExtensionRef{}, false
}

// SaveExtension stores an immutable extension bundle and selects it for its
// repository. A nonempty base must equal the currently selected digest.
func (l Library) SaveExtension(e Extension, base string) (string, error) {
	digest, err := e.Digest()
	if err != nil {
		return "", err
	}
	sort.Slice(e.Files, func(i, j int) bool { return e.Files[i].Path < e.Files[j].Path })
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return "", err
	}
	err = l.writeCatalog(func(c *Catalog) error {
		current, ok := c.FindExtension(e.Repository)
		if base != "" && (!ok || current.Digest != base) {
			return ErrConflict
		}
		if base == "" && ok && current.Digest != digest {
			return fmt.Errorf("%w: %s already selects extension %s; pass --base", ErrConflict, e.Repository, current.Digest)
		}
		file := l.extensionFile(e.Repository, digest)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		if err := writeVersion(file, data); err != nil {
			return err
		}
		ref := ExtensionRef{Repository: e.Repository, Digest: digest, Version: e.Version}
		for i := range c.Extensions {
			if c.Extensions[i].Repository == e.Repository {
				c.Extensions[i] = ref
				return nil
			}
		}
		c.Extensions = append(c.Extensions, ref)
		sort.Slice(c.Extensions, func(i, j int) bool { return c.Extensions[i].Repository < c.Extensions[j].Repository })
		return nil
	})
	return digest, err
}

// ReadExtension loads and verifies a stored extension bundle.
func (l Library) ReadExtension(id, digest string) (Extension, error) {
	if !digestPattern.MatchString(digest) || !ValidRepositoryID(id) {
		return Extension{}, errors.New("invalid extension reference")
	}
	data, err := config.ReadPinnedRegularFile(l.extensionFile(id, digest), 6*MaxBytes)
	if err != nil {
		return Extension{}, err
	}
	var e Extension
	if err = json.Unmarshal(data, &e); err != nil {
		return Extension{}, err
	}
	got, err := e.Digest()
	if err != nil {
		return Extension{}, err
	}
	if got != digest || e.Repository != id {
		return Extension{}, fmt.Errorf("extension %s failed verification", digest)
	}
	return e, nil
}

// SelectedExtension returns the selected extension for id, if any.
func (l Library) SelectedExtension(id string) (*Extension, string, error) {
	catalog, err := l.Catalog()
	if err != nil {
		return nil, "", err
	}
	ref, ok := catalog.FindExtension(id)
	if !ok {
		return nil, "", nil
	}
	e, err := l.ReadExtension(id, ref.Digest)
	if err != nil {
		return nil, "", err
	}
	return &e, ref.Digest, nil
}

// ExtensionFromDirectory reads a directory tree as an extension bundle. Every
// entry must be a regular file or directory; hidden entries are rejected.
func ExtensionFromDirectory(id, version, dir string) (Extension, error) {
	files, err := readBundleDirectory(dir)
	e := Extension{Repository: id, Version: version, Files: files}
	if err == nil {
		_, err = e.Digest()
	}
	return e, err
}

func readBundleDirectory(dir string) ([]File, error) {
	var files []File
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == root {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		// Editors and Finder leave hidden files such as .DS_Store; they are never content.
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("extension source %s must be a regular file", rel)
		}
		data, err := config.ReadPinnedRegularFile(name, MaxBytes)
		if err != nil {
			return err
		}
		files = append(files, File{Path: rel, Content: string(data), Executable: info.Mode()&0100 != 0})
		return nil
	})
	return files, err
}

// WriteExtensionDirectory writes every extension file below an empty or new directory.
func WriteExtensionDirectory(e Extension, dir string) error {
	return writeBundleDirectory(e.Files, dir)
}

func writeBundleDirectory(files []File, dir string) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty", dir)
	}
	for _, f := range files {
		name := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return err
		}
		mode := fs.FileMode(0644)
		if f.Executable {
			mode = 0755
		}
		if err := os.WriteFile(name, []byte(f.Content), mode); err != nil {
			return err
		}
	}
	return nil
}

// materializeFiles writes files below store/digest once. Rebuilds happen
// under a lock, and a copy that no longer matches is renamed aside rather
// than deleted, because another process may still be running from it.
// Aside copies older than a day are removed on a later rebuild.
func materializeFiles(store, digest string, files []File) (string, error) {
	store, err := filepath.Abs(store)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(store, 0700); err != nil {
		return "", err
	}
	root := filepath.Join(store, digest)
	if matchesFiles(root, files) {
		return root, nil
	}
	lock, err := config.AcquireLock(filepath.Join(store, digest+".lock"))
	if err != nil {
		return "", err
	}
	defer lock.Release()
	if _, err = os.Lstat(root); err == nil {
		if matchesFiles(root, files) {
			return root, nil
		}
		aside := filepath.Join(store, fmt.Sprintf(".stale-%s-%d", digest, time.Now().UnixNano()))
		if err = os.Rename(root, aside); err != nil {
			return "", err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	removeOldStaleCopies(store)
	tmp, err := os.MkdirTemp(store, ".building-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for _, f := range files {
		name := filepath.Join(tmp, filepath.FromSlash(f.Path))
		if err = os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return "", err
		}
		mode := fs.FileMode(0400)
		if f.Executable {
			mode = 0500
		}
		if err = os.WriteFile(name, []byte(f.Content), mode); err != nil {
			return "", err
		}
	}
	if err = os.Rename(tmp, root); err != nil {
		return "", err
	}
	return root, nil
}

func removeOldStaleCopies(store string) {
	entries, err := os.ReadDir(store)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".stale-") {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			name := filepath.Join(store, e.Name())
			_ = filepath.WalkDir(name, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.IsDir() {
					_ = os.Chmod(p, 0700)
				}
				return nil
			})
			_ = os.RemoveAll(name)
		}
	}
}

func matchesFiles(root string, files []File) bool {
	expected := map[string]File{}
	for _, f := range files {
		expected[f.Path] = f
	}
	count := 0
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		f, ok := expected[filepath.ToSlash(rel)]
		info, err := os.Lstat(name)
		if !ok || err != nil || !info.Mode().IsRegular() || (info.Mode()&0100 != 0) != f.Executable {
			return errors.New("mismatch")
		}
		data, err := os.ReadFile(name)
		if err != nil || string(data) != f.Content {
			return errors.New("mismatch")
		}
		count++
		return nil
	})
	return err == nil && count == len(files)
}
