package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
)

const agentPluginVersion = "2.2.0"

// Claude Code lists only skills a plugin ships as files, so each primary
// skill gets an entry point. The body defers to read_skill, which applies
// the checkout's pinned release and repository additions at use time.
const skillStubMarker = "<!-- vbear: generated skill entry -->"

const skillStubBody = `This is the ` + "`%[1]s`" + ` skill from the user's vbear harness. Before acting, call the vbear ` + "`read_skill`" + ` tool with name ` + "`%[1]s`" + ` and the absolute path of the current workspace, then follow the skill it returns exactly. The returned document reflects this repository's selected release and additions; do not work from this summary alone. If the read fails, report the concrete error.
`

const agentSkill = `---
name: harness
description: Use vbear to inspect the active harness and repository extension, read its rules, documents and skills, or run its tools for this project.
---

Use the vbear MCP tools with the absolute path of the current workspace. Start with ` + "`get_harness`" + ` unless session-start context already describes the harness for this workspace. It returns the primary or pinned release, the repository extension (project rules, skills, documents and tools stored in vbear for this repository) and the runnable tools.

Use ` + "`list_skills`" + ` and ` + "`read_skill`" + ` for workflows, ` + "`list_documents`" + ` and ` + "`read_document`" + ` for guidance (for example ` + "`project.md`" + `, ` + "`lifecycle.md`" + ` or ` + "`documents/...`" + `), and ` + "`list_tools`" + ` for tools. Run a tool from inside the checkout with ` + "`vbear tool NAME [ARGS]`" + `. A harness can have no tools, so check the list first. Harness tools are not files in the repository.

If no harness is selected, tell the user when that affects their request. If a harness read fails, report the concrete error. Ask before changing installation, synchronization, or release state unless the user has authorized the change.
`

// AgentSetup points the local Codex and Claude Code vbear plugins at binary
// for MCP and SessionStart, and returns the files it wrote.
func (l Library) AgentSetup(binary string) ([]string, error) {
	base := filepath.Join(filepath.Dir(l.Dir), "agent-integration")
	written := []string{}
	write := func(rel string, value any) error {
		name := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return err
		}
		var data []byte
		if s, ok := value.(string); ok {
			data = []byte(s)
		} else {
			var err error
			if data, err = json.MarshalIndent(value, "", "  "); err != nil {
				return err
			}
			data = append(data, '\n')
		}
		if err := config.AtomicWrite(name, data, 0644); err != nil {
			return err
		}
		written = append(written, name)
		return nil
	}
	stubs, err := l.claudeSkillStubs()
	if err != nil {
		return nil, err
	}
	// Claude Code caches a plugin by version, so a changed skill set needs a
	// new version string before claude plugin update copies it.
	claudeVersion := agentPluginVersion
	if len(stubs) > 0 {
		sum := sha256.New()
		for _, name := range sortedNames(stubs) {
			fmt.Fprintf(sum, "%d:%s%d:%s", len(name), name, len(stubs[name]), stubs[name])
		}
		claudeVersion += "+" + hex.EncodeToString(sum.Sum(nil))[:12]
	}
	setVersion := func(rel, version string, fallback map[string]any) error {
		manifest := fallback
		if data, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel))); err == nil {
			var existing map[string]any
			if json.Unmarshal(data, &existing) == nil && existing != nil {
				manifest = existing
			}
		}
		manifest["version"] = version
		return write(rel, manifest)
	}
	hook := func(args string) map[string]any {
		return map[string]any{"type": "command", "command": shellQuote(binary) + " harness hook" + args, "timeout": 10}
	}
	sessionStart := func(matcher string, hooks ...any) map[string]any {
		return map[string]any{"hooks": map[string]any{"SessionStart": []any{map[string]any{"matcher": matcher, "hooks": hooks}}}}
	}
	claudeHooks := []any{}
	for part := 1; part <= hookParts; part++ {
		claudeHooks = append(claudeHooks, hook(fmt.Sprintf(" --part %d", part)))
	}
	codexHook := hook("")
	codexHook["statusMessage"] = "Checking the local vbear harness"
	codexHook["additionalContextLimit"] = codexHookLimit
	steps := []func() error{
		func() error {
			return write("claude/.claude-plugin/marketplace.json", map[string]any{"name": "vbear-local", "owner": map[string]any{"name": "vbear"},
				"plugins": []any{map[string]any{"name": "vbear", "source": "./plugins/vbear"}}})
		},
		func() error {
			return write("claude/plugins/vbear/.mcp.json", map[string]any{"mcpServers": map[string]any{"harness": map[string]any{
				"type": "stdio", "command": binary, "args": []string{"harness", "mcp"}}}})
		},
		func() error {
			return write("claude/plugins/vbear/hooks/hooks.json", sessionStart("startup|clear", claudeHooks...))
		},
		func() error { return write("claude/plugins/vbear/skills/harness/SKILL.md", agentSkill) },
		func() error {
			for _, name := range sortedNames(stubs) {
				if err := write("claude/plugins/vbear/skills/"+name+"/SKILL.md", stubs[name]); err != nil {
					return err
				}
			}
			return removeStaleStubs(filepath.Join(base, "claude", "plugins", "vbear", "skills"), stubs)
		},
		func() error {
			return setVersion("claude/plugins/vbear/.claude-plugin/plugin.json", claudeVersion, map[string]any{
				"name": "vbear", "description": "Use the active vbear harness across local projects.", "author": map[string]any{"name": "vbear"}})
		},
		func() error {
			return write("codex/plugins/vbear/.mcp.json", map[string]any{"mcpServers": map[string]any{"vbear_harness": map[string]any{
				"command": binary, "args": []string{"harness", "mcp"}, "startup_timeout_sec": 10, "tool_timeout_sec": 20}}})
		},
		func() error {
			return write("codex/plugins/vbear/hooks/hooks.json", sessionStart("startup", codexHook))
		},
		func() error { return write("codex/plugins/vbear/skills/harness/SKILL.md", agentSkill) },
		func() error {
			return setVersion("codex/plugins/vbear/.codex-plugin/plugin.json", agentPluginVersion, map[string]any{
				"name": "vbear", "description": "Use your local vbear coding harness and repository guidance in Codex.",
				"skills": "./skills/", "mcpServers": "./.mcp.json", "hooks": "./hooks/hooks.json"})
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return written, err
		}
	}
	return written, nil
}

// refreshClaude lists the skills of a newly selected harness in Claude Code. It
// does nothing until the plugin is set up. A mark stays until Claude Code has
// the change, so the next change to the library tries again.
func (l Library) refreshClaude(changed bool) error {
	pending := filepath.Join(l.Dir, "claude-refresh.pending")
	unfinished := func() bool { _, err := os.Stat(pending); return err == nil }
	if !changed && !unfinished() {
		return nil
	}
	plugin := filepath.Join(filepath.Dir(l.Dir), "agent-integration", "claude", "plugins", "vbear")
	if _, err := os.Stat(filepath.Join(plugin, ".mcp.json")); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	lock, err := l.lockClaude()
	if err != nil {
		return err
	}
	defer lock.Release()
	data, err := os.ReadFile(filepath.Join(plugin, ".mcp.json"))
	if err != nil {
		return err
	}
	var setup struct {
		Servers map[string]struct{ Command string } `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &setup); err != nil {
		return err
	}
	manifest := filepath.Join(plugin, ".claude-plugin", "plugin.json")
	before, _ := os.ReadFile(manifest)
	retry := unfinished()
	if err := config.AtomicWrite(pending, nil, 0600); err != nil {
		return err
	}
	if _, err := l.AgentSetup(setup.Servers["harness"].Command); err != nil {
		return err
	}
	after, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	if retry || !bytes.Equal(before, after) {
		connected, err := claudeConnected()
		if err == nil && connected {
			err = claudePluginCommand("update", claudePlugin)
		}
		if err != nil {
			return err
		}
	}
	return os.Remove(pending)
}

// lockClaude keeps two chats from writing the plugin at once. The last one
// writes the skills of the harness that is in use by then.
func (l Library) lockClaude() (*config.Lock, error) {
	ctx, cancel := context.WithTimeout(context.Background(), claudeWait)
	defer cancel()
	return config.AcquireLockContext(ctx, filepath.Join(l.Dir, "claude.lock"), 0)
}

// claudeSkillStubs maps each primary skill name to its Claude entry point.
// Without a primary harness there are none; the generic skill still applies.
func (l Library) claudeSkillStubs() (map[string]string, error) {
	stubs := map[string]string{}
	c, err := l.Catalog()
	if err != nil || c.Primary == "" {
		return stubs, err
	}
	skills, err := l.readPrimarySkills(c.Primary)
	if err != nil {
		return nil, err
	}
	for name, skill := range skills {
		// The generic entry owns "harness"; directory names must be safe.
		if name == "harness" || !validSkillName(name) {
			continue
		}
		if stubs[name], err = claudeSkillStub(skill.Content, name, fmt.Sprintf(skillStubBody, name)); err != nil {
			return nil, fmt.Errorf("primary skill %s: %w", name, err)
		}
	}
	return stubs, nil
}

// claudeSkillStub returns an entry with the name and description of a skill and
// nothing else that its author wrote.
func claudeSkillStub(content, name, body string) (string, error) {
	header, err := parseSkillHeader(content)
	if err != nil {
		return "", err
	}
	// A reader that ends the settings at any --- would take the rest of the
	// description for the text of the skill, where commands run. So the settings
	// have no two hyphens in a row.
	line := func(key, value string) string {
		// YAML has no raw form for these characters.
		value = strings.Map(func(r rune) rune {
			if r == 0x7f || r >= 0x80 && r < 0xa0 && r != 0x85 || r == 0xfffe || r == 0xffff {
				return -1
			}
			return r
		}, value)
		quoted := tomlString(strings.Join(strings.Fields(value), " "))
		return key + ": " + strings.ReplaceAll(quoted, "--", `-\x2d`) + "\n"
	}
	return "---\n" + line("name", name) + line("description", header.Description) + "---\n\n" + skillStubMarker + "\n\n" + body, nil
}

// removeStaleStubs deletes generated entries for skills no longer in the
// primary harness. Directories without the marker are never touched.
func removeStaleStubs(dir string, keep map[string]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || name == "harness" || keep[name] != "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name, "SKILL.md"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if strings.Contains(string(data), skillStubMarker) {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func shellQuote(s string) string {
	out := "'"
	for _, r := range s {
		if r == '\'' {
			out += `'\''`
		} else {
			out += string(r)
		}
	}
	return out + "'"
}
