package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type deskAPI struct {
	t *testing.T
	d *skillDesk
}

func (a deskAPI) send(method, route string, body any, want int, into any) string {
	a.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	r := httptest.NewRequest(method, skillsBase+route, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.d.api(w, r)
	if w.Code != want {
		a.t.Fatalf("%s expected %d got %d: %s", route, want, w.Code, w.Body.String())
	}
	if into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			a.t.Fatal(err)
		}
	}
	return w.Body.String()
}

func targetsOf(review SkillReview, ids ...string) []SkillTarget {
	targets := []SkillTarget{}
	for _, p := range review.Places {
		for _, id := range ids {
			if p.ID == id {
				targets = append(targets, SkillTarget{p.ID, p.Digest, p.Projects})
			}
		}
	}
	return targets
}

type savedReply struct {
	Change SkillChange `json:"change"`
	Undo   string      `json:"undo"`
}

func TestEditorAddsMovesAndUndoesASkill(t *testing.T) {
	l := skillsFixture(t)
	t.Chdir(t.TempDir())
	before := placeDigests(t, l)
	a := deskAPI{t, newSkillDesk(l, nil)}
	if got := a.send("GET", "/pending", nil, 200, nil); strings.TrimSpace(got) != "null" {
		t.Fatalf("pending %s", got)
	}
	data := testZip(t, zipped{name: "SKILL.md", content: skillText("1.0", "Body")})
	var review SkillReview
	a.send("POST", "/preview", map[string]any{"file": "write-spec.zip", "data": data}, 200, &review)
	if review.Skill.Name != "write-spec" || len(review.Skill.Files) != 1 || len(review.Places) != 4 || review.Places[0].Kind != "primary" {
		t.Fatalf("review %+v", review)
	}
	sameDigests(t, l, before)

	// Only a file that was reviewed in this session can be saved.
	targets := targetsOf(review, "shared/client-work", "shared/secure-code")
	if got := a.send("POST", "/add", map[string]any{"digest": strings.Repeat("a", 64), "targets": targets}, 400, nil); !strings.Contains(got, "choose it again") {
		t.Fatalf("unknown file: %s", got)
	}
	a.send("POST", "/add", map[string]any{"digest": review.Skill.Digest}, 400, nil)
	var saved savedReply
	a.send("POST", "/add", map[string]any{"digest": review.Skill.Digest, "targets": targets}, 200, &saved)
	if len(saved.Change.Saved) != 2 || saved.Undo == "" {
		t.Fatalf("saved %+v", saved)
	}
	// The page still has the versions from before.
	a.send("POST", "/add", map[string]any{"digest": review.Skill.Digest, "targets": targets}, 409, nil)

	// Move it from the two subharnesses to the primary harness, and back.
	added := placeDigests(t, l)
	a.send("POST", "/preview", map[string]any{"name": "write-spec", "place": "shared/client-work"}, 200, &review)
	var moved savedReply
	a.send("POST", "/add", map[string]any{"digest": review.Skill.Digest, "targets": targetsOf(review, "primary"), "remove": targetsOf(review, "shared/client-work", "shared/secure-code")}, 200, &moved)
	if len(moved.Change.Saved) != 3 || moved.Change.Saved[0].Removed || !moved.Change.Saved[1].Removed {
		t.Fatalf("moved %+v", moved)
	}
	var list struct {
		Skills []InstalledSkill `json:"skills"`
	}
	a.send("GET", "", nil, 200, &list)
	if len(list.Skills) != 1 || list.Skills[0].Place != "primary" || list.Skills[0].Version != "1.0" || len(list.Skills[0].Edited) != 0 {
		t.Fatalf("skills %+v", list.Skills)
	}
	// Undoing the first change would lose the second.
	a.send("POST", "/undo", map[string]any{"id": saved.Undo}, 409, nil)
	a.send("POST", "/undo", map[string]any{"id": moved.Undo}, 200, nil)
	sameDigests(t, l, added)
	a.send("POST", "/undo", map[string]any{"id": saved.Undo}, 200, nil)
	sameDigests(t, l, before)
	a.send("POST", "/undo", map[string]any{"id": "99"}, 400, nil)
	a.send("POST", "/nothing", map[string]any{}, 404, nil)
	a.send("GET", "/nothing", nil, 404, nil)
	if got := a.send("POST", "/preview", map[string]any{"file": "a.zip", "data": make([]byte, MaxSkillFileBytes*2)}, 400, nil); !strings.Contains(got, "larger than 2 MB") {
		t.Fatalf("large file: %s", got)
	}
}

// The project open in the editor decides what "only in this project" means, and
// the reply names a checkout in which the editor can show the new skill.
func TestEditorUsesTheOpenProject(t *testing.T) {
	l := skillsFixture(t)
	t.Chdir(t.TempDir())
	repo := receivingRepo(t)
	gitTest(t, repo, "remote", "add", "origin", "https://"+fieldNotes+".git")
	view, err := l.Register(repo)
	if err != nil {
		t.Fatal(err)
	}
	a := deskAPI{t, newSkillDesk(l, nil)}
	data := testZip(t, zipped{name: "SKILL.md", content: skillText("1.0", "Body")})
	var review SkillReview
	a.send("POST", "/preview", map[string]any{"file": "write-spec.zip", "data": data}, 200, &review)
	if review.Here != "" {
		t.Fatalf("no project is open, got %q", review.Here)
	}
	a.send("POST", "/preview", map[string]any{"digest": review.Skill.Digest, "checkout": repo}, 200, &review)
	if review.Here != fieldNotes || len(targetsOf(review, fieldNotes)) != 1 {
		t.Fatalf("here %q, places %+v", review.Here, review.Places)
	}

	add := func(place string) map[string]string {
		t.Helper()
		var reply struct {
			Open map[string]string `json:"open"`
		}
		a.send("POST", "/add", map[string]any{"digest": review.Skill.Digest, "targets": targetsOf(review, place)}, 200, &reply)
		return reply.Open
	}
	if open := add("shared/open-source"); open["place"] != "shared/open-source" || open["path"] != view.Path {
		t.Fatalf("open %v, want %s", open, view.Path)
	}
	// No registered checkout uses this one.
	if open := add("shared/client-work"); open != nil {
		t.Fatalf("open %v", open)
	}
	if open := add("primary"); open["place"] != "primary" || open["path"] != "" {
		t.Fatalf("open %v", open)
	}
}

func TestReviewWaitsForThePerson(t *testing.T) {
	defer func(page, undo, review time.Duration) {
		skillPageGrace, skillUndoWait, skillReviewWait = page, undo, review
	}(skillPageGrace, skillUndoWait, skillReviewWait)
	public := t.TempDir()
	testPut(t, public, "index.html", "vbear UI")

	type page func(method, route string, body any) (int, string)
	run := func(l Library, wait time.Duration, visit func(page)) SkillOutcome {
		t.Helper()
		skillPageGrace, skillUndoWait, skillReviewWait = 300*time.Millisecond, 300*time.Millisecond, wait
		request := SkillRequest{Skill: testSkill(t, "1.0", "Body"), Here: parcelAPI, Selected: []string{"shared/client-work"}}
		outcome, err := l.ReviewInEditor(context.Background(), os.DirFS(public), 0, request, func(link string) error {
			u, _ := url.Parse(link)
			jar, _ := cookiejar.New(nil)
			client := http.Client{Jar: jar}
			go func() {
				if res, err := client.Get(link); err == nil {
					res.Body.Close()
				}
				visit(func(method, route string, body any) (int, string) {
					data, _ := json.Marshal(body)
					req, _ := http.NewRequest(method, "http://"+u.Host+skillsBase+route, bytes.NewReader(data))
					req.Header.Set("Content-Type", "application/json")
					res, err := client.Do(req)
					if err != nil {
						return 0, err.Error()
					}
					defer res.Body.Close()
					var out bytes.Buffer
					_, _ = out.ReadFrom(res.Body)
					return res.StatusCode, out.String()
				})
			}()
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return outcome
	}
	add := func(send page) {
		_, body := send("GET", "/pending", nil)
		var review SkillReview
		if err := json.Unmarshal([]byte(body), &review); err != nil || review.Here != parcelAPI || len(review.Selected) != 1 {
			t.Errorf("pending %v %s", err, body)
			return
		}
		if code, body := send("POST", "/add", map[string]any{"digest": review.Skill.Digest, "targets": targetsOf(review, "shared/client-work", "shared/secure-code")}); code != 200 {
			t.Errorf("add %d %s", code, body)
		}
	}

	l := skillsFixture(t)
	if got := run(l, time.Minute, func(send page) {
		send("GET", "/pending", nil)
		send("POST", "/close", map[string]string{"reason": "cancel"})
	}); got.Status != "canceled" {
		t.Fatalf("cancel gave %+v", got)
	}
	if got := run(l, time.Minute, func(send page) {
		send("GET", "/pending", nil)
		send("POST", "/close", map[string]string{"reason": "leave"})
	}); got.Status != "closed" {
		t.Fatalf("closing the page gave %+v", got)
	}
	if got := run(l, 400*time.Millisecond, func(send page) { send("GET", "/pending", nil) }); got.Status != "expired" {
		t.Fatalf("no answer gave %+v", got)
	}
	// A reload leaves the page and comes back.
	if got := run(l, time.Minute, func(send page) {
		send("GET", "/pending", nil)
		send("POST", "/close", map[string]string{"reason": "leave"})
		send("GET", "/pending", nil)
		time.Sleep(500 * time.Millisecond)
		send("POST", "/close", map[string]string{"reason": "cancel"})
	}); got.Status != "canceled" {
		t.Fatalf("a reload ended the review: %+v", got)
	}
	if got := run(l, time.Minute, add); got.Status != "added" || len(got.Change.Saved) != 2 {
		t.Fatalf("adding gave %+v", got)
	}

	l = skillsFixture(t)
	if got := run(l, time.Minute, func(send page) {
		add(send)
		if code, body := send("POST", "/undo", map[string]string{"id": "1"}); code != 200 {
			t.Errorf("undo %d %s", code, body)
		}
		time.Sleep(500 * time.Millisecond)
		send("POST", "/close", map[string]string{"reason": "leave"})
	}); got.Status != "closed" || len(got.Change.Saved) != 0 {
		t.Fatalf("undo gave %+v", got)
	}
}

// Saving can outlast the page, because it waits for Claude Code to refresh. The
// command must still report what was saved.
func TestReviewReportsASaveThatOutlastsThePage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as Claude Code")
	}
	defer func(page, undo, review time.Duration) {
		skillPageGrace, skillUndoWait, skillReviewWait = page, undo, review
	}(skillPageGrace, skillUndoWait, skillReviewWait)
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	testPut(t, bin, "claude", "#!/bin/sh\ntouch '"+started+"'\nsleep 1\necho '[]'\n")
	if err := os.Chmod(filepath.Join(bin, "claude"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, reason := range []string{"cancel", "leave", ""} {
		_ = os.Remove(started)
		l := skillsFixture(t)
		if _, err := l.AgentSetup("/usr/local/bin/vbear"); err != nil {
			t.Fatal(err)
		}
		skillPageGrace, skillUndoWait, skillReviewWait = 50*time.Millisecond, time.Minute, time.Minute
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		outcome, err := l.ReviewInEditor(ctx, os.DirFS(bin), 0, SkillRequest{Skill: testSkill(t, "1.0", "Body")}, func(link string) error {
			u, _ := url.Parse(link)
			jar, _ := cookiejar.New(nil)
			client := http.Client{Jar: jar}
			post := func(route string, body any) {
				data, _ := json.Marshal(body)
				if res, err := client.Post("http://"+u.Host+skillsBase+route, "application/json", bytes.NewReader(data)); err == nil {
					res.Body.Close()
				}
			}
			go func() {
				if res, err := client.Get(link); err == nil {
					res.Body.Close()
				}
				res, err := client.Get("http://" + u.Host + skillsBase + "/pending")
				if err != nil {
					t.Error(err)
					return
				}
				defer res.Body.Close()
				var review SkillReview
				if err := json.NewDecoder(res.Body).Decode(&review); err != nil {
					t.Error(err)
					return
				}
				go post("/add", map[string]any{"digest": review.Skill.Digest, "targets": targetsOf(review, PrimaryTarget)})
				for i := 0; i < 500; i++ {
					if _, err := os.Stat(started); err == nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				if reason == "" {
					stop() // Like the 30 minutes running out.
				} else {
					post("/close", map[string]string{"reason": reason})
				}
			}()
			return nil
		})
		if err != nil || outcome.Status != "added" || len(outcome.Change.Saved) != 1 {
			t.Errorf("%q during a save gave %q with %d saved: %v", reason, outcome.Status, len(outcome.Change.Saved), err)
		}
	}
}

func TestACrashWhileSavingEndsTheReview(t *testing.T) {
	desk := newSkillDesk(Library{}, &SkillRequest{})
	func() {
		defer func() { _ = recover() }()
		_, _ = desk.save(func() (SkillChange, error) { panic("crash") }, func(SkillChange) { t.Error("a crash was reported as saved") })
	}()
	if got := desk.result(); got.Status != "closed" {
		t.Fatalf("gave %+v", got)
	}
}
