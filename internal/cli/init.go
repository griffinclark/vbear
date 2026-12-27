package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/griffinclark/vbear/internal/harness"
	"github.com/griffinclark/vbear/starter"
)

const initHelp = `vbear init [--yes]

Run it in each project. The first time, it creates your harness. Every time, it
registers the project and offers to connect Claude Code and Codex. It is safe to
run again: it never replaces a harness, a registration or a pinned release.

  --yes  connect the agents without asking`

type initReport struct {
	Harness struct {
		Name    string   `json:"name"`
		Version string   `json:"version"`
		Digest  string   `json:"digest"`
		Created bool     `json:"created"`
		LeftOut []string `json:"left_out,omitempty"`
	} `json:"harness"`
	Project struct {
		Path   string `json:"path,omitempty"`
		Status string `json:"status"`
	} `json:"project"`
	Agents []agentReport `json:"agents"`
}

type agentReport struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// An agent that init can connect. what completes "Connecting them will:".
type agent struct {
	command, name, what string
	connected           func() bool
	connect             func(binary string) error
}

func (a *App) initCommand(ctx context.Context, args []string) error {
	flags := a.flagSet("init")
	yes := flags.Bool("yes", false, "connect the agents without asking")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: vbear init [--yes]")
	}
	l, err := harness.OpenLibrary()
	if err != nil {
		return err
	}
	// Read the project first, so a problem there leaves everything unchanged.
	pin, err := pinnedHarness(ctx)
	if err != nil {
		return err
	}
	owned := map[string]string{}
	if pin.Root != "" {
		if owned, err = harness.ProjectSkills(pin.Root); err != nil {
			return fmt.Errorf("read this project's skills: %w", err)
		}
	}
	report := initReport{Agents: []agentReport{}}
	if err := a.initHarness(l, owned, &report); err != nil {
		return err
	}
	if err := a.initProject(l, pin, owned, &report); err != nil {
		return err
	}
	failed := a.initAgents(l, *yes, &report)
	if a.JSON {
		if err := a.printHarness(report); err != nil {
			return err
		}
	} else {
		a.finishInit(report)
	}
	if failed {
		return exitStatusError{code: 1}
	}
	return nil
}

func (a *App) say(format string, args ...any) {
	if !a.JSON {
		fmt.Fprintf(a.Out, format+"\n", args...)
	}
}

func (a *App) initHarness(l harness.Library, owned map[string]string, report *initReport) error {
	catalog, err := l.Catalog()
	if err != nil {
		return err
	}
	if catalog.Primary != "" {
		r, err := l.Read(catalog.Primary)
		if err != nil {
			return err
		}
		report.Harness.Name, report.Harness.Version, report.Harness.Digest = r.Name, r.Version, catalog.Primary
		a.say("Using your harness, %s %s.", r.Name, r.Version)
		return nil
	}
	r, left, err := harness.NewRelease(starter.Files(), "My harness", "1.0.0", "Created by vbear init", owned)
	if err != nil {
		return err
	}
	digest, err := r.Digest()
	if err != nil {
		return err
	}
	// A problem with an agent is reported when init connects the agents.
	if _, err := l.Publish("", r); err != nil && !errors.Is(err, harness.ErrAgentRefresh) {
		return err
	}
	report.Harness.Name, report.Harness.Version, report.Harness.Digest = r.Name, r.Version, digest
	report.Harness.Created, report.Harness.LeftOut = true, left
	skills, err := l.ReleaseSkills(digest)
	if err != nil {
		return err
	}
	a.say("Created your harness from the starter (%s, %s).", count(len(r.Files)-len(skills), "rule file"), count(len(skills), "skill"))
	for _, name := range left {
		a.say("Left out the starter skill %s, because this project has its own at %s.", name, owned[name])
	}
	return nil
}

func count(n int, thing string) string {
	if n != 1 {
		thing += "s"
	}
	return fmt.Sprintf("%d %s", n, thing)
}

func (a *App) initProject(l harness.Library, pin dailyReport, owned map[string]string, report *initReport) error {
	if pin.Root == "" {
		report.Project.Status = "none"
		a.say("This folder is not in a Git repository, so no project was registered. Run vbear init inside a project to register it.")
		return nil
	}
	report.Project.Path = pin.Root
	name := filepath.Base(pin.Root)
	catalog, err := l.Catalog()
	if err != nil {
		return err
	}
	if row, ok := catalog.FindRepository(pin.Root); ok && row.Mode == harness.PersonalMode {
		report.Project.Status = "already_registered"
		a.say("%s is already registered.", name)
		return nil
	}
	if pin.Installed != "" {
		report.Project.Status = "pinned"
		a.say("%s is pinned to harness release %s, so it keeps that one. To use your own harness there instead, run vbear harness register %s.", name, pin.Version, shellWord(pin.Root))
		return nil
	}
	shared, err := l.ReleaseSkills(catalog.Primary)
	if err != nil {
		return err
	}
	clashes := []string{}
	for skill, file := range owned {
		if other, ok := shared[skill]; ok {
			clashes = append(clashes, fmt.Sprintf("  %s\n    your harness  %s\n    this project  %s", skill, other, file))
		}
	}
	if len(clashes) > 0 {
		sort.Strings(clashes)
		return fmt.Errorf("%s was not registered, because your harness and the project both have a skill named:\n%s\nRename one of the two, then run vbear init again. vbear harness ui edits your harness", name, strings.Join(clashes, "\n"))
	}
	if _, err := l.Register(pin.Root); err != nil && !errors.Is(err, harness.ErrAgentRefresh) {
		return err
	}
	report.Project.Status = "registered"
	a.say("Registered %s.", name)
	return nil
}

func shellWord(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// initAgents connects the agents on this computer and reports whether one of
// them failed. An agent that is already connected is refreshed without asking.
func (a *App) initAgents(l harness.Library, yes bool, report *initReport) (failed bool) {
	agents := []agent{
		{"claude", "Claude Code", "install the local vbear plugin and the /vbear- commands.\nYour harness will apply in every project you open.", harness.ClaudeConnected, l.ConnectClaude},
		{"codex", "Codex", "add vbear to your Codex settings and the /vbear- commands.\nYour harness will apply in projects you register.", l.CodexConnected, l.ConnectCodex},
	}
	agents = slices.DeleteFunc(agents, func(item agent) bool {
		_, err := exec.LookPath(item.command)
		return err != nil
	})
	if len(agents) == 0 {
		a.say("\nClaude Code and Codex were not found. After you install one, run vbear init again to connect it.")
		return false
	}
	ready, waiting := []agent{}, []agent{}
	for _, item := range agents {
		if item.connected() {
			ready = append(ready, item)
		} else {
			waiting = append(waiting, item)
		}
	}
	if len(waiting) > 0 && !yes && !a.confirmAgents(waiting) {
		for _, item := range waiting {
			report.Agents = append(report.Agents, agentReport{Name: item.command, Status: "skipped"})
		}
		waiting = nil
	}
	binary, err := harness.StableBinary()
	for _, item := range append(ready, waiting...) {
		row := agentReport{Name: item.command, Status: "connected"}
		problem := err
		if problem == nil {
			problem = item.connect(binary)
		}
		if problem != nil {
			failed = true
			row.Status, row.Reason = "failed", problem.Error()
			a.say("\nCould not connect %s:\n%s\nFix this, then run vbear init again.", item.name, problem)
		} else if slices.ContainsFunc(ready, func(r agent) bool { return r.command == item.command }) {
			a.say("%s is already connected.", item.name)
		} else {
			a.say("Connected %s.", item.name)
		}
		report.Agents = append(report.Agents, row)
	}
	return failed
}

func (a *App) confirmAgents(agents []agent) bool {
	names := []string{}
	for _, item := range agents {
		names = append(names, item.name)
	}
	pronoun, question := "it", "Connect it?"
	if len(agents) > 1 {
		pronoun, question = "them", "Connect both?"
	}
	a.say("\nFound %s. Connecting %s will:", strings.Join(names, " and "), pronoun)
	for _, item := range agents {
		a.say("  %-12s  %s", item.name, strings.ReplaceAll(item.what, "\n", "\n"+strings.Repeat(" ", 16)))
	}
	if a.JSON || !a.isInteractive() {
		a.say("To connect %s, run: vbear init --yes", pronoun)
		return false
	}
	fmt.Fprintf(a.Out, "%s [Y/n] ", question)
	answer, err := bufio.NewReader(a.In).ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && answer != "") {
		fmt.Fprintln(a.Out)
		return false
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "", "y", "yes":
		return true
	}
	a.say("Nothing was connected. Run vbear init again when you are ready.")
	return false
}

func (a *App) finishInit(report initReport) {
	connected := slices.ContainsFunc(report.Agents, func(row agentReport) bool { return row.Status == "connected" })
	a.say("")
	if connected {
		where := "a project"
		if report.Project.Path != "" {
			where = filepath.Base(report.Project.Path)
		}
		a.say("Open a new chat in %s and ask:\n  \"Which vbear harness is active here?\"", where)
	}
	a.say("Edit your harness: vbear harness ui")
}
