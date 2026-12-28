package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
	"gopkg.in/yaml.v3"
)

var rolePath = regexp.MustCompile(`^managed-subagents/([a-z0-9]+(?:-[a-z0-9]+)*)/role\.md$`)

func isRolePath(path string) bool { return rolePath.MatchString(path) }

type ManagedRole struct {
	Name string `json:"name"`
	DocumentInfo
	Purpose    string `json:"purpose"`
	Assignment string `json:"assignment"`
	content    string
}

func parseRole(file, content string) (ManagedRole, error) {
	var role ManagedRole
	match := rolePath.FindStringSubmatch(file)
	if match == nil || len(match[1]) > 64 {
		return role, errors.New("use managed-subagents/<lowercase-slug>/role.md with a slug of up to 64 characters")
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if !strings.HasPrefix(lines[0], "# ") || strings.TrimSpace(strings.TrimPrefix(lines[0], "# ")) == "" {
		return role, errors.New("a managed subagent needs a title starting with #")
	}
	sections := []string{"## Assignment", "## Allowed actions", "## Handoff"}
	blocks := make([][]string, 4)
	index, current := 0, 0
	fence := ""
	for _, line := range lines[1:] {
		title := strings.Trim(line, " \t")
		inFence := fence != ""
		if strings.HasPrefix(title, "```") || strings.HasPrefix(title, "~~~") {
			run := len(title) - len(strings.TrimLeft(title, title[:1]))
			if inFence && title[0] == fence[0] && run >= len(fence) && run == len(title) {
				fence = ""
			} else if !inFence {
				fence = title[:run]
			}
		}
		if !inFence && strings.HasPrefix(title, "## ") {
			next := slices.Index(sections, title)
			if next < 0 {
				current = -1
				continue
			}
			if next != index {
				return role, errors.New("expected Assignment, Allowed actions and Handoff sections in order")
			}
			index++
			current = index
		} else if current >= 0 {
			blocks[current] = append(blocks[current], line)
		}
	}
	for _, body := range blocks {
		if strings.TrimSpace(strings.Join(body, "\n")) == "" {
			return role, errors.New("supply the purpose, assignment, allowed actions and expected handoff for this role")
		}
	}
	role.Name = match[1]
	role.Purpose = strings.TrimSpace(strings.Join(blocks[0], "\n"))
	role.Assignment = strings.TrimSpace(strings.Join(blocks[1], "\n"))
	role.content = content
	return role, nil
}

func validateAuthoredRole(path, content string) error {
	parts := strings.Split(path, "/")
	if !strings.EqualFold(parts[0], "managed-subagents") || !strings.EqualFold(parts[len(parts)-1], "role.md") {
		return nil
	}
	_, err := parseRole(path, content)
	return err
}

func (view RepositoryView) ManagedRoles() []ManagedRole {
	roles := []ManagedRole{}
	for _, info := range view.Documents {
		if !isRolePath(info.Path) {
			continue
		}
		role, err := parseRole(info.Path, view.files[info.Path].Content)
		if err != nil {
			continue
		} // Historical releases remain readable as plain source.
		role.DocumentInfo = info
		roles = append(roles, role)
	}
	return roles
}

func validateNewRoles(previous, next Release) error {
	known := map[string]string{}
	for _, file := range previous.Files {
		known[file.Path] = file.Content
	}
	for _, file := range next.Files {
		if old, ok := known[file.Path]; ok && old == file.Content {
			continue
		}
		if err := validateAuthoredRole(file.Path, file.Content); err != nil {
			return fmt.Errorf("%s: %w", file.Path, err)
		}
	}
	return nil
}

// A separate immutable plugin exposes only generated role definitions. Raw
// harness files cannot supply provider frontmatter, hooks or MCP configuration.
func (l Library) claudeRolePlugin(roles []ManagedRole) (string, error) {
	if len(roles) == 0 {
		return "", nil
	}
	files := map[string]string{".claude-plugin/plugin.json": "{\"name\":\"vbear-roles\",\"description\":\"Managed subagents for this vbear harness\"}\n"}
	for _, role := range roles {
		header := struct {
			Name        string `yaml:"name"`
			Description string `yaml:"description"`
			Tools       string `yaml:"tools"`
		}{role.Name, role.Assignment, "Read, Glob, Grep"}
		raw, err := yaml.Marshal(header)
		if err != nil {
			return "", err
		}
		files["agents/"+role.Name+".md"] = "---\n" + string(raw) + "---\n\n" + role.content
	}
	return storePlugin(filepath.Join(l.Dir, "role-plugins"), files, nil)
}

// storePlugin keeps a generated Claude Code plugin in a folder of store that is
// named after its content, and checks that nothing in it changed. The targets of
// links are absolute.
func storePlugin(store string, files, links map[string]string) (string, error) {
	var manifest strings.Builder
	for _, entries := range []map[string]string{files, links} {
		for _, name := range sortedNames(entries) {
			manifest.WriteString(name)
			manifest.WriteByte(0)
			manifest.WriteString(checksum([]byte(entries[name])))
			manifest.WriteByte(0)
		}
	}
	if err := config.EnsurePrivateDir(store); err != nil {
		return "", err
	}
	root := filepath.Join(store, checksum([]byte(manifest.String())))
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		tmp, err := os.MkdirTemp(store, ".building-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		for _, entries := range []map[string]string{files, links} {
			for name, value := range entries {
				filename := filepath.Join(tmp, filepath.FromSlash(name))
				if err = os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
					return "", err
				}
				if _, isFile := files[name]; isFile {
					err = os.WriteFile(filename, []byte(value), 0600)
				} else {
					err = os.Symlink(value, filename)
				}
				if err != nil {
					return "", err
				}
			}
		}
		if err = os.Rename(tmp, root); err != nil {
			if _, statErr := os.Lstat(root); statErr != nil {
				return "", err
			}
		}
	} else if err != nil {
		return "", err
	}
	if err := config.CheckPrivatePath(root, true); err != nil {
		return "", err
	}
	folders := map[string]bool{".": true}
	for _, entries := range []map[string]string{files, links} {
		for name := range entries {
			for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
				folders[dir] = true
			}
		}
	}
	remaining := len(files) + len(links)
	err := filepath.WalkDir(root, func(filename string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, filename)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if e.IsDir() && folders[name] {
			return nil
		}
		if target, ok := links[name]; ok && e.Type()&fs.ModeSymlink != 0 {
			if now, err := os.Readlink(filename); err != nil || now != target {
				return fmt.Errorf("modified vbear plugin: %s", name)
			}
			remaining--
			return nil
		}
		expected, ok := files[name]
		if !ok || !e.Type().IsRegular() {
			return fmt.Errorf("unexpected entry in vbear plugin: %s", name)
		}
		data, err := config.ReadPinnedRegularFile(filename, int64(len(expected)))
		if err != nil || string(data) != expected {
			return fmt.Errorf("modified vbear plugin: %s", name)
		}
		remaining--
		return nil
	})
	if err != nil {
		return "", err
	}
	if remaining != 0 {
		return "", errors.New("vbear plugin is incomplete")
	}
	return root, nil
}
