package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeRemote(t *testing.T) {
	want := "github.com/owner/repo"
	for _, remote := range []string{
		"git@github.com:Owner/Repo.git",
		"https://github.com/owner/repo.git",
		"https://user:token@github.com/owner/repo/",
		"ssh://git@github.com:22/owner/repo.git",
		"github.com:owner/repo",
	} {
		got, err := NormalizeRemote(remote + "\n")
		if err != nil || got != want {
			t.Fatalf("NormalizeRemote(%q) = %q, %v", remote, got, err)
		}
	}
	for _, bad := range []string{"", "/local/path", "https://github.com", "git@host:../escape"} {
		if got, err := NormalizeRemote(bad); err == nil {
			t.Fatalf("accepted %q as %q", bad, got)
		}
	}
}

func testExtension(version string) Extension {
	return Extension{Repository: "github.com/owner/repo", Version: version, Files: []File{
		{Path: "project.md", Content: "# Project rules " + version},
		{Path: "project.json", Content: `{"work_record":{"backend":"github"}}`},
		{Path: "skills/file-bug/SKILL.md", Content: "---\nname: file-bug\ndescription: File bugs.\n---\nFile it."},
		{Path: "skills/check-results/SKILL.md", Content: "---\nname: check-results\ndescription: Repo override.\n---\nRepository check."},
		{Path: "documents/rules.md", Content: "Repository rules."},
		{Path: "tools/greet.py", Content: "import os, sys\nprint('py', os.environ['HARNESS_PROJECT_ROOT'] != '', *sys.argv[1:])\n"},
		{Path: "tools/notes.md", Content: "Not a tool."},
		{Path: "tools/hello", Content: "#!/bin/sh\nprintf '%s|%s|%s|%s\\n' \"$HARNESS_PROJECT_ROOT\" \"$HARNESS_CONFIG_DIR\" \"$HARNESS_STATE_DIR\" \"$*\"\nexit 3\n", Executable: true},
	}}
}

func TestExtensionValidation(t *testing.T) {
	for _, p := range []string{"state/bugs.sqlite", "AGENTS.md", "skills", ".hidden/x", "documents/../x", "tools/key.pem"} {
		e := testExtension("1")
		e.Files = append(e.Files, File{Path: p, Content: "x"})
		if _, err := e.Digest(); err == nil {
			t.Fatalf("accepted extension path %q", p)
		}
	}
	e := testExtension("1")
	e.Repository = "not a repo"
	if _, err := e.Digest(); err == nil {
		t.Fatal("accepted invalid repository identity")
	}
}

func TestExtensionStorageAndBase(t *testing.T) {
	l := fixtureLibrary(t)
	first, err := l.SaveExtension(testExtension("1"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.SaveExtension(testExtension("2"), ""); err == nil {
		t.Fatal("replaced a selected extension without its base")
	}
	if _, err := l.SaveExtension(testExtension("2"), strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted a stale base")
	}
	second, err := l.SaveExtension(testExtension("2"), first)
	if err != nil {
		t.Fatal(err)
	}
	ext, digest, err := l.SelectedExtension("github.com/owner/repo")
	if err != nil || digest != second || ext.Version != "2" {
		t.Fatalf("selected %v %s %v", ext, digest, err)
	}
	// The previous bundle stays readable for rollback.
	if _, err := l.ReadExtension("github.com/owner/repo", first); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := WriteExtensionDirectory(*ext, dir); err != nil {
		t.Fatal(err)
	}
	again, err := ExtensionFromDirectory(ext.Repository, ext.Version, dir)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := again.Digest(); d != second {
		t.Fatalf("directory round trip changed digest %s != %s", d, second)
	}
}

func extensionCheckout(t *testing.T, l Library) (string, string) {
	t.Helper()
	r, digest := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	repo := receivingRepo(t)
	gitTest(t, repo, "remote", "add", "origin", "git@github.com:Owner/Repo.git")
	if _, err := l.SaveExtension(testExtension("1"), ""); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "apps", "web")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	return repo, digest
}

func TestSelectionMergesRepositoryExtension(t *testing.T) {
	l := fixtureLibrary(t)
	repo, digest := extensionCheckout(t, l)
	sel, err := l.Select(filepath.Join(repo, "apps", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if sel.Digest != digest || sel.Mode != PersonalMode || sel.Repository != "github.com/owner/repo" || sel.Extension == nil {
		t.Fatalf("unexpected selection %+v", sel)
	}
	skills := sel.Skills()
	if skills["file-bug"] != "repository" || skills["check-results"] != "repository" {
		t.Fatalf("skills %v", skills)
	}
	if got := sel.Files()["skills/check-results/SKILL.md"].Content; !strings.Contains(got, "Repository check") {
		t.Fatalf("repository skill did not override primary: %q", got)
	}
	tools := sel.Tools()
	if tools["bug"] != "primary" || tools["hello"] != "repository" || tools["greet.py"] != "repository" || tools["notes.md"] != "" {
		t.Fatalf("tools %v", tools)
	}
}

func TestToolCommandEnvironmentAndExitStatus(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	sel, err := l.Select(filepath.Join(repo, "apps", "web"))
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := l.ToolCommand(sel, "hello", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	var exit *exec.ExitError
	if !errorsAs(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("expected exit 3, got %v", err)
	}
	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	root, _ := filepath.EvalSymlinks(repo)
	state, _ := l.StateDir("github.com/owner/repo")
	if len(parts) != 4 || parts[0] != root || !strings.Contains(parts[1], "tool-runtime") || parts[2] != state || parts[3] != "a b" {
		t.Fatalf("unexpected tool environment %q", out)
	}
	if data, err := os.ReadFile(filepath.Join(parts[1], "project.json")); err != nil || !strings.Contains(string(data), "github") {
		t.Fatalf("config dir lacks project.json: %v", err)
	}
	if info, err := os.Stat(state); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("state dir %v %v", info, err)
	}
	// A tampered runtime copy is rebuilt rather than executed.
	tampered := filepath.Join(parts[1], "tools", "hello")
	if err := os.WriteFile(tampered, []byte("#!/bin/sh\necho tampered\n"), 0700); err == nil {
		t.Fatal("runtime copy is writable")
	}
	if err := os.Chmod(tampered, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tampered, []byte("#!/bin/sh\necho tampered\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd, err = l.ToolCommand(sel, "hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ = cmd.Output()
	if strings.Contains(string(out), "tampered") {
		t.Fatal("ran a tampered runtime copy")
	}
	cmd, err = l.ToolCommand(sel, "greet.py", []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if out, err = cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "py True x" {
		t.Fatalf("python tool %q %v", out, err)
	}
	if _, err := l.ToolCommand(sel, "missing", nil); err == nil || !strings.Contains(err.Error(), "available: bug, greet.py, hello") {
		t.Fatalf("unexpected unknown tool error %v", err)
	}
}

func errorsAs(err error, target **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError)
	if ok {
		*target = e
	}
	return ok
}

func mcpExchange(t *testing.T, l Library, requests ...map[string]any) []map[string]any {
	t.Helper()
	var in bytes.Buffer
	for _, r := range requests {
		data, _ := json.Marshal(r)
		in.Write(append(data, '\n'))
	}
	var out bytes.Buffer
	if err := l.ServeAgentMCP(&in, &out); err != nil {
		t.Fatal(err)
	}
	var replies []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var reply map[string]any
		if err := json.Unmarshal([]byte(line), &reply); err != nil {
			t.Fatalf("invalid reply %q", line)
		}
		replies = append(replies, reply)
	}
	return replies
}

func call(id int, name string, args map[string]any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}
}

func TestAgentMCPServesExtension(t *testing.T) {
	l := fixtureLibrary(t)
	repo, digest := extensionCheckout(t, l)
	ws := filepath.Join(repo, "apps", "web")
	replies := mcpExchange(t, l,
		map[string]any{"jsonrpc": "2.0", "id": 0, "method": "tools/list"},
		map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18"}},
		map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"},
		map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
		call(3, "get_harness", map[string]any{"workspace": ws}),
		call(4, "read_document", map[string]any{"workspace": ws, "path": "project.md", "digest": digest}),
		call(5, "list_skills", map[string]any{"workspace": ws}),
		call(6, "read_document", map[string]any{"workspace": ws, "path": "../secret"}),
		call(7, "list_tools", map[string]any{"workspace": ws, "digest": strings.Repeat("a", 64)}),
		call(8, "get_harness", map[string]any{"workspace": "relative"}),
	)
	if len(replies) != 9 {
		t.Fatalf("expected 9 replies, got %d: %v", len(replies), replies)
	}
	if replies[0]["error"] == nil {
		t.Fatal("served tools before initialize")
	}
	tools := replies[2]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("tools/list returned %d tools", len(tools))
	}
	structured := func(i int) map[string]any {
		result := replies[i]["result"].(map[string]any)
		if result["isError"] == true {
			t.Fatalf("reply %d failed: %v", i, result)
		}
		return result["structuredContent"].(map[string]any)
	}
	h := structured(3)
	if h["project_instructions"] != "# Project rules 1" || h["repository"].(map[string]any)["id"] != "github.com/owner/repo" {
		t.Fatalf("get_harness %v", h)
	}
	if d := structured(4); d["content"] != "# Project rules 1" || d["source"] != "repository" {
		t.Fatalf("read_document %v", d)
	}
	if s := structured(5); !strings.Contains(strings.Join(toStrings(s["repository_skills"]), ","), "file-bug") {
		t.Fatalf("list_skills %v", s)
	}
	for _, i := range []int{6, 7, 8} {
		if replies[i]["result"].(map[string]any)["isError"] != true {
			t.Fatalf("reply %d should fail: %v", i, replies[i])
		}
	}
}

func toStrings(v any) []string {
	out := []string{}
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestAgentHookIncludesProjectRulesAndTools(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	var out bytes.Buffer
	in := strings.NewReader(`{"hook_event_name":"SessionStart","cwd":"` + repo + `"}` + "\n")
	if err := l.ServeAgentHook(in, &out, 0); err != nil {
		t.Fatal(err)
	}
	var reply map[string]map[string]string
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	ctx := reply["hookSpecificOutput"]["additionalContext"]
	for _, want := range []string{"Repository extension: github.com/owner/repo", "vbear tool NAME", "bug, greet.py, hello", "read_document path project.md", "Use the project lifecycle."} {
		if !strings.Contains(ctx, want) {
			t.Fatalf("hook context lacks %q:\n%s", want, ctx)
		}
	}
	if strings.Contains(ctx, "# Project rules 1") {
		t.Fatal("hook context inlines project rules; it should point to read_document")
	}
}

func TestSplitContextKeepsEveryByteUntilTheLastPart(t *testing.T) {
	for name, text := range map[string]string{
		"short":      "Rules.",
		"one part":   strings.Repeat("x", hookPartSize),
		"paragraphs": strings.Repeat(strings.Repeat("word ", 90)+"\n\n", 60),
		"lines":      strings.Repeat(strings.Repeat("word ", 20)+"\n", 200),
		"no breaks":  "x" + strings.Repeat("é", 15000),
	} {
		parts := splitContext(text)
		if strings.Join(parts, "") != text {
			t.Errorf("%s: the parts do not join back into the text", name)
		}
		for i, p := range parts {
			if len(parts) > 1 && len(p) > hookPartSize-hookHeaderSize || !utf8.ValidString(p) {
				t.Errorf("%s: part %d has %d bytes, valid %v", name, i+1, len(p), utf8.ValidString(p))
			}
		}
	}
	parts := splitContext(strings.Repeat("é", 60000))
	last := parts[len(parts)-1]
	if len(parts) != hookParts || !strings.HasSuffix(last, hookCutNote) || len(last) > hookPartSize-hookHeaderSize || !utf8.ValidString(last) {
		t.Fatalf("%d parts, the last of %d bytes ends %q", len(parts), len(last), last[max(0, len(last)-80):])
	}
}

func TestSelectionWithoutOriginHasNoExtension(t *testing.T) {
	l := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	repo := receivingRepo(t)
	sel, err := l.Select(repo)
	if err != nil || sel.Extension != nil || sel.Repository != "" {
		t.Fatalf("%+v %v", sel, err)
	}
	cmd, err := l.ToolCommand(sel, "bug", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range cmd.Env {
		if strings.HasPrefix(kv, "HARNESS_STATE_DIR=") || strings.HasPrefix(kv, "HARNESS_CONFIG_DIR=") {
			t.Fatalf("unexpected %s without an extension", kv)
		}
	}
}

func TestAgentSetupWritesBinaryPlugins(t *testing.T) {
	l := fixtureLibrary(t)
	files, err := l.AgentSetup("/opt/vbear bin/vbear")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 9 {
		t.Fatalf("wrote %v", files)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(l.Dir), "agent-integration", "claude", "plugins", "vbear", "hooks", "hooks.json"))
	if err != nil || !strings.Contains(string(data), `'/opt/vbear bin/vbear' harness hook`) {
		t.Fatalf("hooks %s %v", data, err)
	}
}

func TestAgentSetupExposesPrimarySkillsToClaude(t *testing.T) {
	l := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(filepath.Dir(l.Dir), "agent-integration", "claude", "plugins", "vbear", "skills")
	testPut(t, skills, "retired/SKILL.md", "---\nname: retired\ndescription: Old.\n---\n\n"+skillStubMarker+"\n")
	testPut(t, skills, "hand-made/SKILL.md", "---\nname: hand-made\ndescription: Mine.\n---\nKeep me.")
	if _, err := l.AgentSetup("/opt/vbear"); err != nil {
		t.Fatal(err)
	}
	stub := testGet(t, skills, "check-results/SKILL.md")
	name, err := skillDocumentName(stub, "")
	if err != nil || name != "check-results" || !strings.Contains(stub, `description: "Verify original behavior."`) || !strings.Contains(stub, "`read_skill` tool with name `check-results`") {
		t.Fatalf("stub %q %v", stub, err)
	}
	if _, err := os.Stat(filepath.Join(skills, "retired")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale stub kept: %v", err)
	}
	if testGet(t, skills, "hand-made/SKILL.md") == "" {
		t.Fatal("removed an unmarked skill")
	}
	manifest := testGet(t, filepath.Dir(skills), ".claude-plugin/plugin.json")
	if !strings.Contains(manifest, `"version": "`+agentPluginVersion+"+") {
		t.Fatalf("manifest %s", manifest)
	}
}

func TestRepositorySlugIsInjective(t *testing.T) {
	seen := map[string]string{}
	for _, id := range []string{"gitlab.com/group/sub/repo", "gitlab.com/group/sub_repo", "gitlab.com/group_sub/repo", "github.com/owner/sample-app"} {
		slug := RepositorySlug(id)
		if other, ok := seen[slug]; ok {
			t.Fatalf("%s and %s share slug %s", id, other, slug)
		}
		seen[slug] = id
	}
	if got := RepositorySlug("github.com/owner/sample-app"); got != "github.com_owner_sample-app" {
		t.Fatalf("slug %s", got)
	}
}

func TestExtensionFromDirectorySkipsHiddenEntries(t *testing.T) {
	dir := t.TempDir()
	testPut(t, dir, "project.md", "rules")
	testPut(t, dir, ".DS_Store", "finder")
	testPut(t, dir, "documents/.git/config", "x")
	e, err := ExtensionFromDirectory("github.com/owner/repo", "1", dir)
	if err != nil || len(e.Files) != 1 {
		t.Fatalf("%v %v", e.Files, err)
	}
}

func TestSelectRejectsUnboundedReceipt(t *testing.T) {
	l := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	repo := receivingRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, ".vbear"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/zero", filepath.Join(repo, ".vbear", "harness.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Select(repo); err == nil {
		t.Fatal("followed a receipt symlink")
	}
}

func TestAgentMCPPreservesLargeNumericIDs(t *testing.T) {
	l := fixtureLibrary(t)
	var in bytes.Buffer
	in.WriteString(`{"jsonrpc":"2.0","id":9007199254740993,"method":"ping"}` + "\n")
	var out bytes.Buffer
	if err := l.ServeAgentMCP(&in, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":9007199254740993`) {
		t.Fatalf("id altered: %s", out.String())
	}
}

func TestToolRuntimeFallsBackWhenLibraryIsReadOnly(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	sel, err := l.Select(repo)
	if err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(l.Dir, "tool-runtime")
	if err := os.MkdirAll(store, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(store, 0700) })
	t.Setenv("TMPDIR", t.TempDir())
	release, extension, err := l.ToolRuntime(sel)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(release, l.Dir) || !strings.Contains(extension, "vbear-tool-runtime-") {
		t.Fatalf("expected temporary runtime, got %s %s", release, extension)
	}
}

func TestAgentHookAcceptsMultilinePayload(t *testing.T) {
	l := fixtureLibrary(t)
	repo, _ := extensionCheckout(t, l)
	var out bytes.Buffer
	in := strings.NewReader("{\n  \"hook_event_name\": \"SessionStart\",\n  \"cwd\": \"" + repo + "\"\n}")
	if err := l.ServeAgentHook(in, &out, 0); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Repository extension: github.com/owner/repo") {
		t.Fatalf("hook output %s", out.String())
	}
}
