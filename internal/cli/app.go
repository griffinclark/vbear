// Package cli implements the vbear command line.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

	"golang.org/x/term"

	"github.com/griffinclark/vbear/internal/harness"
)

type App struct {
	Version string
	In      io.Reader
	Out     io.Writer
	Err     io.Writer
	JSON    bool
	OpenURL func(string) error
	// Interactive replaces terminal detection in tests.
	Interactive func() bool
}

func New(version string, in io.Reader, out, errOut io.Writer) *App {
	return &App{Version: version, In: in, Out: out, Err: errOut}
}

var commandDescriptions = []struct{ Name, Description string }{
	{"init", "Set up vbear here: create your harness, register this project and connect your agents."},
	{"harness", "Open the harness editor, publish releases and manage projects."},
	{"run", "Start Claude Code or Codex in this project with your harness."},
	{"skill", "Add a skill from a file, and list, remove or export skills."},
	{"tool", "Run a harness tool in this project."},
	{"version", "Print the vbear version."},
	{"help", "Show this help."},
}

const movingHarnessURL = "https://github.com/griffinclark/vbear/blob/main/docs/moving-a-harness.md"

// Commands and options of the hosted service that earlier versions used.
var (
	removedCommands = []string{"login", "logout", "whoami", "team", "template", "scan", "import", "adopt", "status", "diff", "pull",
		"push", "sync", "render", "doctor", "resolve", "release", "mcp", "populate", "change"}
	removedOptions = []string{"--api", "--team", "--managed-skills-mcp"}
)

func removedError(what string) error {
	return fmt.Errorf("%s is not in this version. vbear now works only on this computer and has no accounts or teams. To move a harness to another computer, see %s", what, movingHarnessURL)
}

func (a *App) Run(args []string) int {
	if len(args) > 0 && args[0] == "--json" {
		a.JSON = true
		args = args[1:]
	}
	if len(args) == 0 && a.isInteractive() && !a.JSON {
		args = []string{"harness", "ui"}
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		a.printHelp()
		return 0
	}
	name, args := args[0], args[1:]
	switch {
	case slices.Contains(removedOptions, name), slices.Contains(removedCommands, name):
		return a.fail(removedError("vbear " + name))
	case name == "version" || name == "--version":
		return a.emit(map[string]any{"version": a.Version}, "vbear "+a.Version)
	}
	// Tools and agents receive their own --help.
	launches := name == "tool" || name == "run" && len(args) > 0 && (args[0] == "codex" || args[0] == "claude") ||
		name == "harness" && len(args) >= 3 && args[0] == "run"
	if !launches && hasHelp(args) {
		if a.printCommandHelp(name) {
			return 0
		}
	}
	if err := a.dispatch(context.Background(), name, args); err != nil {
		return a.fail(err)
	}
	return 0
}

func (a *App) dispatch(ctx context.Context, name string, args []string) error {
	switch name {
	case "init":
		return a.initCommand(ctx, args)
	case "harness":
		return a.harnessCommand(ctx, args)
	case "skill":
		return a.skillCommand(ctx, args)
	case "tool":
		return a.toolCommand(args)
	case "run":
		return a.runAgent(ctx, args)
	default:
		return fmt.Errorf("unknown command %q; run vbear help to see the commands", name)
	}
}

// runAgent starts an agent in the project that contains the working directory.
func (a *App) runAgent(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "codex" && args[0] != "claude") {
		return errors.New("usage: vbear run claude|codex [AGENT ARGUMENTS...]")
	}
	pin, err := pinnedHarness(ctx)
	if err != nil {
		return fmt.Errorf("read repository harness receipt: %w", err)
	}
	if pin.Root == "" {
		return errors.New("vbear run works inside a Git repository; go to your project and try again")
	}
	if pin.Installed == "" {
		l, err := harness.OpenLibrary()
		if err != nil {
			return err
		}
		catalog, err := l.Catalog()
		if err != nil {
			return err
		}
		if row, ok := catalog.FindRepository(pin.Root); !ok || row.Mode != harness.PersonalMode {
			return fmt.Errorf("vbear is not set up in %s; run vbear init there first", pin.Root)
		}
	}
	return a.harnessCommand(ctx, append([]string{"run", pin.Root}, args...))
}

func (a *App) printHelp() {
	fmt.Fprintln(a.Out, "Usage: vbear [--json] <command> [options]")
	fmt.Fprintln(a.Out, "\nRun vbear in one of your projects to set up in your browser, or vbear init to set up here.\n\nCommands:")
	for _, item := range commandDescriptions {
		fmt.Fprintf(a.Out, "  %-10s %s\n", item.Name, item.Description)
	}
}

func (a *App) printCommandHelp(name string) bool {
	for _, item := range commandDescriptions {
		if item.Name != name {
			continue
		}
		fmt.Fprintf(a.Out, "Usage: vbear %s [options]\n\n%s\n", name, item.Description)
		switch name {
		case "harness":
			fmt.Fprint(a.Out, "\n", harnessHelp, "\n")
		case "init":
			fmt.Fprint(a.Out, "\n", initHelp, "\n")
		case "skill":
			fmt.Fprint(a.Out, "\n", skillHelp, "\n")
		case "run":
			fmt.Fprintln(a.Out, "\nvbear run claude|codex [AGENT ARGUMENTS...]")
		}
		return true
	}
	return false
}

func (a *App) flagSet(name string) *flag.FlagSet {
	set := flag.NewFlagSet("vbear "+name, flag.ContinueOnError)
	set.SetOutput(a.Err)
	return set
}

func (a *App) isInteractive() bool {
	if a.Interactive != nil {
		return a.Interactive()
	}
	in, inOK := a.In.(*os.File)
	out, outOK := a.Out.(*os.File)
	return inOK && outOK && term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(out.Fd()))
}

func hasHelp(args []string) bool {
	return slices.Contains(args, "--help") || slices.Contains(args, "-h")
}

func (a *App) emit(value any, human string) int {
	if a.JSON {
		encoded, err := json.Marshal(value)
		if err != nil {
			return a.fail(err)
		}
		fmt.Fprintln(a.Out, string(encoded))
	} else if human != "" {
		fmt.Fprintln(a.Out, human)
	}
	return 0
}

func (a *App) emitValue(value any, human string) error {
	if a.emit(value, human) != 0 {
		return errors.New("output failed")
	}
	return nil
}

func (a *App) fail(err error) int {
	var exit exitStatusError
	if errors.As(err, &exit) {
		return exit.code
	}
	if a.JSON {
		encoded, _ := json.Marshal(map[string]any{"error": map[string]any{"message": err.Error()}})
		fmt.Fprintln(a.Err, string(encoded))
	} else {
		fmt.Fprintln(a.Err, "vbear:", err)
	}
	return 1
}
