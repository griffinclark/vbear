package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/griffinclark/vbear/internal/harness"
)

// runFakeAgent stands in for claude and codex. It records each call and keeps
// just enough state to answer the ones that vbear init makes.
func runFakeAgent(state string, args []string) int {
	name := strings.TrimSuffix(filepath.Base(args[0]), ".exe")
	call := name + " " + strings.Join(args[1:], " ")
	log, err := os.OpenFile(filepath.Join(state, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 90
	}
	fmt.Fprintln(log, call)
	log.Close()
	if strings.HasPrefix(call, os.Getenv("VBEAR_TEST_FAIL")) && os.Getenv("VBEAR_TEST_FAIL") != "" {
		fmt.Fprintln(os.Stderr, "error: unknown command 'plugin'")
		return 1
	}
	installed := filepath.Join(state, "claude-installed")
	switch {
	case call == "claude plugin list --json":
		_, err := os.Stat(installed)
		if err != nil {
			fmt.Println("[]")
		} else {
			fmt.Println(`[{"id":"vbear@vbear-local","enabled":true}]`)
		}
	case strings.HasPrefix(call, "claude plugin install"):
		if os.WriteFile(installed, nil, 0o600) != nil {
			return 91
		}
	case strings.HasPrefix(call, "codex app-server"):
		home, _ := filepath.EvalSymlinks(os.Getenv("CODEX_HOME"))
		config := map[string]any{"layers": []any{map[string]any{"version": "1", "config": map[string]any{},
			"name": map[string]any{"type": "user", "file": filepath.Join(home, "config.toml")}}}}
		for in := bufio.NewScanner(os.Stdin); in.Scan(); {
			var request struct {
				ID     *int
				Method string
			}
			if json.Unmarshal(in.Bytes(), &request) != nil {
				return 92
			}
			if request.ID == nil {
				continue
			}
			result := any(map[string]any{})
			if request.Method == "config/read" {
				result = config
			}
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"id": *request.ID, "result": result})
		}
	}
	return 0
}

type initFixture struct {
	t                    *testing.T
	home, state, project string
}

// newInitFixture gives init an empty computer with a space and a letter
// outside ASCII in its paths.
func newInitFixture(t *testing.T, agents ...string) *initFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &initFixture{t: t, home: filepath.Join(root, "Zoë home"), state: filepath.Join(root, "state"), project: filepath.Join(root, "Zoë home", "my project")}
	bin := filepath.Join(root, "bin")
	for _, dir := range []string{f.state, f.project, bin} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", f.home)
	t.Setenv("USERPROFILE", f.home)
	t.Setenv("VBEAR_DATA_DIR", filepath.Join(f.home, "vbear data"))
	t.Setenv("CODEX_HOME", filepath.Join(f.home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(f.home, ".claude"))
	t.Setenv("VBEAR_TEST_FAKE_AGENTS", f.state)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is not installed")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range agents {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(bin, name), program, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Keep agents that are installed on the test computer out of reach.
	if runtime.GOOS == "windows" {
		bin += string(os.PathListSeparator) + filepath.Dir(git)
	} else if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	f.repo(f.project)
	t.Chdir(f.project)
	return f
}

func (f *initFixture) repo(dir string) {
	f.t.Helper()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		f.t.Fatal(string(out), err)
	}
}

func (f *initFixture) write(name, content string) string {
	f.t.Helper()
	if !filepath.IsAbs(name) {
		name = filepath.Join(f.project, name)
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return name
}

// run answers a prompt with input. A nil input means there is no terminal.
func (f *initFixture) run(input *string, args ...string) (code int, out, errOut string) {
	f.t.Helper()
	in := new(bytes.Buffer)
	if input != nil {
		in.WriteString(*input)
	}
	var stdout, stderr bytes.Buffer
	a := New("test", in, &stdout, &stderr)
	a.Interactive = func() bool { return input != nil }
	code = a.Run(args)
	return code, stdout.String(), stderr.String()
}

func (f *initFixture) catalog() harness.Catalog {
	f.t.Helper()
	l, err := harness.OpenLibrary()
	if err != nil {
		f.t.Fatal(err)
	}
	c, err := l.Catalog()
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func (f *initFixture) calls() string {
	b, _ := os.ReadFile(filepath.Join(f.state, "calls"))
	return string(b)
}

// files maps every file below the home directory to its content.
func (f *initFixture) files() map[string]string {
	f.t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(f.home, func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			found[p], err = os.Readlink(p)
			return err
		}
		b, err := os.ReadFile(p)
		found[p] = string(b)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return found
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in:\n%s", part, text)
		}
	}
}

func skill(name string) string {
	return "---\nname: " + name + "\ndescription: The project's own version.\n---\n# Steps\n"
}

func TestInitSetsUpANewComputerAndIsSafeToRepeat(t *testing.T) {
	f := newInitFixture(t, "claude", "codex")
	policy := "# My own Codex rules\n"
	f.write(filepath.Join(f.home, ".codex", "AGENTS.md"), policy)
	enter := "\n"
	code, out, errOut := f.run(&enter, "init")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	has(t, out, "Created your harness from the starter (2 rule files, 3 skills).", "Registered my project.",
		"Found Claude Code and Codex. Connecting them will:", "install the local vbear plugin and the /vbear- commands",
		"in every project you open", "in projects you register", "Connect both? [Y/n]", "Connected Claude Code.", "Connected Codex.",
		"Which vbear harness is active here?", "vbear harness ui")
	c := f.catalog()
	if len(c.Releases) != 1 || c.Primary == "" || c.Primary != c.Current {
		t.Fatalf("catalog: %+v", c)
	}
	if row, ok := c.FindRepository(f.project); !ok || row.Mode != harness.PersonalMode {
		t.Fatalf("project was not registered: %+v", c.Repositories)
	}
	market := filepath.Join(f.home, "vbear data", "agent-integration", "claude")
	has(t, f.calls(), "claude plugin marketplace add "+market, "claude plugin install vbear@vbear-local")
	files := f.files()
	var manifest struct {
		Name    string
		Plugins []struct{ Name, Source string }
	}
	if err := json.Unmarshal([]byte(files[filepath.Join(market, ".claude-plugin", "marketplace.json")]), &manifest); err != nil ||
		manifest.Name != "vbear-local" || len(manifest.Plugins) != 1 || manifest.Plugins[0].Source != "./plugins/vbear" {
		t.Fatalf("marketplace: %+v, %v", manifest, err)
	}
	for _, home := range []string{".claude", ".codex"} {
		if files[filepath.Join(f.home, home, "skills", "vbear-config", "SKILL.md")] == "" {
			t.Errorf("%s has no /vbear-config command", home)
		}
	}
	codex := files[filepath.Join(f.home, ".codex", "AGENTS.md")]
	if !strings.HasPrefix(codex, policy) {
		t.Error("replaced the user's own Codex rules")
	}
	has(t, codex, `"My harness"`, `"1.0.0"`, f.project)

	// A second run asks nothing and leaves every file as it was.
	code, out, errOut = f.run(&enter, "init")
	if code != 0 || errOut != "" {
		t.Fatalf("second run: exit %d, %s", code, errOut)
	}
	has(t, out, "Using your harness, My harness 1.0.0.", "my project is already registered.", "Claude Code is already connected.", "Codex is already connected.")
	if strings.Contains(out, "[Y/n]") {
		t.Error("asked again about connected agents")
	}
	again := f.files()
	for name := range again {
		if again[name] != files[name] {
			t.Errorf("the second run changed %s", name)
		}
	}
	if len(again) != len(files) {
		t.Errorf("the second run changed the number of files from %d to %d", len(files), len(again))
	}
}

func TestInitAsksBeforeItConnects(t *testing.T) {
	no := "n\n"
	closed := ""
	for name, tc := range map[string]struct {
		input *string
		args  []string
		want  string
	}{
		"declined":      {&no, []string{"init"}, "Nothing was connected."},
		"input closed":  {&closed, []string{"init"}, "[Y/n]"},
		"no terminal":   {nil, []string{"init"}, "vbear init --yes"},
		"JSON terminal": {&closed, []string{"--json", "init"}, `"status":"skipped"`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newInitFixture(t, "claude", "codex")
			code, out, errOut := f.run(tc.input, tc.args...)
			if code != 0 || errOut != "" {
				t.Fatalf("exit %d, %s", code, errOut)
			}
			has(t, out, tc.want)
			if strings.Contains(out, "Which vbear harness") {
				t.Error("suggested a chat that can't see the harness")
			}
			for _, home := range []string{".claude", ".codex"} {
				if _, err := os.Stat(filepath.Join(f.home, home)); err == nil {
					t.Errorf("changed %s without agreement", home)
				}
			}
			if calls := strings.TrimSpace(f.calls()); calls != "claude plugin list --json" {
				t.Errorf("ran agents without agreement: %s", calls)
			}
			if row, ok := f.catalog().FindRepository(f.project); !ok || row.Mode != harness.PersonalMode {
				t.Error("the project should be registered either way")
			}
		})
	}
	t.Run("--yes", func(t *testing.T) {
		f := newInitFixture(t, "codex")
		code, out, errOut := f.run(nil, "init", "--yes")
		if code != 0 || errOut != "" || strings.Contains(out, "[Y/n]") {
			t.Fatalf("exit %d, %s%s", code, out, errOut)
		}
		has(t, out, "Connected Codex.")
	})
}

func TestInitReportsAnAgentThatFailsAndFinishesTheRest(t *testing.T) {
	f := newInitFixture(t, "claude", "codex")
	t.Setenv("VBEAR_TEST_FAIL", "claude plugin")
	code, out, _ := f.run(nil, "init", "--yes")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	has(t, out, "Registered my project.", "Could not connect Claude Code:", "unknown command 'plugin'", "run vbear init again", "Connected Codex.")
	t.Setenv("VBEAR_TEST_FAIL", "")
	code, out, _ = f.run(nil, "init", "--yes")
	if code != 0 {
		t.Fatalf("retry: exit %d, %s", code, out)
	}
	has(t, out, "Connected Claude Code.", "Codex is already connected.")
}

func TestInitWithoutAgents(t *testing.T) {
	f := newInitFixture(t)
	code, out, errOut := f.run(nil, "init")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	has(t, out, "Claude Code and Codex were not found.", "run vbear init again")
}

func TestInitOutsideGit(t *testing.T) {
	f := newInitFixture(t, "claude")
	t.Chdir(f.home)
	code, out, errOut := f.run(nil, "init", "--yes")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	has(t, out, "Created your harness", "not in a Git repository", "Run vbear init inside a project", "Connected Claude Code.")
	if c := f.catalog(); c.Primary == "" || len(c.Repositories) != 0 {
		t.Fatalf("catalog: %+v", c)
	}
}

func TestInitFromASubfolderRegistersTheWholeProject(t *testing.T) {
	f := newInitFixture(t)
	f.write("src/main.txt", "")
	t.Chdir(filepath.Join(f.project, "src"))
	if code, _, errOut := f.run(nil, "init"); code != 0 {
		t.Fatal(errOut)
	}
	if _, ok := f.catalog().FindRepository(f.project); !ok {
		t.Fatalf("registered %+v", f.catalog().Repositories)
	}
}

func TestInitLeavesAPinnedProjectAlone(t *testing.T) {
	f := newInitFixture(t)
	if code, _, errOut := f.run(nil, "init"); code != 0 {
		t.Fatal(errOut)
	}
	pinned := filepath.Join(f.home, "pinned")
	f.repo(pinned)
	if code, _, errOut := f.run(nil, "harness", "install", pinned); code != 0 {
		t.Fatal(errOut)
	}
	before := f.files()
	t.Chdir(pinned)
	code, out, errOut := f.run(nil, "init")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	has(t, out, "pinned is pinned to harness release 1.0.0", "vbear harness register")
	after := f.files()
	for name := range after {
		if before[name] != after[name] {
			t.Errorf("changed %s", name)
		}
	}
	if row, _ := f.catalog().FindRepository(pinned); row.Mode == harness.PersonalMode {
		t.Fatal("the pin was replaced by the personal harness")
	}
}

func TestInitSkillNameClashes(t *testing.T) {
	f := newInitFixture(t)
	own := f.write(".claude/skills/bugs/SKILL.md", skill("fix-a-bug"))
	code, out, errOut := f.run(nil, "init")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	has(t, out, "(2 rule files, 2 skills)", "Left out the starter skill fix-a-bug", own, "Registered my project.")
	second := filepath.Join(f.home, "second")
	f.repo(second)
	theirs := f.write(filepath.Join(second, ".agents", "skills", "write-a-commit", "SKILL.md"), skill("write-a-commit"))
	t.Chdir(second)
	code, _, errOut = f.run(nil, "init")
	if code != 1 {
		t.Fatalf("a clash should stop init: exit %d", code)
	}
	has(t, errOut, "second was not registered", "skills/write-a-commit/SKILL.md", theirs, "Rename one")
	if _, ok := f.catalog().FindRepository(second); ok {
		t.Fatal("registered a project with a clash")
	}
}

func TestInitAcceptsAProjectSkillWithoutAHeader(t *testing.T) {
	f := newInitFixture(t)
	own := f.write(".claude/skills/write-a-commit/SKILL.md", "no header")
	has(t, f.must("init"), "Left out the starter skill write-a-commit", own, "Registered my project.")
}

func TestInitKeepsAnExistingHarness(t *testing.T) {
	f := newInitFixture(t)
	l, err := harness.OpenLibrary()
	if err != nil {
		t.Fatal(err)
	}
	digest, err := l.Publish("", harness.Release{Name: "Mine", Version: "7", Source: "test", Files: []harness.File{
		{Path: "AGENTS.md", Content: "Mine."}, {Path: "lifecycle.md", Content: "Mine."}}})
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := f.run(nil, "init")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	has(t, out, "Using your harness, Mine 7.")
	if c := f.catalog(); c.Primary != digest || len(c.Releases) != 1 {
		t.Fatalf("catalog: %+v", c)
	}
}

func TestStarterMeetsItsOwnRules(t *testing.T) {
	f := newInitFixture(t)
	if code, _, errOut := f.run(nil, "init"); code != 0 {
		t.Fatal(errOut)
	}
	l, _ := harness.OpenLibrary()
	r, err := l.Read(f.catalog().Primary)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, file := range r.Files {
		paths = append(paths, file.Path)
		if words := len(strings.Fields(file.Content)); words > 260 {
			t.Errorf("%s has %d words; it should take about a minute to read", file.Path, words)
		}
	}
	want := []string{"AGENTS.md", "lifecycle.md", "skills/fix-a-bug/SKILL.md", "skills/review-a-change/SKILL.md", "skills/write-a-commit/SKILL.md"}
	if slices.Sort(paths); !slices.Equal(paths, want) {
		t.Fatalf("starter files: %q", paths)
	}
}

func (f *initFixture) must(args ...string) string {
	f.t.Helper()
	code, out, errOut := f.run(nil, args...)
	if code != 0 {
		f.t.Fatalf("%v: exit %d, %s%s", args, code, out, errOut)
	}
	return out
}

// newRelease adds a release and starts using it.
func (f *initFixture) newRelease(version string, files ...harness.File) string {
	f.t.Helper()
	c := f.catalog()
	l, err := harness.OpenLibrary()
	if err != nil {
		f.t.Fatal(err)
	}
	r, err := l.Read(c.Primary)
	if err != nil {
		f.t.Fatal(err)
	}
	r.Version = version
	if files != nil {
		r.Files = files
	}
	digest, err := l.Publish(c.Current, r)
	if err != nil {
		f.t.Fatal(err)
	}
	f.must("harness", "primary", digest)
	return digest
}

func TestClaudeListsTheSkillsOfTheHarnessInUse(t *testing.T) {
	f := newInitFixture(t, "claude")
	f.must("init", "--yes")
	first := f.catalog().Primary
	skills := filepath.Join(f.home, "vbear data", "agent-integration", "claude", "plugins", "vbear", "skills")
	listed := func() []string {
		names := []string{}
		entries, err := os.ReadDir(skills)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		return names
	}
	starter := listed()
	updates := func() int { return strings.Count(f.calls(), "claude plugin update") }
	before := updates()
	f.newRelease("2.0.0", harness.File{Path: "AGENTS.md", Content: "Rules."}, harness.File{Path: "lifecycle.md", Content: "Order."},
		harness.File{Path: "skills/deploy/SKILL.md", Content: skill("deploy")})
	if got := listed(); !slices.Equal(got, []string{"deploy", "harness"}) || updates() != before+1 {
		t.Fatalf("Claude Code lists %v after %d updates", got, updates()-before)
	}
	f.must("harness", "primary", first)
	if got := listed(); !slices.Equal(got, starter) || updates() != before+2 {
		t.Fatalf("Claude Code lists %v after going back", got)
	}
	// A failed update must not hide that the choice was saved.
	t.Setenv("VBEAR_TEST_FAIL", "claude plugin update")
	code, _, errOut := f.run(nil, "harness", "primary", f.catalog().Current)
	if code == 0 || f.catalog().Primary != f.catalog().Current {
		t.Fatalf("exit %d, primary %s", code, f.catalog().Primary)
	}
	has(t, errOut, "saved", "vbear init", "claude plugin update")
	// Doing it again must try again.
	if code, _, _ := f.run(nil, "harness", "primary", f.catalog().Current); code == 0 {
		t.Fatal("Claude Code still has the earlier skills")
	}
	t.Setenv("VBEAR_TEST_FAIL", "")
	before = updates()
	f.must("harness", "primary", f.catalog().Current)
	if updates() != before+1 {
		t.Fatal("the change never reached Claude Code")
	}
	f.must("harness", "primary", f.catalog().Current)
	if updates() != before+1 {
		t.Fatal("Claude Code was updated without a change")
	}
}

func TestExportAndInstallUseTheHarnessInUse(t *testing.T) {
	f := newInitFixture(t)
	f.must("init")
	first := f.catalog().Primary
	f.newRelease("2.0.0")
	f.must("harness", "primary", first)
	var exported harness.Release
	if err := json.Unmarshal([]byte(f.must("harness", "export", "-")), &exported); err != nil {
		t.Fatal(err)
	}
	if got, err := exported.Digest(); err != nil || got != first {
		t.Fatalf("exported %s %v", exported.Version, err)
	}
	pinned := filepath.Join(f.home, "pinned")
	f.repo(pinned)
	has(t, f.must("harness", "install", pinned), first)
	has(t, f.must("harness", "verify", pinned), first)
}

func TestACloneOfAPinnedProjectWorksWithoutSetup(t *testing.T) {
	f := newInitFixture(t, "claude")
	f.must("init")
	pin := f.catalog().Primary
	pinned, clone := filepath.Join(f.home, "pinned"), filepath.Join(f.home, "clone")
	f.repo(pinned)
	f.must("harness", "install", pinned)
	for _, args := range [][]string{{"-C", pinned, "add", "-A"},
		{"-C", pinned, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Pin"}, {"clone", "-q", pinned, clone}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	// The clone is on another computer with its own library.
	t.Setenv("VBEAR_DATA_DIR", filepath.Join(f.home, "other data"))
	t.Chdir(clone)
	has(t, f.must("harness", "verify", "."), pin)
	has(t, f.must("init"), "keeps that one")
	has(t, f.must("harness", "verify", "."), pin)
	f.must("run", "claude", "--version")
	has(t, f.calls(), "claude --version")
	for _, file := range []string{".agent-harness/AGENTS.md", ".agent-harness/project.md", ".agent-harness/project.json", ".vbear/harness.json", "AGENTS.md", "CLAUDE.md", ".claude/skills/write-a-commit"} {
		name := filepath.Join(clone, filepath.FromSlash(file))
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
		f.write(name, "Changed.")
		for _, args := range [][]string{{"harness", "verify", "."}, {"run", "claude", "--version"}} {
			if code, _, errOut := f.run(nil, args...); code == 0 || strings.Contains(errOut, "vbear init") {
				t.Errorf("%v accepted a changed %s: %s", args, file, errOut)
			}
		}
		if out, err := exec.Command("git", "-C", clone, "checkout", "-q", "--", file).CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	has(t, f.must("harness", "verify", "."), pin)
	// Registering it, or cloning it again to a path that vbear knows, changes nothing.
	f.must("harness", "register", ".")
	has(t, f.must("harness", "verify", "."), pin)
	f.must("harness", "install", ".")
	if err := os.RemoveAll(filepath.Join(clone, ".git", "vbear-harness")); err != nil {
		t.Fatal(err)
	}
	has(t, f.must("harness", "verify", "."), pin)
	f.must("run", "claude", "--version")
	t.Chdir(f.project)
	if code, _, errOut := f.run(nil, "harness", "verify", "."); code == 0 || !strings.Contains(errOut, "no pinned harness release") {
		t.Errorf("exit %d, %s", code, errOut)
	}
}

func TestAPinnedProjectThatMoves(t *testing.T) {
	f := newInitFixture(t, "claude")
	f.must("init")
	pin := f.catalog().Primary
	old, moved := filepath.Join(f.home, "old"), filepath.Join(f.home, "moved")
	f.repo(old)
	f.must("harness", "install", old)
	f.newRelease("2.0.0")
	if err := os.Rename(old, moved); err != nil {
		t.Fatal(err)
	}
	rules, err := os.ReadFile(filepath.Join(moved, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(moved, "CLAUDE.md"), "Changed.")
	if code, _, errOut := f.run(nil, "harness", "verify", moved); code == 0 || !strings.Contains(errOut, "local change at CLAUDE.md") {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	f.write(filepath.Join(moved, "CLAUDE.md"), string(rules))
	has(t, f.must("harness", "verify", moved), pin)
	f.must("harness", "rollback", moved)
	if _, err := os.Stat(filepath.Join(moved, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("rollback left CLAUDE.md: %v", err)
	}
}

func TestInitInOneProjectIgnoresAProblemInAnother(t *testing.T) {
	f := newInitFixture(t, "codex")
	f.must("init", "--yes")
	f.write(".claude/skills/write-a-commit/SKILL.md", skill("write-a-commit"))
	f.write(".claude/skills/notes/SKILL.md", "# Notes\n")
	other := filepath.Join(f.home, "other")
	f.repo(other)
	t.Chdir(other)
	has(t, f.must("init"), "Registered other.", "Codex is already connected.")
	f.newRelease("2.0.0")
}
