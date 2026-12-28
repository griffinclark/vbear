package cli

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/griffinclark/vbear/internal/harness"
)

type skillCLI struct {
	t    *testing.T
	open func(string) error
}

func (c skillCLI) run(args ...string) (string, string, int) {
	c.t.Helper()
	var out, errs bytes.Buffer
	app := New("test", strings.NewReader(""), &out, &errs)
	app.OpenURL = c.open
	code := app.Run(args)
	return out.String(), errs.String(), code
}

func (c skillCLI) ok(want string, args ...string) string {
	c.t.Helper()
	out, errs, code := c.run(args...)
	if code != 0 || !strings.Contains(out, want) {
		c.t.Fatalf("%v: code %d, want %q\n%s%s", args, code, want, out, errs)
	}
	return out
}

func (c skillCLI) refused(want string, args ...string) {
	c.t.Helper()
	out, errs, code := c.run(args...)
	if code != 1 || !strings.Contains(errs, want) {
		c.t.Fatalf("%v: code %d, want %q\n%s%s", args, code, want, out, errs)
	}
}

func skillZip(t *testing.T, version, body string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "write-spec.zip")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	entry, err := w.Create("write-spec/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(entry, "---\nname: write-spec\ndescription: SECRET-DESCRIPTION\nmetadata:\n  version: \""+version+"\"\n  source: https://gclark.us/skills/write-spec\n---\n"+body)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return name
}

// skillCLIFixture runs in a checkout of github.com/owner/parcel-api, where
// client-work and secure-code are on. client-work is also on in tide-charts.
func skillCLIFixture(t *testing.T) (skillCLI, harness.Library) {
	t.Helper()
	t.Setenv("VBEAR_DATA_DIR", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	l, err := harness.OpenLibrary()
	if err != nil {
		t.Fatal(err)
	}
	c := skillCLI{t: t}
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://github.com/owner/parcel-api.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	t.Chdir(repo)
	c.refused("Run vbear init", "skill", "add", skillZip(t, "1.0", "Body"), "--to", "primary", "--yes", "--also", "all")
	c.refused("Run vbear init", "skill", "add", skillZip(t, "1.0", "Body"))
	if _, err := l.Publish("", harness.Release{Name: "Demo", Version: "1", Source: "test", Files: []harness.File{{Path: "AGENTS.md", Content: "Rules"}, {Path: "lifecycle.md"}}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"client-work", "secure-code"} {
		s := harness.Shared{Name: name, Version: "1", Files: []harness.File{{Path: "extension.json", Content: `{"title":"The ` + name + `","description":"D."}`}, {Path: "rules.md", Content: "# Rules of " + name}}}
		if _, err := l.SaveShared(s, "", harness.Reach{}); err != nil {
			t.Fatal(err)
		}
		if err := l.SwitchExtensions("github.com/owner/parcel-api", []string{name}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.SwitchExtensions("github.com/owner/tide-charts", []string{"client-work"}, nil); err != nil {
		t.Fatal(err)
	}
	return c, l
}

func TestSkillCommandsWithoutTheEditor(t *testing.T) {
	c, _ := skillCLIFixture(t)
	file := skillZip(t, "1.0", "SECRET-BODY")
	c.refused("vbear doesn't go online. Download the .zip from that page, then run: vbear skill add FILE.zip", "skill", "add", "https://gclark.us/skills/write-spec")
	c.refused("--yes needs --to", "skill", "add", file, "--yes")
	c.refused("--replace needs --yes", "skill", "add", file, "--replace")
	c.refused("--from does not apply to add", "skill", "add", file, "--from", "primary")
	c.refused("available: primary, project, client-work, secure-code", "skill", "add", file, "--to", "clientwork")
	c.refused("can't be combined", "skill", "add", file, "--to", "primary,client-work", "--yes")
	c.refused("--also all", "skill", "add", file, "--to", "primary", "--yes")
	c.refused("--also github.com/owner/tide-charts", "skill", "add", file, "--to", "client-work", "--yes")
	c.refused("is not a file", "skill", "add", t.TempDir())
	c.ok("No skills from a file yet", "skill", "list")

	out := c.ok("Added write-spec 1.0 to The client-work (client-work). On in: github.com/owner/parcel-api, github.com/owner/tide-charts.",
		"skill", "add", file, "--to", "client-work,secure-code", "--yes", "--also", "github.com/owner/tide-charts")
	if strings.Contains(out, "SECRET") || !strings.Contains(out, "New chats follow") {
		t.Fatalf("output %s", out)
	}
	c.ok("write-spec 1.0 is already there. Nothing changed.", "skill", "add", file, "--to", "secure-code", "--yes")
	list := c.ok("in The secure-code (secure-code): 1.0 · https://gclark.us/skills/write-spec", "skill", "list")
	if strings.Contains(list, "SECRET") {
		t.Fatalf("list %s", list)
	}

	// Agents without vbear's tools read what the context names.
	c.ok("- write-spec: SECRET-DESCRIPTION", "harness", "context")
	c.ok("SECRET-BODY", "harness", "context", "--read", "skills/write-spec/SKILL.md")
	c.ok("# Rules of client-work", "harness", "context", ".", "--read", "extensions/client-work/rules.md")
	c.refused("does not belong", "harness", "context", "--read", "../catalog.json")

	next := skillZip(t, "1.1", "Next")
	c.refused("The client-work has a different write-spec, and parcel-api uses both", "skill", "add", next, "--to", "secure-code", "--yes")
	c.refused("--from", "skill", "remove", "write-spec")
	exported := filepath.Join(t.TempDir(), "out.zip")
	c.ok("Exported write-spec", "skill", "export", "write-spec", exported)
	c.refused("already exists", "skill", "export", "write-spec", exported)
	c.ok("already there", "skill", "add", exported, "--to", "secure-code", "--yes")
	c.ok("Removed write-spec 1.0 from The secure-code", "skill", "remove", "write-spec", "--from", "secure-code")
	c.refused("secure-code has no write-spec", "skill", "remove", "write-spec", "--from", "secure-code")
	c.refused("--also github.com/owner/tide-charts", "skill", "remove", "write-spec")

	var result struct {
		Status string
		Added  []skillPlaceResult
		Files  int
	}
	reply := c.ok("", "--json", "skill", "add", next, "--to", "general", "--yes", "--also", "all")
	if err := json.Unmarshal([]byte(reply), &result); err != nil || result.Status != "added" || len(result.Added) != 1 || result.Added[0].Target != "primary" || result.Files != 1 || strings.Contains(reply, "SECRET") {
		t.Fatalf("%v %s", err, reply)
	}
}

func TestSkillAddKeepsAnOwnSkill(t *testing.T) {
	c, l := skillCLIFixture(t)
	own := harness.Extension{Repository: "github.com/owner/parcel-api", Version: "1", Files: []harness.File{{Path: "skills/write-spec/SKILL.md", Content: "---\nname: write-spec\ndescription: Mine.\n---\nMine."}}}
	if _, err := l.SaveExtension(own, ""); err != nil {
		t.Fatal(err)
	}
	file := skillZip(t, "1.0", "Theirs")
	c.ok("Kept github.com/owner/parcel-api as it is", "skill", "add", file, "--to", "project", "--yes")
	c.ok("Mine.", "harness", "context", "--read", "skills/write-spec/SKILL.md")
	c.ok("Added write-spec 1.0 to parcel-api rules", "skill", "add", file, "--to", "project", "--yes", "--replace")
	c.ok("Theirs", "harness", "context", "--read", "skills/write-spec/SKILL.md")
}

func TestSkillAddSaysWhenItOverridesThePrimarySkill(t *testing.T) {
	c, _ := skillCLIFixture(t)
	c.ok("Added write-spec 1.0 to Primary harness", "skill", "add", skillZip(t, "1.0", "One"), "--to", "primary", "--yes", "--also", "all")
	c.ok("is on, agents now use this write-spec instead of the one in the primary harness.", "skill", "add", skillZip(t, "1.1", "Two"), "--to", "project", "--yes")
}

func TestSkillAddWaitsForTheEditor(t *testing.T) {
	c, _ := skillCLIFixture(t)
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "index.html"), []byte("vbear"), 0600); err != nil {
		t.Fatal(err)
	}
	c.open = func(link string) error {
		u, _ := url.Parse(link)
		jar, _ := cookiejar.New(nil)
		client := http.Client{Jar: jar}
		base := "http://" + u.Host + "/api/v1/harness-library/skills"
		go func() {
			if res, err := client.Get(link); err == nil {
				res.Body.Close()
			}
			res, err := client.Get(base + "/pending")
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			var review harness.SkillReview
			if err := json.NewDecoder(res.Body).Decode(&review); err != nil || len(review.Selected) != 1 || review.Selected[0] != "shared/client-work" {
				t.Errorf("review %v %+v", err, review.Selected)
			}
			targets := []harness.SkillTarget{}
			for _, p := range review.Places {
				if p.ID == review.Selected[0] {
					targets = append(targets, harness.SkillTarget{Place: p.ID, Digest: p.Digest, Projects: p.Projects})
				}
			}
			for _, step := range []struct {
				route string
				body  any
			}{{"/add", map[string]any{"digest": review.Skill.Digest, "targets": targets}}, {"/close", map[string]string{"reason": "done"}}} {
				data, _ := json.Marshal(step.body)
				res, err := client.Post(base+step.route, "application/json", bytes.NewReader(data))
				if err != nil || res.StatusCode != 200 {
					t.Errorf("%s: %v %+v", step.route, err, res)
					return
				}
				res.Body.Close()
			}
		}()
		return nil
	}
	out := c.ok("Added write-spec 1.0 to The client-work", "skill", "add", skillZip(t, "1.0", "SECRET-BODY"), "--to", "client-work", "--assets", assets)
	if strings.Contains(out, "SECRET") || strings.Contains(out, "http") {
		t.Fatalf("output %s", out)
	}
}
