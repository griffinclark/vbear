package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/griffinclark/vbear/internal/harness"
)

func TestHarnessStatus(t *testing.T) {
	a, library, out, _ := hostFixture(t)
	a.JSON = false
	status := func() string {
		t.Helper()
		out.Reset()
		if err := a.harnessCommand(context.Background(), []string{"status"}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if text := status(); !strings.Contains(text, "vbear init") {
		t.Fatalf("an empty library should lead to vbear init: %q", text)
	}
	release := harness.Release{Name: "Status fixture", Version: "local-v2", Source: "fixture", Files: []harness.File{{Path: "AGENTS.md", Content: "Read."}, {Path: "lifecycle.md", Content: "Verify."}}}
	digest, err := library.Publish("", release)
	if err != nil {
		t.Fatal(err)
	}
	if text := status(); !strings.Contains(text, "local-v2") || strings.Count(text, digest) != 2 {
		t.Fatalf("status = %q", text)
	}
	a.JSON = true
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(status()), &fields); err != nil || fields["current"] == nil || fields["releases"] == nil {
		t.Fatalf("JSON status = %v, %v", fields, err)
	}
}
