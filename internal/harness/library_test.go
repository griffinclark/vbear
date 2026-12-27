package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"testing"
)

func fixtureLibrary(t *testing.T) Library {
	t.Helper()
	t.Setenv("VBEAR_DATA_DIR", t.TempDir())
	l, err := OpenLibrary()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestCaptureInstallRestoreAndReopen(t *testing.T) {
	l := fixtureLibrary(t)
	r, a := testRelease(t, "1")
	if _, err := l.Publish("", r); err != nil {
		t.Fatal(err)
	}
	repo := receivingRepo(t)
	if err := l.RepositoryAction("install", repo, a); err != nil {
		t.Fatal(err)
	}
	testPut(t, repo, ".agent-harness/AGENTS.md", "Reviewed portable change.")
	if _, err := ImportCheckout(repo); err == nil {
		t.Fatal("restored locally changed content with old receipt")
	}
	r2, err := Capture(repo, r, "2", []string{"AGENTS.md"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := l.Publish(a, r2)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.RepositoryAction("install", repo, b); err != nil {
		t.Fatal(err)
	}
	restored, err := ImportCheckout(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err = requireDigest(restored, b); err != nil {
		t.Fatal(err)
	}
	fresh := fixtureLibrary(t)
	if got, err := fresh.Publish("", restored); err != nil || got != b {
		t.Fatalf("restore=%v %v", got, err)
	}
	// Simulate the repository transaction succeeding before the library receipt is updated.
	if err = rollback(repo); err != nil {
		t.Fatal(err)
	}
	if err = l.RepositoryAction("rollback", repo, b); err != nil {
		t.Fatal(err)
	}
	if err = l.RepositoryAction("verify", repo, a); err != nil {
		t.Fatal(err)
	}
	if _, err = Capture(repo, r, "3", []string{"state/board.json"}); err == nil {
		t.Fatal("captured private state")
	}
	if _, err = l.Publish("", r); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale head: %v", err)
	}
}

func TestPrivateLocalSession(t *testing.T) {
	l := fixtureLibrary(t)
	public := t.TempDir()
	testPut(t, public, "index.html", "vbear UI")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- l.Serve(ctx, os.DirFS(public), 0, func(link string) error { ready <- link; return nil })
	}()
	var link string
	select {
	case link = <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	base := "http://" + u.Host
	res, err := http.Get(base + apiBase)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal(res.Status)
	}
	jar, _ := cookiejar.New(nil)
	c := http.Client{Jar: jar}
	res, err = c.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.Status)
	}
	r, _ := testRelease(t, "1")
	data, _ := json.Marshal(map[string]any{"base": "", "release": r})
	req, _ := http.NewRequest("POST", base+apiBase+"/releases", bytes.NewReader(data))
	req.Header.Set("Origin", base)
	req.Header.Set("Content-Type", "application/json")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.Status)
	}
	req, _ = http.NewRequest("GET", base+apiBase, nil)
	req.Header.Set("Origin", "https://unrelated.invalid")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal(res.Status)
	}
	cancel()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}
