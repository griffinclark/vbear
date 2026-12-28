package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/griffinclark/vbear/internal/harness"
)

const initHelp = `vbear init [--yes]

Run it in each project. The first time, it creates your harness. Every time, it
registers the project and offers to connect Claude Code and Codex. It is safe to
run again: it never replaces a harness, a registration or a pinned release.

  --yes  connect the agents without asking`

type initReport struct {
	Harness harness.HarnessSetup `json:"harness"`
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

// connecting completes "Connecting them will:" for each agent.
var connecting = map[string]string{
	"claude": "install the local vbear plugin and the /vbear- commands.\nYour harness will apply in every project you open.",
	"codex":  "add vbear to your Codex settings and the /vbear- commands.\nYour harness will apply in projects you register.",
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
	pin, err := harness.ReadPin(ctx, "")
	if err != nil {
		return err
	}
	owned, err := pin.Skills()
	if err != nil {
		return err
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
	made, err := l.SetUpHarness(owned)
	if err != nil {
		return err
	}
	report.Harness = made
	if !made.Created {
		a.say("Using your harness, %s %s.", made.Name, made.Version)
		return nil
	}
	a.say("Created your harness from the starter (%s, %s).", count(made.Rules, "rule file"), count(made.Skills, "skill"))
	for _, name := range made.LeftOut {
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

func (a *App) initProject(l harness.Library, pin harness.Pin, owned map[string]string, report *initReport) error {
	status, err := l.SetUpProject(pin, owned)
	if errors.As(err, new(harness.ProjectClash)) {
		return fmt.Errorf("%w, then run vbear init again. vbear harness ui edits your harness", err)
	}
	if err != nil {
		return err
	}
	report.Project.Path, report.Project.Status = pin.Root, status
	name := filepath.Base(pin.Root)
	switch status {
	case harness.ProjectNone:
		a.say("This folder is not in a Git repository, so no project was registered. Run vbear init inside a project to register it.")
	case harness.ProjectAlready:
		a.say("%s is already registered.", name)
	case harness.ProjectPinned:
		a.say("%s is pinned to harness release %s, so it keeps that one. To use your own harness there instead, run vbear harness register %s.", name, pin.Version, shellWord(pin.Root))
	default:
		a.say("Registered %s.", name)
	}
	return nil
}

func shellWord(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// initAgents connects the agents on this computer and reports whether one of
// them failed. An agent that is already connected is refreshed without asking.
func (a *App) initAgents(l harness.Library, yes bool, report *initReport) (failed bool) {
	agents := slices.DeleteFunc(l.Agents(), func(item harness.Agent) bool { return !item.Found() })
	if len(agents) == 0 {
		a.say("\nClaude Code and Codex were not found. After you install one, run vbear init again to connect it.")
		return false
	}
	ready, waiting := []harness.Agent{}, []harness.Agent{}
	for _, item := range agents {
		if item.Connected() {
			ready = append(ready, item)
		} else {
			waiting = append(waiting, item)
		}
	}
	if len(waiting) > 0 && !yes && !a.confirmAgents(waiting) {
		for _, item := range waiting {
			report.Agents = append(report.Agents, agentReport{Name: item.Command, Status: "skipped"})
		}
		waiting = nil
	}
	binary, err := harness.StableBinary()
	for _, item := range append(ready, waiting...) {
		row := agentReport{Name: item.Command, Status: "connected"}
		problem := err
		if problem == nil {
			problem = item.Connect(binary)
		}
		if problem != nil {
			failed = true
			row.Status, row.Reason = "failed", problem.Error()
			a.say("\nCould not connect %s:\n%s\nFix this, then run vbear init again.", item.Name, problem)
		} else if slices.ContainsFunc(ready, func(r harness.Agent) bool { return r.Command == item.Command }) {
			a.say("%s is already connected.", item.Name)
		} else {
			a.say("Connected %s.", item.Name)
		}
		report.Agents = append(report.Agents, row)
	}
	return failed
}

func (a *App) confirmAgents(agents []harness.Agent) bool {
	names := []string{}
	for _, item := range agents {
		names = append(names, item.Name)
	}
	pronoun, question := "it", "Connect it?"
	if len(agents) > 1 {
		pronoun, question = "them", "Connect both?"
	}
	a.say("\nFound %s. Connecting %s will:", strings.Join(names, " and "), pronoun)
	for _, item := range agents {
		a.say("  %-12s  %s", item.Name, strings.ReplaceAll(connecting[item.Command], "\n", "\n"+strings.Repeat(" ", 16)))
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
