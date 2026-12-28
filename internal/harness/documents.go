// Repository extensions are portable documents owned by one checkout. Skills
// retain their native registrations and existing package paths.
package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/griffinclark/vbear/internal/config"
)

const extensionRoot = ".harness/extensions"

type DocumentInfo struct {
	Path       string `json:"path"`
	Source     string `json:"source"`
	Revision   string `json:"revision"`
	Executable bool   `json:"executable"`
	Title      string `json:"title,omitempty"` // The first heading of a Markdown file.
}

type Document struct {
	DocumentInfo
	Content string `json:"content"`
}

type scopedDocument struct {
	Document
	location string
}

func documentRevision(content string, executable bool) string {
	prefix := "0\x00"
	if executable {
		prefix = "1\x00"
	}
	return checksum([]byte(prefix + content))
}

// The editor finds the title of an open file in the same way.
var documentHeading = regexp.MustCompile(`(?:^|[\r\n])\x{FEFF}?# +([^\r\n]+)`)

func documentTitle(file File) string {
	if !strings.EqualFold(path.Ext(file.Path), ".md") {
		return ""
	}
	heading := documentHeading.FindStringSubmatch(file.Content)
	if heading == nil {
		return ""
	}
	return strings.TrimSpace(heading[1])
}

func documentInfo(file File, source string) DocumentInfo {
	return DocumentInfo{file.Path, source, documentRevision(file.Content, file.Executable), file.Executable, documentTitle(file)}
}

func (view *RepositoryView) addDocument(file File, source, location string) error {
	if view.files == nil {
		view.files = map[string]scopedDocument{}
		view.tree = documentTree{map[string]string{}, map[string]string{}}
	}
	if existing, ok := view.files[file.Path]; ok {
		return fmt.Errorf("%w: %s already belongs to %s", ErrConflict, file.Path, existing.Source)
	}
	if err := view.tree.add(file.Path); err != nil {
		return err
	}
	info := documentInfo(file, source)
	view.files[file.Path] = scopedDocument{Document{info, file.Content}, location}
	view.Documents = append(view.Documents, info)
	return nil
}

var errExtensionSize = errors.New("repository extension exceeds its 4096-file or 8 MiB limit")

type packageFile struct {
	File
	location string
}

// packageFiles reads the portable text files of a package. A native package may
// also contain binary assets, hidden directories, links, nested skills and files
// that this user can't read. Only the repository extension must be free of them.
func (repo *repository) packageFiles(logical, physical string, packages map[string]bool, strict bool) ([]packageFile, error) {
	root, err := repo.location(physical, false)
	if err != nil {
		return nil, err
	}
	total := 0
	files := []packageFile{}
	skip := func(entry fs.DirEntry, err error) error {
		if strict {
			return err
		}
		if entry != nil && entry.IsDir() {
			return fs.SkipDir
		}
		return nil
	}
	err = filepath.WalkDir(root, func(filename string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && filename == root {
			return nil
		}
		if err != nil {
			return skip(entry, err)
		}
		if filename == root {
			if !entry.IsDir() {
				return fmt.Errorf("expected a real directory at %s", physical)
			}
			return nil
		}
		rel, err := filepath.Rel(root, filename)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		location := path.Join(physical, rel)
		name := path.Join(logical, rel)
		if entry.IsDir() && packages[location] {
			return fs.SkipDir
		}
		if err := validatePortablePath(name); err != nil {
			return skip(entry, err)
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return skip(entry, fmt.Errorf("extension file must be regular: %s", name))
		}
		info, err := entry.Info()
		if err != nil {
			return skip(entry, err)
		}
		if info.Size() > MaxBytes {
			return skip(entry, errExtensionSize)
		}
		content, err := config.ReadPinnedRegularFile(filename, MaxBytes)
		if err != nil {
			return skip(entry, err)
		}
		if !utf8.Valid(content) || strings.IndexByte(string(content), 0) >= 0 {
			return skip(entry, fmt.Errorf("expected UTF-8 extension file at %s", name))
		}
		total += len(content)
		files = append(files, packageFile{File{name, string(content), info.Mode().Perm()&0111 != 0}, location})
		if total > MaxBytes || len(files) > 4096 {
			return errExtensionSize
		}
		return nil
	})
	return files, err
}

// setDirectories gives each skill its own directory name under skills/. Display
// names can contain spaces or differ only by case, so fall back to the name of
// the package directory and then to a unique one.
func (view *RepositoryView) setDirectories(release Release) {
	used := map[string]bool{}
	for _, file := range release.Files {
		if parts := strings.Split(file.Path, "/"); len(parts) > 2 && parts[0] == "skills" {
			used[strings.ToLower(parts[1])] = true
		}
	}
	for _, source := range []string{"primary", "repository"} {
		for i := range view.Skills {
			skill := &view.Skills[i]
			if skill.Source != source {
				continue
			}
			skill.directory = "legacy-" + checksum([]byte(skill.location))[:16]
			for _, name := range []string{skill.Name, path.Base(skill.location)} {
				if !strings.Contains(name, "/") && validatePortablePath("packages/"+name) == nil && (source == "primary" || !used[strings.ToLower(name)]) {
					skill.directory = name
					break
				}
			}
			used[strings.ToLower(skill.directory)] = true
		}
	}
}

func (repo *repository) loadDocuments(view *RepositoryView, release Release) error {
	view.files = nil
	for _, file := range release.Files {
		if err := view.addDocument(file, "primary", ""); err != nil {
			return err
		}
	}
	extension, err := repo.packageFiles("", extensionRoot, nil, true)
	if err != nil {
		return err
	}
	total, count := 0, len(extension)
	for _, file := range extension {
		if err := view.addDocument(file.File, "repository", file.location); err != nil {
			return err
		}
		total += len(file.Content)
	}
	view.setDirectories(release)
	packages := map[string]bool{}
	for _, skill := range view.Skills {
		if skill.Source == "repository" {
			packages[skill.location] = true
		}
	}
	for _, skill := range view.Skills {
		if skill.Source != "repository" {
			continue
		}
		// Agents load a skill of any size. Without room for all of its files, or
		// when it is one linked document, show only the document.
		document := path.Join(skill.location, "SKILL.md")
		files := []packageFile{{File{Path: path.Join("skills", skill.directory, "SKILL.md"), Content: skill.Content, Executable: skill.executable}, document}}
		if skill.location != "." {
			all, err := repo.packageFiles("skills/"+skill.directory, skill.location, packages, false)
			size := 0
			for _, file := range all {
				size += len(file.Content)
			}
			if err == nil && len(all) > 0 && total+size <= MaxBytes && count+len(all) <= 4096 {
				files = all
			}
		}
		for _, file := range files {
			if total+len(file.Content) > MaxBytes || count == 4096 || view.addDocument(file.File, "repository", file.location) != nil {
				continue
			}
			total += len(file.Content)
			count++
		}
	}
	sort.Slice(view.Documents, func(i, j int) bool { return view.Documents[i].Path < view.Documents[j].Path })
	return nil
}

// documentTree finds case and file/directory collisions even on a
// case-sensitive host. Its keys are lowercase.
type documentTree struct{ files, directories map[string]string }

func (t documentTree) add(p string) error {
	lower := strings.ToLower(p)
	if t.files[lower] != "" || t.directories[lower] != "" {
		return fmt.Errorf("%w: conflicting extension file %s", ErrConflict, p)
	}
	for d := path.Dir(p); d != "."; d = path.Dir(d) {
		key := strings.ToLower(d)
		if t.files[key] != "" || t.directories[key] != "" && t.directories[key] != d {
			return fmt.Errorf("%w: conflicting directory %s", ErrConflict, d)
		}
	}
	t.files[lower] = p
	for d := path.Dir(p); d != "."; d = path.Dir(d) {
		t.directories[strings.ToLower(d)] = d
	}
	return nil
}

func (l Library) ReadDocument(dir, name string) (Document, error) {
	view, err := l.editorView(dir)
	if err != nil {
		return Document{}, err
	}
	return view.Document(name)
}

func (l Library) SaveDocument(dir, name, content, base string, executable *bool) (RepositoryView, error) {
	var result RepositoryView
	if err := validatePortablePath(name); err != nil {
		return result, err
	}
	if len(content) > MaxBytes || !utf8.ValidString(content) || strings.IndexByte(content, 0) >= 0 {
		return result, errors.New("expected a portable UTF-8 document of up to 8 MiB")
	}
	if err := validateAuthoredRole(name, content); err != nil {
		return result, err
	}
	err := l.writeCatalog(func(c *Catalog) error {
		repo, err := openRepoWithLock(dir, waitForLock)
		if err != nil {
			return err
		}
		defer repo.lock.Release()
		row, ok := c.FindRepository(repo.root)
		if !ok || row.Mode != PersonalMode {
			return errors.New("register this repository to edit its extensions")
		}
		if err = repo.resumeSkill(); err != nil {
			return err
		}
		view, err := l.resolve(repo, c.Primary)
		if err != nil {
			return err
		}
		current, exists := view.files[name]
		if exists && current.Source != "repository" {
			return fmt.Errorf("%w: %s belongs to the primary harness", ErrConflict, name)
		}
		if current.Revision != base {
			return fmt.Errorf("%w: refresh the repository document", ErrConflict)
		}
		if !exists {
			if err = view.tree.add(name); err != nil {
				return err
			}
		}
		used, count := len(content), 1
		for _, doc := range view.Documents {
			if doc.Source == "repository" && doc.Path != name {
				used += len(view.files[doc.Path].Content)
				count++
			}
			if !exists && doc.Source == "primary" && (path.Base(doc.Path) == "SKILL.md" && strings.HasPrefix(doc.Path, "skills/") || isRolePath(doc.Path)) && strings.HasPrefix(strings.ToLower(name), strings.ToLower(path.Dir(doc.Path))+"/") {
				return fmt.Errorf("%w: %s is part of an inherited package", ErrConflict, name)
			}
		}
		if used > MaxBytes || count > 4096 {
			return errExtensionSize
		}
		location, locations := current.location, []string{}
		if !exists {
			location = path.Join(extensionRoot, name)
		}
		parts := strings.SplitN(name, "/", 3)
		if len(parts) >= 2 && strings.EqualFold(parts[0], "skills") {
			if len(parts) != 3 || parts[0] != "skills" {
				return errors.New("use skills/<name>/SKILL.md or a supporting file")
			}
			var skill *ScopedSkill
			for i := range view.Skills {
				if strings.EqualFold(view.Skills[i].directory, parts[1]) {
					skill = &view.Skills[i]
					break
				}
			}
			if skill != nil && (skill.Source != "repository" || skill.directory != parts[1]) {
				return fmt.Errorf("%w: skill name is already in use", ErrConflict)
			}
			if parts[2] == "SKILL.md" {
				if executable != nil && *executable != current.Executable {
					return errors.New("SKILL.md keeps its existing file mode")
				}
				provider, previous := parts[1], ""
				if skill != nil {
					provider, previous = skill.Name, skill.Revision
				}
				if err := repo.writeSkill(view, provider, content, previous); err != nil {
					return err
				}
				result, err = l.resolve(repo, c.Primary)
				return err
			}
			if skill == nil {
				return errors.New("create the repository skill before adding its supporting files")
			}
			if skill.location == "." {
				return errors.New("this skill is one linked document, so it has no supporting files")
			}
			location = path.Join(skill.location, parts[2])
			for _, copied := range skill.copies {
				locations = append(locations, path.Join(copied, parts[2]))
			}
		}
		before, err := repo.read(location)
		if err != nil {
			return err
		}
		if exists && (before.Kind != "file" || documentRevision(before.Data, before.Mode&0111 != 0) != base) || !exists && before.Kind != "" {
			return fmt.Errorf("%w: file changed on disk", ErrConflict)
		}
		mode := before.Mode
		if !exists {
			mode = 0644
		}
		if executable != nil && *executable != (mode&0111 != 0) {
			if *executable {
				mode |= (mode & 0444) >> 2
			} else {
				mode &^= 0111
			}
		}
		for _, copied := range locations {
			if img, err := repo.read(copied); err != nil {
				return err
			} else if !sameImage(img, before) {
				return differentCopies(location, copied)
			}
		}
		for _, name := range append(locations, location) {
			if err := repo.write(name, before, regular(content, mode)); err != nil {
				return err
			}
		}
		result, err = l.resolve(repo, c.Primary)
		return err
	})
	return result, err
}

// RuntimeView resolves only the registered checkout's selected edition. A
// pinned repository must never acquire the current user's personal additions.
func (l Library) RuntimeView(dir string) (RepositoryView, error) {
	return l.scopedView(dir, true)
}

// Studio can preview the personal harness before the user enrolls a checkout.
func (l Library) editorView(dir string) (RepositoryView, error) {
	return l.scopedView(dir, false)
}

func (l Library) scopedView(dir string, requireRegistration bool) (RepositoryView, error) {
	c, err := l.Catalog()
	if err != nil {
		return RepositoryView{}, err
	}
	repo, err := openRepo(dir)
	if err != nil {
		return RepositoryView{}, err
	}
	defer repo.lock.Release()
	row, ok := c.FindRepository(repo.root)
	if !ok && requireRegistration {
		return RepositoryView{}, errors.New("register the repository or install a pinned harness first")
	}
	if !ok || row.Mode == PersonalMode {
		if err := repo.resumeSkill(); err != nil {
			return RepositoryView{}, err
		}
		return l.resolve(repo, c.Primary)
	}
	release, err := l.Read(row.Digest)
	if err != nil {
		return RepositoryView{}, err
	}
	return pinnedView(repo.root, row.Digest, release)
}

func pinnedView(dir, digest string, release Release) (RepositoryView, error) {
	view := RepositoryView{Path: dir, Primary: digest}
	for _, file := range release.Files {
		if err := view.addDocument(file, "pinned", ""); err != nil {
			return RepositoryView{}, err
		}
	}
	return view, nil
}
func (view RepositoryView) Document(name string) (Document, error) {
	item, ok := view.files[name]
	if !ok {
		return Document{}, fs.ErrNotExist
	}
	return item.Document, nil
}

// Project the immutable release verified by the caller before launching the
// provider. A concurrent checkout registration must not change those roles.
func (l Library) PinnedClaudeArgs(release Release, args []string) ([]string, error) {
	view, err := pinnedView("", "", release)
	if err != nil {
		return nil, err
	}
	plugin, err := l.claudeRolePlugin(view.ManagedRoles())
	if err != nil {
		return nil, err
	}
	if plugin == "" {
		return args, nil
	}
	return append([]string{"--plugin-dir", plugin}, args...), nil
}
