package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/griffinclark/vbear/internal/harness"
)

func TestLargeExpandedJSONExportCanBeReimported(t *testing.T) {
	r := harness.Release{Name: "Fixture", Version: "1", Source: "test", Files: []harness.File{
		{Path: "AGENTS.md", Content: strings.Repeat("<", (4<<20)+1)}, {Path: "lifecycle.md", Content: "Review."},
	}}
	p := filepath.Join(t.TempDir(), "export.json")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.NewEncoder(f).Encode(r); err != nil {
		t.Fatal(err)
	}
	length, err := f.Seek(0, io.SeekCurrent)
	if err != nil || length <= 24<<20 {
		t.Fatal("fixture failed to cross the old raw limit")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := readRelease(p)
	if err != nil || got.Files[0].Content != r.Files[0].Content {
		t.Fatalf("valid portable JSON export failed to reopen: %v", err)
	}
}
