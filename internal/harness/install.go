// Package harness installs a portable coding harness in a receiving checkout.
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
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/griffinclark/vbear/internal/config"
)

const (
	harnessDir  = ".agent-harness"
	receiptPath = ".vbear/harness.json"
	router      = "\n\n<!-- vbear: coding harness -->\nRead [.agent-harness/AGENTS.md](.agent-harness/AGENTS.md) and the [receiving project contract](.agent-harness/project.md). Apply the repository's existing instructions, including more specific nested rules, to every affected path.\n<!-- /vbear: coding harness -->\n"
	bugShim     = "#!/bin/sh\nset -eu\nroot=$(CDPATH= cd -- \"$(dirname -- \"$0\")\" && pwd)\nexport HARNESS_PROJECT_ROOT=\"$root\"\nexec bash \"$root/.agent-harness/tools/bug\" \"$@\"\n"
)

var skillName = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")
var historyID = regexp.MustCompile("^[a-f0-9]{64}$")

// A zero image means an absent path. Records are held inside the Git directory,
// outside the working tree. They contain the exact bytes and modes for undo.
type fileImage struct {
	Kind string      `json:"kind,omitempty"`
	Data string      `json:"data,omitempty"`
	Mode fs.FileMode `json:"mode,omitempty"`
}

type installRecord struct {
	ClonedBaseline bool                 `json:"cloned_baseline,omitempty"`
	Parent         string               `json:"parent,omitempty"`
	Digest         string               `json:"digest"`
	Before         map[string]fileImage `json:"before"`
	After          map[string]fileImage `json:"after"`
}

type transaction struct {
	Record string `json:"record"`
	Undo   bool   `json:"undo,omitempty"`
}

type repository struct {
	root  string
	store string
	lock  *config.Lock
}

func regular(data string, mode fs.FileMode) fileImage {
	return fileImage{Kind: "file", Data: data, Mode: mode}
}

// Only the owner-writable attribute maps to chmod/stat on Windows. Preserve
// the complete portable mode in the manifest while comparing native behavior.
func comparableMode(mode fs.FileMode, platform string) fs.FileMode {
	if platform == "windows" {
		return mode.Perm() & 0200
	}
	return mode.Perm()
}

func sameImage(left, right fileImage) bool {
	return left.Kind == right.Kind && left.Data == right.Data && comparableMode(left.Mode, runtime.GOOS) == comparableMode(right.Mode, runtime.GOOS)
}

func sortedNames[T any](values map[string]T) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func gitValue(root string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func openRepo(dir string) (*repository, error) {
	return openRepoWithLock(dir, config.AcquireLock)
}

func openRepoWithLock(dir string, acquire func(string) (*config.Lock, error)) (*repository, error) {
	if dir == "" {
		return nil, errors.New("a Git checkout root is required")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	stat, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, missingFolder(root)
	}
	if err != nil {
		return nil, err
	}
	if !stat.IsDir() {
		return nil, fmt.Errorf("checkout root must be a real directory: %s", root)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	top, err := gitValue(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("not a Git checkout: %s", root)
	}
	top, err = filepath.EvalSymlinks(top)
	if err != nil || top != root {
		return nil, fmt.Errorf("use the repository root %s", top)
	}
	gitDir, err := gitValue(root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	store := filepath.Join(gitDir, "vbear-harness")
	if err := ensureDirectory(store, 0700); err != nil {
		return nil, err
	}
	lock, err := acquire(filepath.Join(store, "install.lock"))
	if err != nil {
		return nil, err
	}
	return &repository{root: root, store: store, lock: lock}, nil
}

func ensureDirectory(name string, mode fs.FileMode) error {
	if err := os.Mkdir(name, mode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected real directory at %s", name)
	}
	return nil
}

// Check every parent, including broken links. A final link is observable only
// so managed skill registrations can be compared without following them.
func (repo *repository) location(rel string, makeParents bool) (string, error) {
	if !safeRelative(rel) {
		return "", fmt.Errorf("unsafe harness path %q", rel)
	}
	parts := strings.Split(rel, "/")
	dir := repo.root
	for _, p := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, p)
		if makeParents {
			mode := fs.FileMode(0755)
			if dir == filepath.Join(repo.root, harnessDir, "state") {
				mode = 0700
			}
			if err := ensureDirectory(dir, mode); err != nil {
				return "", err
			}
		} else {
			info, err := os.Lstat(dir)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", fmt.Errorf("expected directory, refusing path through %s", dir)
			}
		}
	}
	return filepath.Join(repo.root, filepath.FromSlash(rel)), nil
}

func safeRelative(rel string) bool {
	if !fs.ValidPath(rel) || rel == "." || strings.ContainsAny(rel, "\\:\x00\r\n") {
		return false
	}
	for _, p := range strings.Split(rel, "/") {
		if strings.EqualFold(p, ".git") {
			return false
		}
	}
	return true
}

func (repo *repository) read(rel string) (fileImage, error) {
	name, err := repo.location(rel, false)
	if err != nil {
		return fileImage{}, err
	}
	info, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return fileImage{}, nil
	}
	if err != nil {
		return fileImage{}, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(name)
		return fileImage{Kind: "link", Data: filepath.ToSlash(target)}, err
	}
	if !info.Mode().IsRegular() {
		return fileImage{}, fmt.Errorf("path collision at %s", rel)
	}
	data, err := config.ReadPinnedRegularFile(name, 32<<20)
	if err == nil && !utf8.Valid(data) {
		return fileImage{}, fmt.Errorf("cannot install over non-UTF-8 file at %s", rel)
	}
	return regular(string(data), info.Mode().Perm()), err
}

func (repo *repository) write(rel string, before, after fileImage) error {
	name, err := repo.location(rel, after.Kind != "")
	if err != nil {
		return err
	}
	switch after.Kind {
	case "":
		return os.Remove(name)
	case "file":
		var original fs.FileInfo
		if before.Kind == "file" {
			original, err = os.Lstat(name)
			if err != nil {
				return err
			}
			if comparableMode(original.Mode(), runtime.GOOS) != comparableMode(before.Mode, runtime.GOOS) {
				return fmt.Errorf("changed permissions at %s", rel)
			}
		}
		return config.AtomicWriteIfUnchanged(name, []byte(after.Data), after.Mode, original, []byte(before.Data))
	case "link":
		// Registration names map one-to-one to release directories. A rename
		// of a skill is represented as an insertion and a deletion.
		if before.Kind != "" {
			return fmt.Errorf("refusing to replace a link in place at %s", rel)
		}
		return os.Symlink(after.Data, name)
	default:
		return fmt.Errorf("invalid entry kind %q", after.Kind)
	}
}

func readOptional(name string, max int64) ([]byte, error) {
	data, err := config.ReadPinnedRegularFile(name, max)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func (repo *repository) head() (string, error) {
	raw, err := readOptional(filepath.Join(repo.store, "head"), 128)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(raw))
	if id != "" && !historyID.MatchString(id) {
		return "", errors.New("invalid harness install history head")
	}
	return id, nil
}

func (repo *repository) record(id string) (installRecord, error) {
	var r installRecord
	if !historyID.MatchString(id) {
		return r, errors.New("invalid harness history identifier")
	}
	raw, err := config.ReadPinnedRegularFile(filepath.Join(repo.store, id+".json"), 128<<20)
	if err != nil {
		return r, err
	}
	sum := sha256.Sum256(raw)
	if id != hex.EncodeToString(sum[:]) {
		return r, errors.New("harness installation backup changed")
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	return r, nil
}

func (repo *repository) check(images map[string]fileImage) error {
	for _, rel := range sortedNames(images) {
		got, err := repo.read(rel)
		if err != nil {
			return err
		}
		if !sameImage(got, images[rel]) {
			return fmt.Errorf("local change at %s; reconcile before continuing", rel)
		}
	}
	return nil
}

// A journal names one immutable record. All paths are preflighted before the
// first change. Recovery accepts exactly original or installed bytes, so a
// human edit after an interruption stops reconciliation without being replaced.
func (repo *repository) recover() (bool, error) {
	journal := filepath.Join(repo.store, "pending.json")
	data, err := readOptional(journal, 4096)
	if err != nil || data == nil {
		return false, err
	}
	var tx transaction
	if err := json.Unmarshal(data, &tx); err != nil {
		return false, err
	}
	r, err := repo.record(tx.Record)
	if err != nil {
		return false, err
	}
	from, to := r.Before, r.After
	parent, head := r.Parent, tx.Record
	if tx.Undo {
		from, to = to, from
		parent, head = head, parent
	}
	current, err := repo.head()
	if err != nil {
		return false, err
	}
	if current != parent && current != head {
		return false, errors.New("pending transaction does not match current installation")
	}
	names := sortedNames(to)
	for _, rel := range names {
		got, err := repo.read(rel)
		if err != nil {
			return false, err
		}
		if !sameImage(got, from[rel]) && !sameImage(got, to[rel]) {
			return false, fmt.Errorf("changed during harness operation: %s", rel)
		}
	}
	for _, rel := range names {
		got, err := repo.read(rel)
		if err != nil {
			return false, err
		}
		if sameImage(got, to[rel]) {
			continue
		}
		if !sameImage(got, from[rel]) {
			return false, fmt.Errorf("changed during harness operation: %s", rel)
		}
		if err := repo.write(rel, from[rel], to[rel]); err != nil {
			return false, err
		}
	}
	if !tx.Undo {
		if err := repo.initializeState(); err != nil {
			return false, err
		}
	}
	if err := config.AtomicWrite(filepath.Join(repo.store, "head"), []byte(head+"\n"), 0600); err != nil {
		return false, err
	}
	if err := os.Remove(journal); err != nil {
		return false, err
	}
	return tx.Undo, nil
}

func (repo *repository) transact(id string, undo bool) error {
	data, err := json.Marshal(transaction{Record: id, Undo: undo})
	if err != nil {
		return err
	}
	if err := config.AtomicWrite(filepath.Join(repo.store, "pending.json"), data, 0600); err != nil {
		return err
	}
	_, err = repo.recover()
	return err
}

func (repo *repository) statePaths() (string, string, error) {
	tracked, err := gitValue(repo.root, "ls-files", "--", harnessDir+"/state")
	if err != nil {
		return "", "", err
	}
	if tracked != "" {
		return "", "", errors.New("private harness state is tracked by Git; reconcile it before installing")
	}
	ignore, err := repo.location(harnessDir+"/state/.gitignore", false)
	if err != nil {
		return "", "", err
	}
	board, err := repo.location(harnessDir+"/state/board.json", false)
	if err != nil {
		return "", "", err
	}
	for _, name := range []string{ignore, board} {
		st, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		if !st.Mode().IsRegular() {
			return "", "", fmt.Errorf("expected private regular file at %s", name)
		}
	}
	if data, err := readOptional(ignore, 64); err != nil {
		return "", "", err
	} else if data != nil && string(data) != "*\n" {
		return "", "", errors.New("private state ignore rules were modified")
	}
	return ignore, board, nil
}

func (repo *repository) initializeState() error {
	ignore, board, err := repo.statePaths()
	if err != nil {
		return err
	}
	if err := ensureDirectory(filepath.Dir(ignore), 0700); err != nil {
		return err
	}
	if _, err := os.Lstat(ignore); errors.Is(err, fs.ErrNotExist) {
		if err := config.AtomicWriteIfUnchanged(ignore, []byte("*\n"), 0600, nil, nil); err != nil {
			return err
		}
	}
	if _, err := gitValue(repo.root, "check-ignore", "-q", "--", harnessDir+"/state/board.json"); err != nil {
		return errors.New("Git does not ignore the private harness board")
	}
	if _, err := os.Lstat(board); errors.Is(err, fs.ErrNotExist) {
		data, err := json.MarshalIndent(map[string]any{"schema_version": 1, "id": "project-work", "title": filepath.Base(repo.root) + " work", "sources": []any{}, "types": map[string]string{"bugfix": "Bug fix", "feature": "Feature", "research": "Research"}, "items": []any{}}, "", "  ")
		if err != nil {
			return err
		}
		return config.AtomicWriteIfUnchanged(board, append(data, '\n'), 0600, nil, nil)
	}
	return nil
}

// Conservative adapter: record observable repository facts and entrypoints.
// An install never creates a remote, grants deployment authority or runs
// source-controlled commands. An unknown gate stays open for the receiving repo.
func (repo *repository) adapter(installed map[string]fileImage) (string, string, error) {
	name := filepath.Base(repo.root)
	remotes, err := gitValue(repo.root, "remote")
	if err != nil {
		return "", "", err
	}
	remote := ""
	rs := strings.Fields(remotes)
	if slices.Contains(rs, "origin") {
		remote = "origin"
	} else if len(rs) == 1 {
		remote = rs[0]
	}
	branch := ""
	if remote != "" {
		ref, _ := gitValue(repo.root, "symbolic-ref", "--quiet", "refs/remotes/"+remote+"/HEAD")
		branch = strings.TrimPrefix(ref, "refs/remotes/"+remote+"/")
	}
	commands := map[string]string{"source_check": "git diff --check"}
	exists := func(rel string) bool {
		st, err := os.Lstat(filepath.Join(repo.root, rel))
		return err == nil && st.Mode().IsRegular()
	}
	switch {
	case exists("go.mod"):
		commands["test"] = "go test ./..."
	case exists("package.json"):
		data, err := config.ReadPinnedRegularFile(filepath.Join(repo.root, "package.json"), 2<<20)
		if err != nil {
			return "", "", err
		}
		var pkg struct{ Scripts map[string]string }
		if json.Unmarshal(data, &pkg) == nil && pkg.Scripts["test"] != "" {
			commands["test"] = "npm test"
		}
	case exists("pyproject.toml") && exists("Makefile"):
		data, err := config.ReadPinnedRegularFile(filepath.Join(repo.root, "Makefile"), 2<<20)
		if err != nil {
			return "", "", err
		}
		if regexp.MustCompile("(?m)^test:").Match(data) {
			commands["test"] = "make test"
		}
	}
	entrypoints := []string{}
	for _, p := range []string{"AGENTS.md", "CLAUDE.md", "README.md", "CONTRIBUTING.md", "Makefile"} {
		if exists(p) {
			entrypoints = append(entrypoints, p)
		}
	}
	workflowNames, _ := filepath.Glob(filepath.Join(repo.root, ".github", "workflows", "*.y*ml"))
	var workflows []string
	for _, p := range workflowNames {
		workflows = append(workflows, ".github/workflows/"+filepath.Base(p))
	}
	if workflows == nil {
		workflows = []string{}
	}
	project := map[string]any{
		"status": "configured", "name": name, "products": []string{"project"}, "owner": "active task session", "remote": remote, "default_branch": branch,
		"delivery": "published", "publication_authority": "Use only the current user's instructions and this repository's established delivery permissions.",
		"commands": commands, "entrypoints": entrypoints, "ci_workflows": workflows, "environments": map[string]string{"local": "Receiving checkout; consult its project instructions before running services or touching external state."},
	}
	data, err := json.MarshalIndent(project, "", "  ")
	if err != nil {
		return "", "", err
	}
	has := func(p string) bool { return installed[harnessDir+"/"+p].Kind == "file" }
	md := "# Receiving project contract\n\nThe repository's installed vbear name, version and content digest are in [the installation receipt](../.vbear/harness.json). Report its digest when identifying the installed edition."
	if has("IMPORT.md") {
		md += " See [the import record](IMPORT.md) for its source."
	}
	md += "\n\nConsult [project.json](project.json) for checkout facts, commands and workflow paths. Read the repository's own instructions, README, nested policies and release procedures for the affected work. Existing product constraints, required checks, publication safeguards, and environment-specific permissions remain binding. An empty branch, remote, test suite or workflow list requires checking the target's current configuration before dependent work. An install grants no new publishing or deployment authority.\n\nUse [the operating rules](AGENTS.md) and [lifecycle](lifecycle.md)."
	if has("tools/INTEGRATION.md") {
		md += " Consult [the tool reference](tools/INTEGRATION.md)."
	}
	if has("tools/bug") {
		md += " Run `./bug setup` and `./bug status` from the repository root for its private bug tracker."
	}
	if has("tools/project_board.py") {
		md += " The board is `.agent-harness/state/board.json`."
	}
	if has("tools/feature_records.py") {
		md += " Store feature records in `.agent-harness/state/features`."
	}
	return string(data) + "\n", md + "\n", nil
}

func (repo *repository) plan(r Release, digest string, previous map[string]fileImage) (map[string]fileImage, error) {
	images := map[string]fileImage{}
	added := skillsFromFiles(r.Files)
	for _, f := range r.Files {
		p := f.Path
		mode := fs.FileMode(0644)
		if f.Executable {
			mode = 0755
		}
		images[harnessDir+"/"+p] = regular(f.Content, mode)
		parts := strings.Split(p, "/")
		if len(parts) == 3 && parts[0] == "skills" && parts[2] == "SKILL.md" {
			if !skillName.MatchString(parts[1]) {
				return nil, fmt.Errorf("invalid skill name %q", parts[1])
			}
			for _, d := range []string{".agents", ".claude"} {
				// Claude Code would run commands and grant tools that a skill
				// from a file asks for. The rules still lead agents to it.
				if d == ".claude" && added[parts[1]] {
					continue
				}
				images[d+"/skills/"+parts[1]] = fileImage{Kind: "link", Data: "../../" + harnessDir + "/skills/" + parts[1]}
			}
		}
	}
	for _, p := range []string{"AGENTS.md", "CLAUDE.md"} {
		if old, ok := previous[p]; ok {
			images[p] = old
			continue
		}
		v, err := repo.read(p)
		if err != nil {
			return nil, err
		}
		if v.Kind == "link" || strings.Contains(v.Data, "<!-- vbear: coding harness -->") {
			return nil, fmt.Errorf("unmanaged harness router collision at %s", p)
		}
		mode := v.Mode
		if v.Kind == "" {
			mode = 0644
		}
		images[p] = regular(v.Data+router, mode)
	}
	projectJSON, projectMD, err := repo.adapter(images)
	if err != nil {
		return nil, err
	}
	images[harnessDir+"/project.json"] = regular(projectJSON, 0644)
	images[harnessDir+"/project.md"] = regular(projectMD, 0644)
	if _, ok := images[harnessDir+"/tools/bug"]; ok {
		images["bug"] = regular(bugShim, 0755)
	}
	pin, err := releaseReceipt(r, digest)
	if err != nil {
		return nil, err
	}
	images[receiptPath] = regular(string(pin)+"\n", 0644)
	return images, nil
}

// Install preflights every managed path. Existing product instructions receive
// an appended router; other collisions are refused. Mutable state is never
// an entry in a managed revision.
func Install(dir string, r Release, digest string) error {
	if err := requireDigest(r, digest); err != nil {
		return err
	}
	repo, err := openRepo(dir)
	if err != nil {
		return err
	}
	defer repo.lock.Release()
	if _, err = repo.recover(); err != nil {
		return err
	}
	id, err := repo.head()
	if err != nil {
		return err
	}
	var previous installRecord
	if id != "" {
		previous, err = repo.record(id)
		if err != nil {
			return err
		}
		if previous.Digest == digest {
			if err := repo.verifyRelease(previous, previous.Digest); err != nil {
				return err
			}
			var pin receipt
			if err := json.Unmarshal([]byte(previous.After[receiptPath].Data), &pin); err != nil {
				return err
			}
			if len(pin.Files) > 0 && pin.Executables != nil {
				return nil
			}
		}
	} else {
		// An existing independent installation has no vbear ownership receipt.
		// After a full rollback only retained private state and empty directories
		// may remain. Every new managed file still needs an absent destination.
		name := filepath.Join(repo.root, harnessDir)
		if st, err := os.Lstat(name); err == nil {
			if !st.IsDir() {
				return fmt.Errorf("invalid harness directory %s", name)
			}
			if _, err := os.Lstat(filepath.Join(repo.store, "head")); err != nil {
				return repo.attachCommitted(r, digest)
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if _, _, err := repo.statePaths(); err != nil {
		return err
	}
	// The text around vbear's block belongs to the project, so its edits carry
	// forward into the new record.
	for _, p := range []string{"AGENTS.md", "CLAUDE.md"} {
		if previous.After[p].Kind != "file" {
			continue
		}
		v, err := repo.read(p)
		if err != nil {
			return err
		}
		if v.Kind == "file" && strings.HasSuffix(v.Data, router) && strings.Count(v.Data, "<!-- vbear: coding harness -->") == 1 {
			previous.After[p] = v
		}
	}
	images, err := repo.plan(r, digest, previous.After)
	if err != nil {
		return err
	}
	rec := installRecord{Parent: id, Digest: digest, Before: map[string]fileImage{}, After: images}
	for p, old := range previous.After {
		if _, ok := images[p]; !ok && old.Kind != "" {
			images[p] = fileImage{}
		}
	}
	for _, p := range sortedNames(images) {
		v, err := repo.read(p)
		if err != nil {
			return err
		}
		old, owned := previous.After[p]
		if owned && !sameImage(v, old) {
			// A user may capture a portable file they changed in this checkout.
			// Accept that exact published content when installing its release.
			// Undo restores the parent. The captured bytes remain in the library.
			if !strings.HasPrefix(p, harnessDir+"/") || v.Kind != "file" || !sameImage(v, images[p]) || p == harnessDir+"/project.md" || p == harnessDir+"/project.json" {
				return fmt.Errorf("managed path changed at %s", p)
			}
			v = old
		}
		if !owned && v.Kind != "" && p != "AGENTS.md" && p != "CLAUDE.md" {
			return fmt.Errorf("unmanaged destination exists at %s", p)
		}
		if !owned && (p == "AGENTS.md" || p == "CLAUDE.md") && images[p].Data != v.Data+router {
			return fmt.Errorf("project instructions changed at %s", p)
		}
		rec.Before[p] = v
	}
	return repo.save(rec)
}

func (repo *repository) save(rec installRecord) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	key := hex.EncodeToString(sum[:])
	if err := config.AtomicWrite(filepath.Join(repo.store, key+".json"), raw, 0600); err != nil {
		return err
	}
	return repo.transact(key, false)
}

func requireDigest(r Release, expected string) error {
	digest, err := r.Digest()
	if err != nil {
		return err
	}
	if digest != expected {
		return errors.New("release bytes do not match the requested digest")
	}
	return nil
}

// On a new clone no machine-local undo history is available. Attach only an
// exact, committed installation of the selected release and record it as the
// checkout's baseline. Subsequent local upgrades can be undone to this version.
func (repo *repository) attachCommitted(r Release, digest string) error {
	images, err := repo.committedImages(r, digest)
	if err != nil {
		return err
	}
	if _, _, err := repo.statePaths(); err != nil {
		return err
	}
	return repo.save(installRecord{ClonedBaseline: true, Digest: digest, Before: images, After: images})
}

// committedImages checks a new clone against the release that it pins and
// against Git. It returns every path that the installation owns.
func (repo *repository) committedImages(r Release, digest string) (map[string]fileImage, error) {
	protected := []string{"AGENTS.md", "CLAUDE.md", harnessDir + "/project.json", harnessDir + "/project.md", receiptPath}
	_, err := gitValue(repo.root, append([]string{"ls-files", "--error-unmatch", "--"}, protected...)...)
	if err != nil {
		return nil, fmt.Errorf("unmanaged %s already exists; reconcile its contents before installing", harnessDir)
	}
	changed, err := gitValue(repo.root, append([]string{"diff", "--name-only", "HEAD", "--"}, protected...)...)
	if err != nil {
		return nil, err
	}
	if changed != "" {
		return nil, fmt.Errorf("local change at %s; reconcile before continuing", strings.ReplaceAll(changed, "\n", ", "))
	}
	previous := map[string]fileImage{}
	for _, p := range protected {
		img, err := repo.read(p)
		if err != nil {
			return nil, err
		}
		if img.Kind != "file" {
			return nil, fmt.Errorf("expected committed file at %s", p)
		}
		previous[p] = img
	}
	var pin receipt
	if err := json.Unmarshal([]byte(previous[receiptPath].Data), &pin); err != nil {
		return nil, err
	}
	if pin.Digest != digest {
		return nil, fmt.Errorf("install the committed digest %s first, then upgrade to the desired release", pin.Digest)
	}
	for _, p := range []string{"AGENTS.md", "CLAUDE.md"} {
		if !strings.HasSuffix(previous[p].Data, router) {
			return nil, fmt.Errorf("committed router missing from %s", p)
		}
	}
	images, err := repo.plan(r, digest, previous)
	if err != nil {
		return nil, err
	}
	images[harnessDir+"/project.json"] = previous[harnessDir+"/project.json"]
	images[harnessDir+"/project.md"] = previous[harnessDir+"/project.md"]
	if len(pin.Files) == 0 {
		images[receiptPath] = previous[receiptPath]
	} else if pin.Executables == nil {
		var legacy receipt
		if err := json.Unmarshal([]byte(images[receiptPath].Data), &legacy); err != nil {
			return nil, err
		}
		legacy.Executables = nil
		encoded, err := json.MarshalIndent(legacy, "", "  ")
		if err != nil {
			return nil, err
		}
		images[receiptPath] = regular(string(encoded)+"\n", 0644)
	}
	return images, repo.check(images)
}

func (repo *repository) verifyRelease(rec installRecord, digest string) error {
	if digest == "" || rec.Digest != digest {
		return errors.New("installed release digest does not match")
	}
	if err := repo.check(rec.After); err != nil {
		return err
	}
	ignore, board, err := repo.statePaths()
	if err != nil {
		return err
	}
	for _, name := range []string{ignore, board} {
		if _, err := os.Lstat(name); err != nil {
			return err
		}
	}
	return nil
}

func Verify(dir string, r Release, digest string) error {
	if err := requireDigest(r, digest); err != nil {
		return err
	}
	repo, err := openRepo(dir)
	if err != nil {
		return err
	}
	defer repo.lock.Release()
	if _, err = repo.recover(); err != nil {
		return err
	}
	id, err := repo.head()
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("no vbear harness installed in this checkout")
	}
	rec, err := repo.record(id)
	if err != nil {
		return err
	}
	return repo.verifyRelease(rec, digest)
}

// PinnedRelease checks the files of a pinned project and returns its release. A
// new clone has no installation history, so the release comes from the clone
// itself. The digest is empty when the project pins nothing.
func (l Library) PinnedRelease(dir string) (Release, string, error) {
	r, digest, _, err := l.pinned(dir)
	return r, digest, err
}

func (l Library) pinned(dir string) (r Release, digest string, history bool, err error) {
	repo, err := openRepo(dir)
	if err != nil {
		return r, "", false, err
	}
	defer repo.lock.Release()
	if _, err = repo.recover(); err != nil {
		return r, "", false, err
	}
	id, err := repo.head()
	if err != nil {
		return r, "", false, err
	}
	if id == "" {
		r, digest, err = CheckoutRelease(repo.root)
		if err == nil && digest != "" {
			_, err = repo.committedImages(r, digest)
		}
		return r, digest, false, err
	}
	rec, err := repo.record(id)
	if err != nil {
		return r, "", false, err
	}
	if r, err = l.Read(rec.Digest); err != nil {
		return r, "", false, err
	}
	return r, rec.Digest, true, repo.verifyRelease(rec, rec.Digest)
}

// VerifyRepository checks a pinned project and returns the digest of its
// release. A project that moved on this computer is recorded at its new path.
func (l Library) VerifyRepository(dir, want string) (string, error) {
	_, digest, history, err := l.pinned(dir)
	if err != nil {
		return "", err
	}
	if digest == "" {
		return "", errors.New("this project has no pinned harness release")
	}
	if want != "" && want != digest {
		return "", fmt.Errorf("this project pins another release, %s", digest)
	}
	if history {
		err = l.RepositoryAction("verify", dir, digest)
	}
	return digest, err
}

// rollbackIfCurrent reverses a single installed revision and returns the digest
// that is installed then. It keeps the board, databases and feature evidence in
// the repository's ignored private state directory. Checking the expected head
// under the repository lock makes a retry safe even if undo completed before the
// library catalog reached disk.
func rollbackIfCurrent(dir, expected string) (string, error) {
	repo, err := openRepo(dir)
	if err != nil {
		return "", err
	}
	defer repo.lock.Release()
	recovered, err := repo.recover()
	if err != nil {
		return "", err
	}
	id, err := repo.head()
	if err != nil {
		return "", err
	}
	if id == "" {
		if expected != "" || recovered {
			return "", nil
		}
		return "", errors.New("no vbear harness to roll back")
	}
	r, err := repo.record(id)
	if err != nil {
		return "", err
	}
	if err := repo.check(r.After); err != nil {
		return "", err
	}
	if (expected != "" && r.Digest != expected) || recovered {
		return r.Digest, nil
	}
	if r.ClonedBaseline {
		return "", errors.New("this release is the committed baseline; there is no earlier local install to restore")
	}
	if _, _, err := repo.statePaths(); err != nil {
		return "", err
	}
	var previous string
	if r.Parent != "" {
		p, err := repo.record(r.Parent)
		if err != nil {
			return "", err
		}
		previous = p.Digest
	}
	return previous, repo.transact(id, true)
}
