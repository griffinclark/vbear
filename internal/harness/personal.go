package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/griffinclark/vbear/internal/config"
	"gopkg.in/yaml.v3"
)

const PersonalMode = "personal"
const projectSkills = ".harness/skills"

type ScopedSkill struct {
	Name     string `json:"name"`
	Source   string `json:"source"`
	Content  string `json:"content"`
	Revision string `json:"revision"`
	location string
	// The name of its directory under skills/ in a RepositoryView.
	directory  string
	executable bool
	// Directories where the project keeps this skill again for another agent.
	copies []string
}

type RepositoryView struct {
	Path      string         `json:"path"`
	Primary   string         `json:"primary"`
	Skills    []ScopedSkill  `json:"skills"`
	Documents []DocumentInfo `json:"documents"`
	files     map[string]scopedDocument
	tree      documentTree
	// Native registrations from a legacy harness are handled separately during a
	// personal launch. Repository-owned additions retain their normal discovery.
	Legacy []string `json:"-"`
}

func (c Catalog) FindRepository(repo string) (Repository, bool) {
	for _, item := range c.Repositories {
		if repo == item.Path {
			return item, true
		}
	}
	return Repository{}, false
}

func (l Library) SelectPrimary(base, digest string) error {
	return l.writeCatalog(func(c *Catalog) error {
		if _, err := l.readPrimarySkills(digest); err != nil {
			return err
		}
		if c.Primary != base && c.Primary != digest {
			return ErrConflict
		}
		c.Primary = digest
		return nil
	})
}

var nativeSkills = []string{".agents/skills", ".claude/skills"}

// nativeSkillRoots returns the folders where a new project skill needs a link.
// When one of them is a link to the other, only the real folder needs one.
func (repo *repository) nativeSkillRoots() ([]string, error) {
	roots := []string{}
	for i, root := range nativeSkills {
		name, err := repo.location(root, false)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return nil, err
		case info.Mode()&fs.ModeSymlink != 0:
			if real, ok := repo.inside(root); real != nativeSkills[1-i] && (ok || !repo.linksTo(name, nativeSkills[1-i])) {
				return nil, fmt.Errorf("vbear can't add a skill through the link at %s", name)
			}
			continue
		case !info.IsDir():
			return nil, fmt.Errorf("expected a skills directory at %s", name)
		}
		roots = append(roots, root)
	}
	return roots, nil
}

// linksTo reports whether a link names a folder of this checkout that doesn't
// have to exist yet.
func (repo *repository) linksTo(link, rel string) bool {
	target, err := os.Readlink(link)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	return filepath.Clean(target) == filepath.Join(repo.root, filepath.FromSlash(rel))
}

// inside follows links and returns the real place of rel in this checkout. It
// reports false for a path that is missing or outside.
func (repo *repository) inside(rel string) (string, bool) {
	real, err := filepath.EvalSymlinks(filepath.Join(repo.root, filepath.FromSlash(rel)))
	if err != nil {
		return "", false
	}
	real, err = filepath.Rel(repo.root, real)
	real = filepath.ToSlash(real)
	return real, err == nil && safeRelative(real)
}

// Discover the skills that a project already has for its agents. Agents load
// them without vbear and are less strict about them, so one that vbear can't
// read is left to the agents. Only a name that the harness also uses is
// reported. Track physical directories to avoid cycles and repeated scans.
type skillDiscovery struct {
	repo    *repository
	view    *RepositoryView
	skills  map[string]ScopedSkill
	visited map[string]bool
	total   int
	clash   error
}

func (d *skillDiscovery) scan(dir, registration string) {
	if d.visited[dir] {
		return
	}
	d.visited[dir] = true
	entries, err := os.ReadDir(filepath.Join(d.repo.root, filepath.FromSlash(dir)))
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		source, isDir := path.Join(dir, name), entry.IsDir()
		if entry.Type()&fs.ModeSymlink != 0 {
			real, ok := d.repo.inside(source)
			if !ok {
				continue
			}
			info, err := os.Lstat(filepath.Join(d.repo.root, filepath.FromSlash(real)))
			if err != nil {
				continue
			}
			source, isDir = real, info.IsDir()
		}
		if isDir {
			d.scan(source, path.Join(registration, name))
		} else if name == "SKILL.md" {
			d.addDocument(source, path.Join(registration, name))
		}
	}
}

func (d *skillDiscovery) addDocument(source, alias string) {
	if strings.HasPrefix(source, harnessDir+"/skills/") {
		d.view.Legacy = append(d.view.Legacy, filepath.Join(d.repo.root, alias))
		return
	}
	doc, err := d.repo.read(source)
	if err != nil || doc.Kind != "file" || path.Base(source) != "SKILL.md" || d.total+len(doc.Data) > MaxBytes {
		return
	}
	location := path.Dir(source)
	folder := path.Base(location)
	if location == "." {
		folder = path.Base(path.Dir(alias))
	}
	name := projectSkillName(doc.Data, folder)
	if previous, ok := d.skills[name]; ok {
		// Projects often keep one copy of a skill for each agent.
		if previous.Source == "repository" {
			previous.copies = append(previous.copies, location)
			d.skills[name] = previous
		} else if d.clash == nil {
			d.clash = clash(fmt.Sprintf("your harness and this project both have a skill named %q, at %s and %s; rename one of the two", name, path.Join(previous.location, "SKILL.md"), source))
		}
		return
	}
	d.total += len(doc.Data)
	d.skills[name] = ScopedSkill{Name: name, Source: "repository", Content: doc.Data, Revision: checksum([]byte(doc.Data)), location: location, executable: doc.Mode&0111 != 0}
}

// A clash is an ErrConflict, but reloading doesn't solve it.
type clash string

func (c clash) Error() string        { return string(c) }
func (c clash) Is(target error) bool { return target == ErrConflict }

func differentCopies(one, other string) error {
	return clash(fmt.Sprintf("the project keeps this skill twice and the copies differ, at %s and %s; make them the same or edit them yourself", one, other))
}

func primarySkills(release Release) (map[string]ScopedSkill, error) {
	skills := map[string]ScopedSkill{}
	for _, file := range release.Files {
		if !strings.HasPrefix(file.Path, "skills/") || path.Base(file.Path) != "SKILL.md" {
			continue
		}
		location := path.Dir(file.Path)
		name, err := skillDocumentName(file.Content, path.Base(location))
		if err != nil {
			return nil, fmt.Errorf("primary %s: %w", file.Path, err)
		}
		if previous, ok := skills[name]; ok {
			return nil, clash(fmt.Sprintf("two skills in the harness are named %q, at %s and %s; rename one of the two", name, path.Join(previous.location, "SKILL.md"), file.Path))
		}
		skills[name] = ScopedSkill{Name: name, Source: "primary", Content: file.Content, Revision: checksum([]byte(file.Content)), location: location}
	}
	return skills, nil
}

func (l Library) readPrimarySkills(digest string) (map[string]ScopedSkill, error) {
	if digest == "" {
		return nil, errors.New("no harness yet; run vbear init to create one")
	}
	r, err := l.Read(digest)
	if err != nil {
		return nil, err
	}
	return primarySkills(r)
}

func (l Library) resolve(repo *repository, digest string) (RepositoryView, error) {
	if digest == "" {
		return RepositoryView{}, errors.New("select a primary harness first")
	}
	release, err := l.Read(digest)
	if err != nil {
		return RepositoryView{}, err
	}
	skills, err := primarySkills(release)
	if err != nil {
		return RepositoryView{}, err
	}
	view, err := repo.resolveSkills(digest, skills)
	if err == nil {
		err = repo.loadDocuments(&view, release)
	}
	return view, err
}

func (repo *repository) resolveSkills(digest string, primary map[string]ScopedSkill) (RepositoryView, error) {
	view := RepositoryView{Path: repo.root, Primary: digest, Skills: []ScopedSkill{}}
	skills := maps.Clone(primary)
	discovery := skillDiscovery{repo: repo, view: &view, skills: skills, visited: map[string]bool{}}
	for _, root := range nativeSkills {
		if real, ok := repo.inside(root); ok {
			discovery.scan(real, root)
		}
	}
	for _, skill := range skills {
		view.Skills = append(view.Skills, skill)
	}
	sort.Slice(view.Skills, func(i, j int) bool { return view.Skills[i].Name < view.Skills[j].Name })
	return view, discovery.clash
}

func validSkillName(name string) bool { return len(name) <= 64 && skillName.MatchString(name) }

type skillHeader struct {
	Name        *string
	Description string
}

// skillHeaderText returns the settings between the --- lines at the top.
func skillHeaderText(content string) (string, bool) {
	body, ok := strings.CutPrefix(strings.ReplaceAll(content, "\r\n", "\n"), "---\n")
	meta, _, end := strings.Cut(body, "\n---\n")
	if !end {
		meta, end = strings.CutSuffix(body, "\n---")
	}
	return meta, ok && end
}

// parseSkillHeader also returns the parts it could read when it fails.
func parseSkillHeader(content string) (skillHeader, error) {
	var header skillHeader
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) || len(content) > MaxBytes {
		return header, errors.New("expected a UTF-8 skill document of up to 8 MiB")
	}
	meta, ok := skillHeaderText(content)
	if !ok || yaml.Unmarshal([]byte(meta), &header) != nil || strings.TrimSpace(header.Description) == "" {
		return header, errors.New("SKILL.md requires YAML frontmatter with a description")
	}
	return header, nil
}

func skillDocumentName(content, fallback string) (string, error) {
	header, err := parseSkillHeader(content)
	if err != nil {
		return "", err
	}
	if header.Name == nil {
		return fallback, nil
	}
	name := strings.TrimSpace(*header.Name)
	if name == "" || strings.ContainsAny(name, "\x00\r\n") {
		return "", errors.New("SKILL.md requires a nonempty, single-line skill name")
	}
	return name, nil
}

// projectSkillName names a skill that the project wrote. Agents also accept one
// without a description or without any frontmatter.
func projectSkillName(content, fallback string) string {
	header, _ := parseSkillHeader(content)
	if header.Name != nil {
		if name := strings.TrimSpace(*header.Name); name != "" && !strings.ContainsAny(name, "\x00\r\n") {
			return name
		}
	}
	return fallback
}

func (l Library) View(dir string) (RepositoryView, error) {
	return l.viewWithLock(dir, config.AcquireLock)
}

func (l Library) viewWithLock(dir string, acquire func(string) (*config.Lock, error)) (RepositoryView, error) {
	c, err := l.Catalog()
	if err != nil {
		return RepositoryView{}, err
	}
	repo, err := openRepoWithLock(dir, acquire)
	if err != nil {
		return RepositoryView{}, err
	}
	defer repo.lock.Release()
	if err := repo.resumeSkill(); err != nil {
		return RepositoryView{}, err
	}
	return l.resolve(repo, c.Primary)
}

func (l Library) Register(dir string) (RepositoryView, error) {
	var view RepositoryView
	err := l.writeCatalog(func(c *Catalog) error {
		repo, err := openRepo(dir)
		if err != nil {
			return err
		}
		defer repo.lock.Release()
		if err := repo.resumeSkill(); err != nil {
			return err
		}
		view, err = l.resolve(repo, c.Primary)
		if err != nil {
			return err
		}
		for i, row := range c.Repositories {
			if row.Path == repo.root {
				c.Repositories[i].Mode = PersonalMode
				return nil
			}
		}
		c.Repositories = append(c.Repositories, Repository{Path: repo.root, Mode: PersonalMode})
		return nil
	})
	return view, err
}

// A separate, checkout-local journal leaves legacy installation and rollback
// history intact. A crash before the document write can leave only links to a
// missing skill. Recovery verifies every original/target before completing it.
type skillWrite struct {
	Name     string   `json:"name"`
	Location string   `json:"location"`
	Base     string   `json:"base"`
	Content  string   `json:"content"`
	Copies   []string `json:"copies,omitempty"`
}

// folder names a skill whose document doesn't. A document at the top of the
// project is linked from a folder with the skill's name.
func (tx skillWrite) folder() string {
	if tx.Location == "." {
		return tx.Name
	}
	return path.Base(tx.Location)
}

func (tx skillWrite) validate() error {
	for _, location := range append([]string{tx.Location}, tx.Copies...) {
		if !safeRelative(path.Join(location, "SKILL.md")) {
			return errors.New("invalid project skill location")
		}
	}
	fallback := ""
	if tx.Base == "" {
		if !validSkillName(tx.Name) || tx.Location != path.Join(projectSkills, tx.Name) {
			return errors.New("new repository skills require a lowercase skill slug of up to 64 characters")
		}
	} else {
		if !digestPattern.MatchString(tx.Base) {
			return errors.New("invalid project skill revision")
		}
		fallback = tx.folder()
	}
	name, err := skillDocumentName(tx.Content, fallback)
	if err != nil {
		return err
	}
	if name == "" || name != tx.Name {
		return fmt.Errorf("SKILL.md must declare the skill name %q", tx.Name)
	}
	return nil
}

func (repo *repository) resumeSkill() error {
	journal := filepath.Join(repo.store, "project-skill.pending.json")
	raw, err := readOptional(journal, MaxJSONBytes)
	if err != nil || raw == nil {
		return err
	}
	var tx skillWrite
	if err := json.Unmarshal(raw, &tx); err != nil {
		return err
	}
	if err := tx.validate(); err != nil {
		return err
	}
	docPath := path.Join(tx.Location, "SKILL.md")
	doc, err := repo.read(docPath)
	if err != nil {
		return err
	}
	if doc.Kind != "file" && doc.Kind != "" {
		return fmt.Errorf("invalid skill document at %s", docPath)
	}
	if (doc.Kind == "" && tx.Base != "") || (doc.Kind == "file" && doc.Data != tx.Content && checksum([]byte(doc.Data)) != tx.Base) {
		return fmt.Errorf("%w: project skill changed on disk", ErrConflict)
	}
	if tx.Base != "" && doc.Kind == "file" {
		if projectSkillName(doc.Data, tx.folder()) != tx.Name {
			return fmt.Errorf("project journal target %s no longer declares %q", docPath, tx.Name)
		}
	}
	if validSkillName(tx.Name) && tx.Location == path.Join(projectSkills, tx.Name) {
		roots, err := repo.nativeSkillRoots()
		if err != nil {
			return err
		}
		var missing []string
		want := fileImage{Kind: "link", Data: "../../" + tx.Location}
		for _, root := range roots {
			link := path.Join(root, tx.Name)
			img, err := repo.read(link)
			if err != nil {
				return err
			}
			switch {
			case img.Kind == "":
				missing = append(missing, link)
			case !sameImage(img, want):
				return fmt.Errorf("%w: a different skill already occupies %s", ErrConflict, link)
			}
		}
		for _, link := range missing {
			if err := repo.write(link, fileImage{}, want); err != nil {
				return err
			}
		}
	}
	for _, location := range tx.Copies {
		name := path.Join(location, "SKILL.md")
		copied, err := repo.read(name)
		if err != nil {
			return err
		}
		if copied.Kind == "file" && copied.Data != tx.Content && checksum([]byte(copied.Data)) == tx.Base {
			if err := repo.write(name, copied, regular(tx.Content, copied.Mode)); err != nil {
				return err
			}
		}
	}
	if doc.Kind == "" || doc.Data != tx.Content {
		mode := doc.Mode
		if doc.Kind == "" {
			mode = 0644
		}
		if err := repo.write(docPath, doc, regular(tx.Content, mode)); err != nil {
			return err
		}
	}
	return os.Remove(journal)
}

func (l Library) SaveSkill(dir, name, content, base string) (RepositoryView, error) {
	var view RepositoryView
	// Keep the selected primary stable until collision checks and the save complete.
	err := l.writeCatalog(func(c *Catalog) error {
		repo, err := openRepo(dir)
		if err != nil {
			return err
		}
		defer repo.lock.Release()
		row, ok := c.FindRepository(repo.root)
		if !ok || row.Mode != PersonalMode {
			return errors.New("register the repository to edit its additions")
		}
		if err := repo.resumeSkill(); err != nil {
			return err
		}
		view, err = l.resolve(repo, c.Primary)
		if err != nil {
			return err
		}
		if err := repo.writeSkill(view, name, content, base); err != nil {
			return err
		}
		view, err = l.resolve(repo, c.Primary)
		return err
	})
	return view, err
}

func (repo *repository) writeSkill(view RepositoryView, name, content, base string) error {
	target := path.Join(projectSkills, name)
	current := ""
	var copies []string
	total := len(content)
	for _, skill := range view.Skills {
		if skill.Name != name {
			if skill.Source == "repository" {
				total += len(skill.Content)
			}
			continue
		}
		if skill.Source != "repository" {
			return fmt.Errorf("%w: %s belongs to the primary harness", ErrConflict, name)
		}
		target, current, copies = skill.location, skill.Revision, skill.copies
	}
	if total > MaxBytes {
		return errors.New("project skill documents exceed 8 MiB")
	}
	if current != base {
		return fmt.Errorf("%w: reload the repository skill", ErrConflict)
	}
	tx := skillWrite{Name: name, Location: target, Base: base, Content: content, Copies: copies}
	if err := tx.validate(); err != nil {
		return err
	}
	for _, location := range copies {
		if img, err := repo.read(path.Join(location, "SKILL.md")); err != nil {
			return err
		} else if checksum([]byte(img.Data)) != base {
			return differentCopies(target, location)
		}
	}
	if current == "" {
		// A previously unregistered project document may contain human work.
		nameOnDisk, err := repo.location(target, false)
		if err != nil {
			return err
		}
		_, err = os.Lstat(nameOnDisk)
		if err == nil {
			return fmt.Errorf("%w: project skill already exists at %s", ErrConflict, target)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		roots, err := repo.nativeSkillRoots()
		if err != nil {
			return err
		}
		for _, root := range roots {
			img, err := repo.read(path.Join(root, name))
			if err != nil {
				return err
			}
			if img.Kind != "" {
				return fmt.Errorf("%w: a skill already occupies %s/%s", ErrConflict, root, name)
			}
		}
	}
	raw, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	if err := config.AtomicWrite(filepath.Join(repo.store, "project-skill.pending.json"), raw, 0600); err != nil {
		return err
	}
	if err := repo.resumeSkill(); err != nil {
		return err
	}

	return nil
}
