package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/griffinclark/vbear/internal/harness"
)

type setupPage struct {
	t      *testing.T
	base   string
	client http.Client
}

type setupAnswer struct {
	Detail  string
	Harness *struct {
		Name, Version, Digest string
		Created               bool
		LeftOut               []string `json:"left_out"`
	}
	Starter struct{ Rules, Skills []string }
	Agents  []struct {
		Command, Name    string
		Home             string
		Found, Connected bool
	}
	Agent   struct{ Connected bool }
	Project struct{ Path, Name, Status, Version, Problem string }
}

// openSetup serves the editor from dir, as vbear harness ui does.
func openSetup(t *testing.T, dir string) *setupPage {
	t.Helper()
	t.Chdir(dir)
	l, err := harness.OpenLibrary()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() {
		done <- l.Serve(ctx, fstest.MapFS{"index.html": {Data: []byte("vbear")}}, 0, func(link string) error { ready <- link; return nil })
	}()
	t.Cleanup(func() { cancel(); <-done })
	link := <-ready
	u, _ := url.Parse(link)
	jar, _ := cookiejar.New(nil)
	p := &setupPage{t, "http://" + u.Host, http.Client{Jar: jar}}
	res, err := p.client.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return p
}

// call reads the state of setup, or changes one part of it when body is set.
func (p *setupPage) call(part, body string) (int, setupAnswer) {
	p.t.Helper()
	method, in := "GET", io.Reader(nil)
	if body != "" {
		method, in = "POST", bytes.NewBufferString(body)
	}
	req, _ := http.NewRequest(method, p.base+"/api/v1/harness-library/setup"+part, in)
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	var answer setupAnswer
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		p.t.Fatal(res.Status, err)
	}
	return res.StatusCode, answer
}

func (p *setupPage) ok(part, body string) setupAnswer {
	p.t.Helper()
	code, answer := p.call(part, body)
	if code != 200 {
		p.t.Fatalf("%s: %d %s", part, code, answer.Detail)
	}
	return answer
}

func TestSetupPageDoesWhatInitDoes(t *testing.T) {
	f := newInitFixture(t, "claude", "codex")
	p := openSetup(t, f.project)
	before := f.files()
	s := p.ok("", "")
	if s.Harness != nil || len(s.Starter.Rules) != 2 || len(s.Starter.Skills) != 3 {
		t.Fatalf("harness: %+v, starter: %+v", s.Harness, s.Starter)
	}
	for _, agent := range s.Agents {
		if !agent.Found || agent.Connected {
			t.Errorf("agent: %+v", agent)
		}
	}
	if s.Agents[0].Home != filepath.Join("~", ".claude") || s.Agents[1].Home != filepath.Join("~", ".codex") {
		t.Errorf("agent folders: %+v", s.Agents)
	}
	if s.Project.Path != f.project || s.Project.Name != "my project" || s.Project.Status != harness.ProjectReady {
		t.Errorf("project: %+v", s.Project)
	}
	if !maps.Equal(before, f.files()) {
		t.Error("opening the setup page changed files")
	}

	if made := p.ok("/harness", "{}").Harness; !made.Created || made.Name != "My harness" || made.Version != "1.0.0" {
		t.Errorf("harness: %+v", made)
	}
	if !p.ok("/agent", `{"agent":"claude"}`).Agent.Connected || !p.ok("/agent", `{"agent":"codex"}`).Agent.Connected {
		t.Error("an agent was not connected")
	}
	if got := p.ok("/project", "{}").Project; got.Status != harness.ProjectRegistered || got.Name != "my project" {
		t.Errorf("project: %+v", got)
	}

	s = p.ok("", "")
	if s.Harness == nil || s.Harness.Created || !s.Agents[0].Connected || !s.Agents[1].Connected || s.Project.Status != harness.ProjectAlready {
		t.Errorf("after setup: %+v", s)
	}
	// The command finds nothing left to do.
	code, out, errOut := f.run(nil, "init")
	if code != 0 {
		t.Fatal(errOut)
	}
	has(t, out, "Using your harness, My harness 1.0.0.", "my project is already registered.", "Claude Code is already connected.", "Codex is already connected.")
	if len(f.catalog().Releases) != 1 {
		t.Error("setup made more than one release")
	}
}

func TestSetupPageConnectsOnlyTheChosenAgent(t *testing.T) {
	f := newInitFixture(t, "claude", "codex")
	p := openSetup(t, f.project)
	p.ok("/harness", "{}")
	p.ok("/agent", `{"agent":"claude"}`)
	if s := p.ok("", ""); !s.Agents[0].Connected || s.Agents[1].Connected || s.Project.Status != harness.ProjectReady {
		t.Errorf("state: %+v", s)
	}
	for name := range f.files() {
		if inside, _ := filepath.Rel(filepath.Join(f.home, ".codex"), name); filepath.IsLocal(inside) {
			t.Error("changed Codex:", name)
		}
	}
}

func TestSetupPageRetriesAFailedAgent(t *testing.T) {
	f := newInitFixture(t, "claude")
	p := openSetup(t, f.project)
	p.ok("/harness", "{}")
	t.Setenv("VBEAR_TEST_FAIL", "claude plugin install")
	code, s := p.call("/agent", `{"agent":"claude"}`)
	if code != 400 {
		t.Fatal(code)
	}
	has(t, s.Detail, "claude plugin install", "unknown command")
	if p.ok("", "").Agents[0].Connected {
		t.Error("a failed agent counts as connected")
	}
	os.Unsetenv("VBEAR_TEST_FAIL")
	p.ok("/agent", `{"agent":"claude"}`)
	if !p.ok("", "").Agents[0].Connected {
		t.Error("the second try did not connect Claude Code")
	}
}

func TestSetupPageNeedsAnInstalledAgent(t *testing.T) {
	f := newInitFixture(t, "claude")
	p := openSetup(t, f.project)
	if s := p.ok("", ""); !s.Agents[0].Found || s.Agents[1].Found {
		t.Errorf("agents: %+v", s.Agents)
	}
	before := f.files()
	for body, want := range map[string]string{`{"agent":"codex"}`: "Codex was not found on this computer", `{"agent":"other"}`: "choose claude or codex", `{}`: "choose claude or codex"} {
		if code, s := p.call("/agent", body); code != 400 || s.Detail != want {
			t.Errorf("%s: %d %s", body, code, s.Detail)
		}
	}
	if !maps.Equal(before, f.files()) {
		t.Error("a refused agent changed files")
	}
}

func TestSetupPageDescribesTheProject(t *testing.T) {
	f := newInitFixture(t)
	outside := openSetup(t, f.home)
	if s := outside.ok("", ""); s.Project.Status != harness.ProjectNone || s.Project.Name != "" {
		t.Errorf("outside a project: %+v", s.Project)
	}
	outside.ok("/harness", "{}")
	for body, want := range map[string]string{`{}`: "that folder is not in a Git repository", `{"path":"my project"}`: "type the full path of the folder"} {
		if code, s := outside.call("/project", body); code != 400 || s.Detail != want {
			t.Errorf("%s: %d %s", body, code, s.Detail)
		}
	}
	missing, _ := json.Marshal(map[string]string{"path": filepath.Join(f.home, "missing")})
	if code, s := outside.call("/project", string(missing)); code != 404 || !strings.HasPrefix(s.Detail, "could not open that folder") {
		t.Errorf("missing folder: %d %s", code, s.Detail)
	}

	f.write(".claude/skills/fix-a-bug/SKILL.md", skill("fix-a-bug"))
	chosen, _ := json.Marshal(map[string]string{"path": f.project})
	code, s := outside.call("/project", string(chosen))
	if code != 400 {
		t.Fatalf("skill clash: %d", code)
	}
	has(t, s.Detail, "my project was not registered", "fix-a-bug", "Rename one of the two")

	other := filepath.Join(f.home, "other")
	f.repo(other)
	if got := outside.ok("/project", `{"path":"~/other"}`).Project; got.Path != other || got.Status != harness.ProjectRegistered {
		t.Errorf("a path from the home directory: %+v", got)
	}

	inside := openSetup(t, f.project)
	f.write(".vbear/harness.json", `{"Version":"3","Digest":"`+f.catalog().Primary+`"}`)
	if s := inside.ok("", ""); s.Project.Status != harness.ProjectPinned || s.Project.Version != "3" {
		t.Errorf("pinned: %+v", s.Project)
	}
	if got := inside.ok("/project", "{}").Project; got.Status != harness.ProjectPinned || len(f.catalog().Repositories) != 1 {
		t.Errorf("a pinned project was registered: %+v", got)
	}
	// Claude Code can still be set up when the project can't be read.
	f.write(".vbear/harness.json", "{}")
	if s := inside.ok("", ""); s.Project.Status != "problem" || s.Project.Problem == "" {
		t.Errorf("broken receipt: %+v", s.Project)
	}
}

func TestSetupPageKeepsTheProjectsOwnSkills(t *testing.T) {
	f := newInitFixture(t)
	f.write(".claude/skills/fix-a-bug/SKILL.md", skill("fix-a-bug"))
	p := openSetup(t, f.project)
	if made := p.ok("/harness", "{}").Harness; len(made.LeftOut) != 1 || made.LeftOut[0] != "fix-a-bug" {
		t.Errorf("harness: %+v", made)
	}
	if got := p.ok("/project", "{}").Project; got.Status != harness.ProjectRegistered {
		t.Errorf("project: %+v", got)
	}
}

func TestSetupPageRefusesOtherSites(t *testing.T) {
	f := newInitFixture(t, "claude")
	p := openSetup(t, f.project)
	for name, change := range map[string]func(*http.Request, *http.Client){
		"another site": func(r *http.Request, _ *http.Client) { r.Header.Set("Origin", "https://unrelated.invalid") },
		"no session":   func(_ *http.Request, c *http.Client) { c.Jar = nil },
		"a form":       func(r *http.Request, _ *http.Client) { r.Header.Set("Content-Type", "text/plain") },
	} {
		client := p.client
		req, _ := http.NewRequest("POST", p.base+"/api/v1/harness-library/setup/agent", bytes.NewBufferString(`{"agent":"claude"}`))
		req.Header.Set("Content-Type", "application/json")
		change(req, &client)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode < 400 || f.calls() != "" {
			t.Errorf("%s: %s, calls %q", name, res.Status, f.calls())
		}
	}
}
