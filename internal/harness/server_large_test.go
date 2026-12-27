package harness

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// JSON escapes can make a valid release several times larger in transit.
func TestLocalLibraryServesLargeEscapedRelease(t *testing.T) {
	l := fixtureLibrary(t)
	r, _ := testRelease(t, "1")
	r.Files[0].Content = strings.Repeat("<", (4<<20)+1)
	digest, err := r.Digest()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"base": "", "release": r})
	if err != nil || len(raw) <= 24<<20 {
		t.Fatal("the fixture is not large enough", err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", apiBase+"/releases", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	l.api(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), digest) {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	l.api(w, httptest.NewRequest("GET", apiBase+"/releases/"+digest, nil))
	var saved Release
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &saved) != nil {
		t.Fatalf("read: %d", w.Code)
	}
	if err := requireDigest(saved, digest); err != nil {
		t.Fatal(err)
	}
}
