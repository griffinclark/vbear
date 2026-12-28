package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/griffinclark/vbear/internal/harness"
)

type sessionHook struct {
	Command string
	// Codex reads its own limit for each hook, in tokens.
	Limit int `json:"additionalContextLimit"`
}

// sessionHooks returns the SessionStart hooks that agent-setup wrote for host.
func (f *initFixture) sessionHooks(host string) []sessionHook {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.home, "vbear data", "agent-integration", host, "plugins", "vbear", "hooks", "hooks.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	var file struct {
		Hooks struct {
			SessionStart []struct{ Hooks []sessionHook }
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		f.t.Fatal(err)
	}
	var hooks []sessionHook
	for _, group := range file.Hooks.SessionStart {
		hooks = append(hooks, group.Hooks...)
	}
	if len(hooks) == 0 {
		f.t.Fatalf("no SessionStart hooks in %s", data)
	}
	return hooks
}

// start runs one hook as an agent does and returns the context it adds.
func (f *initFixture) start(h sessionHook) string {
	f.t.Helper()
	_, args, ok := strings.Cut(h.Command, " harness hook")
	if !ok {
		f.t.Fatalf("unexpected hook command %q", h.Command)
	}
	payload, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "cwd": f.project})
	input := string(payload)
	code, out, errOut := f.run(&input, append([]string{"harness", "hook"}, strings.Fields(args)...)...)
	if code != 0 || errOut != "" {
		f.t.Fatalf("%s: exit %d, %s", h.Command, code, errOut)
	}
	if out == "" {
		return ""
	}
	var reply struct {
		HookSpecificOutput struct{ AdditionalContext string }
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		f.t.Fatal(err, out)
	}
	return reply.HookSpecificOutput.AdditionalContext
}

// longRules has numbered paragraphs, so a missing one is easy to name.
func longRules(size int) (string, []string) {
	var b strings.Builder
	var rules []string
	for i := 0; b.Len() < size; i++ {
		rule := fmt.Sprintf("Rule %04d. Zoë’s agents check the result before they say that it is done.", i)
		rules = append(rules, rule)
		b.WriteString(rule + "\n\n")
	}
	return b.String(), rules
}

// Claude Code swaps a hook's context for a short preview above 10,000
// characters, and Codex does the same above about 2,500 tokens of 4 bytes
// unless the hook sets its own limit.
func TestStartupRulesReachTheAgentsWhole(t *testing.T) {
	f := newInitFixture(t, "claude")
	f.must("init", "--yes")
	text, rules := longRules(17500)
	f.newRelease("2.0.0", harness.File{Path: "AGENTS.md", Content: text}, harness.File{Path: "lifecycle.md", Content: "Work in order."})

	var claude strings.Builder
	for _, h := range f.sessionHooks("claude") {
		part := f.start(h)
		if n := len(utf16.Encode([]rune(part))); n > 10000 {
			t.Errorf("%s: Claude Code cuts off %d characters", h.Command, n)
		}
		claude.WriteString(part)
	}
	var codex strings.Builder
	for _, h := range f.sessionHooks("codex") {
		part := f.start(h)
		limit := h.Limit
		if limit == 0 {
			limit = 2500
		}
		if len(part) > 4*limit {
			t.Errorf("%s: Codex cuts off %d bytes at %d tokens", h.Command, len(part), limit)
		}
		codex.WriteString(part)
	}
	for host, got := range map[string]string{"Claude Code": claude.String(), "Codex": codex.String()} {
		for _, rule := range rules {
			if n := strings.Count(got, rule); n != 1 {
				t.Fatalf("%s received %q %d times", host, rule, n)
			}
		}
	}
}
