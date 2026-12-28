// A personal launch reads the user's primary from private, immutable storage.
// The checkout retains its installation receipt and its own source files.
package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/griffinclark/vbear/internal/config"
)

func (l Library) PersonalLaunch(ctx context.Context, dir, provider string, args []string) (Release, string, []string, error) {
	// Concurrent launches share the checkout recovery lock and the user
	// catalog. Wait for their short critical sections before starting the agent.
	acquire := func(path string) (*config.Lock, error) {
		wait, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return config.AcquireLockContext(wait, path, 0)
	}
	view, err := l.viewWithLock(dir, acquire)
	if err != nil {
		return Release{}, "", nil, err
	}
	r, err := l.Read(view.Primary)
	if err != nil {
		return r, "", nil, err
	}
	if provider != "codex" && provider != "claude" {
		return r, "", nil, errors.New("unsupported coding agent")
	}
	root, err := l.materializePrimary(view.Primary, r)
	if err != nil {
		return r, "", nil, err
	}
	file := filepath.Join(root, "files", "AGENTS.md")
	router := fmt.Sprintf("The user selected the vbear primary harness at %q for this repository. Read this user-provided AGENTS.md and resolve its supporting files from its directory. Apply repository-owned instructions and skills from the working checkout. For the portable harness use this selected edition, including when the checkout retains an older .agent-harness installation. Resolve project.md, project.json, local work records and checkout commands in the working repository. Use its own AGENTS.md and project instructions where a generated adapter is absent.", file)
	roles := view.ManagedRoles()
	router += " For repository-owned guides, tools and other files, use vbear harness document REPOSITORY FILE. List managed roles with vbear harness roles REPOSITORY and read the exact approved source with vbear harness role REPOSITORY NAME. When delegating, use only available host capabilities, keep the published allowed actions and return the specified handoff. " + projectContextRequest
	if provider == "claude" {
		router += " Invoke primary skills by their qualified vbear-primary:<skill> names. Use the project's own skills for repository additions."
		skills, err := l.claudeSkillPlugin(root, r)
		if err != nil {
			return r, "", nil, err
		}
		opts := []string{"--plugin-dir", skills, "--append-system-prompt", router}
		if len(roles) > 0 {
			plugin, err := l.claudeRolePlugin(roles)
			if err != nil {
				return r, "", nil, err
			}
			opts = append(opts, "--plugin-dir", plugin)
		}
		launch, err := claudePersonalArgs(view, opts, args)
		return r, view.Primary, launch, err
	}

	// The native catalog can contain both a legacy repo registration and a
	// user registration with the same name. Disable only the old repo paths in
	// this process, preserving settings assembled by Codex for this checkout.
	launch, err := parseCodexLaunchArgs(args, true)
	if err != nil {
		return r, "", nil, err
	}
	settings, err := readCodexSettings(view.Path, launch)
	if err != nil {
		return r, "", nil, err
	}
	overrides := []string{"-c", "developer_instructions=" + tomlString(strings.TrimSpace(settings.Instructions+"\n\n"+router))}
	value, err := codexSkillSelection(settings.Skills.Config, view.Legacy)
	if err != nil {
		return r, "", nil, err
	}
	overrides = append(overrides, "-c", "skills.config="+value)
	lease, err := acquire(filepath.Join(l.Dir, "catalog.lock"))
	if err != nil {
		return r, "", nil, err
	}
	defer lease.Release()
	now, err := l.Catalog()
	if err != nil {
		return r, "", nil, err
	}
	if now.Primary != view.Primary {
		return r, "", nil, ErrConflict
	}
	if err := l.exposePrimary(root); err != nil {
		return r, "", nil, err
	}
	return r, view.Primary, append(overrides, launch.forwarded...), nil
}

// Claude qualifies plugin skills by plugin name. Hide superseded checkout
// commands on versions supporting skillOverrides and deny model invocation
// of their unqualified names on earlier versions as well.
func claudePersonalArgs(view RepositoryView, provider, args []string) ([]string, error) {
	overrides := map[string]string{}
	for _, alias := range view.Legacy {
		rel, err := filepath.Rel(filepath.Join(view.Path, ".agents", "skills"), alias)
		claudePath := alias
		if err == nil && safeRelative(filepath.ToSlash(rel)) {
			claudePath = filepath.Join(view.Path, ".claude", "skills", rel)
		}
		target, err := filepath.EvalSymlinks(claudePath)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		rel, err = filepath.Rel(filepath.Join(view.Path, harnessDir, "skills"), target)
		if err != nil || !safeRelative(filepath.ToSlash(rel)) || filepath.Base(rel) != "SKILL.md" {
			// A separate Claude registration can be a repository-owned addition.
			continue
		}
		data, err := config.ReadPinnedRegularFile(target, int64(MaxBytes))
		if err != nil {
			return nil, err
		}
		dirName := filepath.Base(filepath.Dir(claudePath))
		for _, name := range []string{dirName, projectSkillName(string(data), dirName)} {
			if !validSkillName(name) {
				return nil, fmt.Errorf("cannot isolate the legacy Claude command %q at %s", name, claudePath)
			}
			overrides[name] = "off"
		}
	}
	if len(overrides) == 0 {
		return append(provider, args...), nil
	}
	for _, skill := range view.Skills {
		if skill.Source == "repository" && overrides[skill.Name] != "" {
			return nil, fmt.Errorf("remove the superseded Claude registration for %q so Claude can load the repository's addition", skill.Name)
		}
	}
	var rules []string
	for _, name := range sortedNames(overrides) {
		rules = append(rules, "Skill("+name+")", "Skill("+name+" *)")
	}
	// Preserve an explicit settings document and the caller's deny rules.
	// Include these rules in their existing option when provided, since
	// Claude's argument parser can replace a repeated variadic option.
	denyAt, customSettings := -1, false
	for i, arg := range args {
		if arg == "--" {
			break
		}
		flag, _, _ := strings.Cut(arg, "=")
		switch flag {
		case "--disallowedTools", "--disallowed-tools":
			denyAt = i
		case "--settings":
			customSettings = true
		}
	}
	if !customSettings {
		settings, err := json.Marshal(map[string]any{"skillOverrides": overrides, "permissions": map[string]any{"deny": rules}})
		if err != nil {
			return nil, err
		}
		return append(append([]string{"--settings", string(settings)}, provider...), args...), nil
	}
	if denyAt < 0 {
		// A provider flag terminates the variadic option before any user prompt.
		opts := append([]string{"--disallowedTools"}, rules...)
		return append(append(opts, provider...), args...), nil
	}
	opts := append(provider, args[:denyAt]...)
	flag, values, inline := strings.Cut(args[denyAt], "=")
	if inline {
		opts = append(opts, flag+"="+values+","+strings.Join(rules, ","))
	} else {
		opts = append(opts, flag)
		opts = append(opts, rules...)
	}
	return append(opts, args[denyAt+1:]...), nil
}

// PinnedCodexArgs keeps the registered repository's release active when the
// same user also exposes a personal edition. Change only this process and
// only file paths from the immutable projection managed by this library.
func (l Library) PinnedCodexArgs(dir string, args []string) ([]string, error) {
	home, err := codexHome()
	if err != nil {
		return nil, err
	}
	link := filepath.Join(home, "skills", "vbear-primary")
	info, err := os.Lstat(link)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && info.Mode()&fs.ModeSymlink == 0) {
		return args, nil
	}
	if err != nil {
		return nil, err
	}
	target, err := os.Readlink(link)
	if err != nil {
		return nil, err
	}
	digest := l.projectedCodexDigest(target)
	if digest == "" {
		return args, nil
	}
	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		return args, nil
	} else if err != nil {
		return nil, err
	}
	release, err := l.Read(digest)
	if err != nil {
		return nil, err
	}
	if err := verifyRuntime(filepath.Dir(filepath.Dir(target)), release); err != nil {
		return nil, err
	}
	var exclude []string
	for _, f := range release.Files {
		if strings.HasPrefix(f.Path, "skills/") && filepath.Base(f.Path) == "SKILL.md" {
			exclude = append(exclude, filepath.Join(filepath.Dir(target), filepath.FromSlash(f.Path)))
		}
	}
	if len(exclude) == 0 {
		return args, nil
	}
	launch, err := parseCodexLaunchArgs(args, false)
	if err != nil {
		return nil, err
	}
	settings, err := readCodexSettings(dir, launch)
	if err != nil {
		return nil, err
	}
	selectors, err := codexSkillSelection(settings.Skills.Config, exclude)
	if err != nil {
		return nil, err
	}
	overrides := append(launch.leading, "-c", "skills.config="+selectors)
	return append(overrides, launch.forwarded...), nil
}

// Only absolute links to this private library's digest-addressed projections
// are owned by vbear. A similarly named user skill remains independent.
func (l Library) projectedCodexDigest(target string) string {
	if !filepath.IsAbs(target) {
		return ""
	}
	store, err := filepath.Abs(filepath.Join(l.Dir, "personal-runtime"))
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(store, target)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if err != nil || len(parts) != 3 || !digestPattern.MatchString(parts[0]) || parts[1] != "files" || parts[2] != "skills" {
		return ""
	}
	return parts[0]
}

func (l Library) materializePrimary(digest string, release Release) (string, error) {
	store, err := filepath.Abs(filepath.Join(l.Dir, "personal-runtime"))
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(store, 0700); err != nil {
		return "", err
	}
	root := filepath.Join(store, digest)
	if _, err = os.Lstat(root); err == nil {
		return root, verifyRuntime(root, release)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	tmp, err := os.MkdirTemp(store, ".building-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	// The Claude plugin exposes skills only. Other files in a portable release
	// must never become implicitly enabled provider hooks, plugins or commands.
	for _, sub := range []string{"files/skills", "claude/.claude-plugin"} {
		if err = os.MkdirAll(filepath.Join(tmp, sub), 0700); err != nil {
			return "", err
		}
	}
	for _, f := range release.Files {
		path := filepath.Join(tmp, "files", filepath.FromSlash(f.Path))
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return "", err
		}
		mode := fs.FileMode(0600)
		if f.Executable {
			mode = 0700
		}
		if err = os.WriteFile(path, []byte(f.Content), mode); err != nil {
			return "", err
		}
	}
	if err = os.WriteFile(filepath.Join(tmp, "claude", ".claude-plugin", "plugin.json"), []byte(personalPluginManifest), 0600); err != nil {
		return "", err
	}
	if err = os.Symlink(filepath.Join("..", "files", "skills"), filepath.Join(tmp, "claude", "skills")); err != nil {
		return "", err
	}
	if err = os.Rename(tmp, root); err != nil {
		if _, statErr := os.Lstat(root); statErr != nil {
			return "", err
		}
	}
	return root, verifyRuntime(root, release)
}

// claudeSkillPlugin returns the folder from which Claude Code loads the primary
// skills. Claude Code runs commands and grants tools that a SKILL.md asks for as
// it loads one. So a skill that came from a file gets an entry with only its name
// and description, which sends the agent to the text. Your own skills are linked.
func (l Library) claudeSkillPlugin(root string, release Release) (string, error) {
	added := skillsFromFiles(release.Files)
	if len(added) == 0 {
		return filepath.Join(root, "claude"), nil
	}
	files, links := map[string]string{".claude-plugin/plugin.json": personalPluginManifest}, map[string]string{}
	for _, f := range release.Files {
		parts := strings.Split(f.Path, "/")
		if len(parts) < 2 || parts[0] != "skills" {
			continue
		}
		source := filepath.Join(root, "files", "skills", parts[1])
		if !added[parts[1]] {
			links["skills/"+parts[1]] = source
		} else if len(parts) == 3 && parts[2] == "SKILL.md" {
			stub, err := claudeSkillStub(f.Content, parts[1], fmt.Sprintf(launchedStubBody, parts[1], filepath.Join(source, "SKILL.md")))
			if err != nil {
				return "", fmt.Errorf("primary skill %s: %w", parts[1], err)
			}
			files["skills/"+parts[1]+"/SKILL.md"] = stub
		}
	}
	return storePlugin(filepath.Join(l.Dir, "skill-plugins"), files, links)
}

const launchedStubBody = "This is the `%[1]s` skill from the user's vbear harness. Before acting, read `%[2]s` and follow it. Its supporting files are in the same folder. If the read fails, report the concrete error.\n"

// skillsFromFiles names the skills that came from a file, which someone else
// may have written.
func skillsFromFiles(files []File) map[string]bool {
	names := map[string]bool{}
	for _, f := range files {
		if isSkillSource(f.Path) {
			names[strings.Split(f.Path, "/")[1]] = true
		}
	}
	return names
}

const personalPluginManifest = "{\"name\":\"vbear-primary\",\"description\":\"Skills from the selected vbear primary harness\"}\n"

func verifyRuntime(root string, release Release) error {
	expected := map[string]File{"claude/.claude-plugin/plugin.json": {Content: personalPluginManifest}}
	for _, file := range release.Files {
		expected["files/"+file.Path] = file
	}
	linkFound := false
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "claude/skills" {
			value, err := os.Readlink(path)
			if err != nil || filepath.ToSlash(value) != "../files/skills" {
				return errors.New("modified primary plugin skill directory")
			}
			linkFound = true
			return nil
		}
		want, ok := expected[rel]
		if !ok || !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected personal runtime entry %s", rel)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() != int64(len(want.Content)) || (runtime.GOOS != "windows" && (info.Mode().Perm()&0111 != 0) != want.Executable) {
			return fmt.Errorf("modified personal runtime file %s", rel)
		}
		data, err := config.ReadPinnedRegularFile(path, int64(MaxBytes))
		if err != nil {
			return err
		}
		if string(data) != want.Content {
			return fmt.Errorf("modified personal runtime file %s", rel)
		}
		delete(expected, rel)
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) > 0 || !linkFound {
		return errors.New("incomplete personal harness runtime")
	}
	return nil
}

// Codex scans nested packages in its native user skill root. Replace only
// this library's link. Other user skills, or a same-named unmanaged entry,
// are never replaced. No release files are copied into a shared checkout.
func (l Library) exposePrimary(root string) error {
	home, err := codexHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, "skills")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := config.AcquireLockRecoveringDeadOwner(filepath.Join(dir, ".vbear-primary.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	dest := filepath.Join(dir, "vbear-primary")
	target := filepath.Join(root, "files", "skills")
	previous, err := os.Readlink(dest)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Symlink(target, dest)
	}
	if err != nil {
		return fmt.Errorf("preserve existing Codex skill entry %s: %w", dest, err)
	}
	if previous == target {
		return nil
	}
	if l.projectedCodexDigest(previous) == "" {
		return fmt.Errorf("preserve unmanaged Codex skill link %s", dest)
	}
	tmp, err := os.MkdirTemp(dir, ".vbear-primary-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	link := filepath.Join(tmp, "link")
	if err = os.Symlink(target, link); err != nil {
		return err
	}
	return os.Rename(link, dest)
}

type codexSkillSetting struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
}

type personalCodexSettings struct {
	Instructions string `json:"developer_instructions"`
	Skills       struct {
		Config []codexSkillSetting `json:"config"`
	} `json:"skills"`
}

func tomlString(s string) string { b, _ := json.Marshal(s); return string(b) }

func codexSkillSelection(current []codexSkillSetting, legacy []string) (string, error) {
	disabled := map[string]bool{}
	for _, path := range legacy {
		real, err := filepath.EvalSymlinks(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		disabled[real] = true
	}
	list := make([]string, 0, len(current)+len(disabled))
	for _, item := range current {
		if item.Path != "" {
			real, err := filepath.EvalSymlinks(item.Path)
			if disabled[item.Path] || (err == nil && disabled[real]) {
				continue
			}
		}
		fields := []string{fmt.Sprintf("enabled=%t", item.Enabled)}
		if item.Name != "" {
			fields = append(fields, "name="+tomlString(item.Name))
		}
		if item.Path != "" {
			fields = append(fields, "path="+tomlString(item.Path))
		}
		if len(fields) == 1 {
			return "", errors.New("unrecognized Codex skill selector")
		}
		list = append(list, "{"+strings.Join(fields, ",")+"}")
	}
	paths := make([]string, 0, len(disabled))
	for p := range disabled {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		list = append(list, "{path="+tomlString(p)+",enabled=false}")
	}
	return "[" + strings.Join(list, ",") + "]", nil
}

// Ask the provider for its merged settings, so disabled skills and existing
// developer instructions survive selection of a primary. No config is logged.
func readCodexSettings(dir string, launch codexLaunchArgs) (personalCodexSettings, error) {
	var settings personalCodexSettings
	if launch.ignoreUser && len(launch.probe) == 0 {
		return settings, nil
	}
	var err error
	probeHome := ""
	if launch.ignoreUser {
		probeHome, err = os.MkdirTemp("", "vbear-codex-config-")
		if err != nil {
			return settings, err
		}
		defer os.RemoveAll(probeHome)
	}
	err = codexRPCInHome(dir, probeHome, launch.probe, func(call codexCall) error {
		var result struct{ Config personalCodexSettings }
		if err := call("config/read", map[string]string{"cwd": dir}, &result); err != nil {
			return err
		}
		settings = result.Config
		return nil
	})
	return settings, err
}
