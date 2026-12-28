package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const fixtureRole = "# Release reviewer\n\nReview the release evidence.\n\n## Assignment\n\nReview the candidate when its author requests review.\n\n## Allowed actions\n\nRead the supplied evidence.\n\n## Handoff\n\nReturn the fixture receipt.\n"

func TestExtensionDocumentHTTPAndReopen(t *testing.T) {
	lib := fixtureLibrary(t)
	release, _ := testRelease(t, "1")
	if _, err := lib.Publish("", release); err != nil {
		t.Fatal(err)
	}
	repo, other := receivingRepo(t), receivingRepo(t)
	if _, err := lib.Register(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Register(other); err != nil {
		t.Fatal(err)
	}
	do := func(route string, input map[string]any, want int) map[string]any {
		t.Helper()
		b, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, apiBase+"/repositories/"+route, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		lib.api(w, r)
		if w.Code != want {
			t.Fatalf("%s expected %d got %d: %s", route, want, w.Code, w.Body.String())
		}
		var response map[string]any
		if err = json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}
	file := "tools/check.sh"
	body := map[string]any{"path": repo, "file": file, "content": "# test\r\n", "executable": true, "base": ""}
	saved := do("save-document", body, 200)
	if len(saved["documents"].([]any)) != len(release.Files)+1 {
		t.Fatal(saved["documents"])
	}
	read := map[string]any{"path": repo, "file": file}
	doc := do("document", read, 200)
	if doc["content"] != body["content"] || doc["executable"] != true || doc["source"] != "repository" {
		t.Fatal(doc)
	}
	do("save-document", body, 409)
	body["base"] = doc["revision"]
	body["executable"] = false
	do("save-document", body, 200)
	if changed := do("document", read, 200); changed["revision"] == doc["revision"] || changed["executable"] != false {
		t.Fatal(changed)
	}
	read["path"] = other
	do("document", read, 404)
	inherited := do("document", map[string]any{"path": repo, "file": "lifecycle.md"}, 200)
	do("save-document", map[string]any{"path": repo, "file": "lifecycle.md", "base": inherited["revision"], "content": "changed"}, 409)
	do("save-document", map[string]any{"path": repo, "file": "Tools/check.sh", "base": "", "content": "collision"}, 409)
	for _, p := range []string{"skills/check-results/refs/a.md", "skills/check-results/SKILL.md"} {
		do("save-document", map[string]any{"path": repo, "file": p, "base": "", "content": "new"}, 409)
	}
	name := "skills/pkg/SKILL.md"
	do("save-document", map[string]any{"path": repo, "file": name, "base": "", "content": projectSkillDoc("pkg", "before")}, 200)
	info := do("document", map[string]any{"path": repo, "file": name}, 200)
	do("save-document", map[string]any{"path": repo, "file": name, "base": info["revision"], "content": projectSkillDoc("pkg", "after")}, 200)
	do("save-document", map[string]any{"path": repo, "file": "skills/pkg/notes.md", "base": "", "content": "package notes"}, 200)
	v, err := lib.RuntimeView(repo)
	if err != nil {
		t.Fatal(err)
	}
	if v.files["skills/pkg/notes.md"].Content != "package notes" || !strings.Contains(v.files[name].Content, "after") {
		t.Fatal("missing skill package edits")
	}
	pin := release
	pin.Version = "pinned"
	pin.Files = append(slices.Clone(release.Files), File{Path: "guides/pinned-only.md", Content: "Pinned guide."})
	pinnedDigest, err := pin.Digest()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := lib.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.Publish(catalog.Current, pin); err != nil {
		t.Fatal(err)
	}
	if err := lib.RepositoryAction("install", other, pinnedDigest); err != nil {
		t.Fatal(err)
	}
	rows := do("view", map[string]any{"path": other}, 200)
	if rows["primary"] != pinnedDigest || len(rows["documents"].([]any)) != len(pin.Files) {
		t.Fatal(rows)
	}
	pinnedFile := map[string]any{"path": other, "file": "guides/pinned-only.md"}
	pinned := do("document", pinnedFile, 200)
	if pinned["source"] != "pinned" || pinned["content"] != "Pinned guide." {
		t.Fatal(pinned)
	}
	pinnedFile["base"], pinnedFile["content"] = pinned["revision"], "overwrite"
	do("save-document", pinnedFile, 400)
	unregistered := receivingRepo(t)
	rows = do("view", map[string]any{"path": unregistered}, 200)
	if rows["primary"] == pinnedDigest {
		t.Fatal("unenrolled preview used another repo's pin")
	}
	do("document", map[string]any{"path": unregistered, "file": "guides/pinned-only.md"}, 404)
	conflicting := release
	conflicting.Version = "2"
	conflicting.Files = append(slices.Clone(release.Files), File{Path: file, Content: "became a primary file"})
	c, err := lib.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	b, err := lib.Publish(c.Current, conflicting)
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.SelectPrimary(c.Primary, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("accepted conflicting primary: %v", err)
	}
}

func TestScopedManagedRolesAreDiscoveredAndProjected(t *testing.T) {
	lib := fixtureLibrary(t)
	release, _ := testRelease(t, "1")
	const shared = "managed-subagents/reader/role.md"
	release.Files = append(release.Files, File{Path: shared, Content: fixtureRole})
	digest, err := lib.Publish("", release)
	if err != nil {
		t.Fatal(err)
	}
	repo, other := receivingRepo(t), receivingRepo(t)
	if _, err = lib.Register(repo); err != nil {
		t.Fatal(err)
	}
	if err = lib.RepositoryAction("install", other, digest); err != nil {
		t.Fatal(err)
	}
	const path = "managed-subagents/copy-editor/role.md"
	source := strings.ReplaceAll(fixtureRole, "fixture receipt", "edited copy")
	if _, err = lib.SaveDocument(repo, path, "incomplete", "", nil); err == nil {
		t.Fatal("accepted incomplete role")
	}
	if _, err = lib.SaveDocument(repo, path, source, "", nil); err != nil {
		t.Fatal(err)
	}
	view, err := lib.RuntimeView(repo)
	if err != nil {
		t.Fatal(err)
	}
	roles := view.ManagedRoles()
	if len(roles) != 2 || roles[0].Name != "copy-editor" || roles[0].Source != "repository" || roles[1].Source != "primary" {
		t.Fatalf("roles: %#v", roles)
	}
	pinned, err := lib.RuntimeView(other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pinned.Document(path); !errors.Is(err, fs.ErrNotExist) || len(pinned.ManagedRoles()) != 1 || pinned.ManagedRoles()[0].Source != "pinned" {
		t.Fatal("pinned edition acquired repository extensions")
	}
	_, _, args, err := lib.PersonalLaunch(context.Background(), repo, "claude", []string{"--strict-mcp-config"})
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := lib.claudeRolePlugin(roles)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(args, plugin) || !slices.Contains(args, "--strict-mcp-config") {
		t.Fatal(args)
	}
	if !strings.Contains(strings.Join(args, " "), projectContextRequest) {
		t.Fatal("Claude Code is not told to read the project's subharnesses")
	}
	rendered := testGet(t, plugin, "agents/copy-editor.md")
	if !strings.Contains(rendered, "tools: Read, Glob, Grep") || !strings.HasSuffix(rendered, source) {
		t.Fatal(rendered)
	}
	before := testGet(t, plugin, "agents/reader.md")
	testPut(t, plugin, "agents/reader.md", before+"changed")
	if _, err = lib.claudeRolePlugin(roles); err == nil {
		t.Fatal("modified projection was accepted")
	}
	old := release
	old.Version = "2"
	old.Files = append(slices.Clone(release.Files), File{Path: path, Content: "old note"})
	if err = validateNewRoles(old, old); err != nil {
		t.Fatal("unchanged legacy role rejected", err)
	}
	old.Version = "3"
	if _, err = lib.Publish(digest, old); err == nil {
		t.Fatal("new malformed role accepted")
	}
}

func TestDocumentKeepsLegacyProviderIdentity(t *testing.T) {
	lib := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	if _, err := lib.Publish("", r); err != nil {
		t.Fatal(err)
	}
	repo := receivingRepo(t)
	const physical = ".agents/skills/Group/review/SKILL.md"
	const logical = "skills/review/SKILL.md"
	const name = "Review Changes"
	testPut(t, repo, physical, projectSkillDoc(name, "initial"))
	if _, err := lib.Register(repo); err != nil {
		t.Fatal(err)
	}
	before, err := lib.ReadDocument(repo, logical)
	if err != nil {
		t.Fatal(err)
	}
	next := projectSkillDoc(name, "updated")
	if _, err = lib.SaveDocument(repo, logical, next, before.Revision, nil); err != nil {
		t.Fatal(err)
	}
	if testGet(t, repo, physical) != next {
		t.Fatal("lost the provider identity or package location")
	}
}

func TestRoleConformance(t *testing.T) {
	const canonical = "managed-subagents/reader/role.md"
	example := strings.Replace(fixtureRole, "Read the supplied evidence.", "Read the supplied evidence.\n\n~~~~markdown\n## Assignment\n~~~\n## Handoff\n~~~~", 1)
	extended := strings.Replace(example, "## Assignment", "## Notes\n\nKeep this additional guidance.\n\n  ## Assignment\t", 1)
	role, err := parseRole(canonical, extended)
	if err != nil || role.Purpose != "Review the release evidence." || role.content != extended {
		t.Fatal(role, err)
	}
	for _, value := range []string{"\n" + fixtureRole, fixtureRole + "\n## Assignment\nDuplicate.", strings.Replace(extended, "Review the release evidence.", "", 1)} {
		if err := validateAuthoredRole(canonical, value); err == nil {
			t.Fatal("accepted missing or repeated role fields")
		}
	}
	for _, name := range []string{"MANAGED-SUBAGENTS/reader/role.md", "managed-subagents/role.md", "managed-subagents/group/reader/role.md", "managed-subagents/reader/ROLE.md"} {
		if err := validateAuthoredRole(name, fixtureRole); err == nil {
			t.Fatal(name)
		}
	}
}
