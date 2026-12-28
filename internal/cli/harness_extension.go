package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/griffinclark/vbear/internal/harness"
)

const extensionHelp = `vbear harness extension show [REPOSITORY]
vbear harness extension import REPOSITORY SOURCE_DIRECTORY VERSION [--base DIGEST] [--also REPOSITORY]
vbear harness extension export REPOSITORY DESTINATION_DIRECTORY

A repository extension stores one repository's project.md, project.json,
skills/, documents/, tools/ and adapters/ in the private library. It is keyed
by the checkout's normalized origin remote, so every clone and worktree of the
repository shares it. A fork with no extensions of its own uses those of its
upstream remote. Agents read it through vbear's MCP server. An import into a
repository other than the current one must name it in --also.`

const configHelp = `vbear harness config [DIRECTORY|REPOSITORY] [--on NAME[,NAME...]] [--off NAME[,NAME...]] [--also REPOSITORY]

List the subharnesses a project can use, or switch them on and off. The name
"project" stands for the project's own rules. New chats follow the change.
Every clone, worktree and fork of the repository shares the list, and nothing
is written to the repository. Switching anything in a project other than the
current one is refused until --also names it.`

const toolHelp = `Usage: vbear tool NAME [ARGUMENTS...]
       vbear tool --list

Run a harness tool from the selected release or repository extension for the
current checkout. The tool receives HARNESS_PROJECT_ROOT, HARNESS_CONFIG_DIR
(the repository extension) and HARNESS_STATE_DIR (private per-repository state).`

// exitStatusError carries a child process exit status through App.fail.
type exitStatusError struct{ code int }

func (e exitStatusError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

func workingSelection(l harness.Library, dir string) (harness.Selection, error) {
	if dir == "" {
		var err error
		if dir, err = os.Getwd(); err != nil {
			return harness.Selection{}, err
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return harness.Selection{}, err
	}
	return l.Select(dir)
}

func (a *App) toolCommand(args []string) error {
	l, err := harness.OpenLibrary()
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(a.Out, toolHelp)
		return nil
	}
	sel, err := workingSelection(l, "")
	if err != nil {
		return err
	}
	if args[0] == "--list" {
		tools := sel.ListTools()
		if a.JSON {
			return a.printHarness(tools)
		}
		for _, t := range tools {
			fmt.Fprintf(a.Out, "%-32s %s\n", t.Name, t.Source)
		}
		return nil
	}
	cmd, err := l.ToolCommand(sel, args[0], args[1:])
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.In, a.Out, a.Err
	if err = cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if exit.ExitCode() >= 0 {
				return exitStatusError{exit.ExitCode()}
			}
			if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				return exitStatusError{128 + int(status.Signal())}
			}
		}
		return err
	}
	return nil
}

func (a *App) harnessAgentCommand(l harness.Library, command string, args []string) error {
	switch command {
	case "mcp":
		return l.ServeAgentMCP(a.In, a.Out)
	case "hook":
		part := 0
		if len(args) == 2 && args[0] == "--part" {
			part, _ = strconv.Atoi(args[1])
		}
		if len(args) > 0 && part < 1 {
			return errors.New("usage: vbear harness hook [--part NUMBER]")
		}
		return l.ServeAgentHook(a.In, a.Out, part)
	case "context":
		usage := errors.New("usage: vbear harness context [DIRECTORY] [--read PATH]")
		flags := a.flagSet("harness context")
		read := flags.String("read", "", "print one file that the context names, such as project.md or skills/NAME/SKILL.md")
		positional, rest := splitFlags(args)
		if err := flags.Parse(rest); err != nil {
			return err
		}
		if positional = append(positional[:len(positional):len(positional)], flags.Args()...); len(positional) > 1 {
			return usage
		}
		dir, err := filepath.Abs(append(positional, ".")[0])
		if err != nil {
			return err
		}
		if *read != "" {
			value, err := l.AgentDispatch("read_document", map[string]string{"workspace": dir, "path": *read})
			if err != nil {
				return err
			}
			if a.JSON {
				return a.printHarness(value)
			}
			_, err = fmt.Fprintln(a.Out, value["content"])
			return err
		}
		value, err := l.AgentDispatch("get_harness", map[string]string{"workspace": dir})
		if err != nil {
			return err
		}
		if a.JSON {
			return a.printHarness(value)
		}
		fmt.Fprintln(a.Out, l.HookContext(dir))
		return nil
	case "state-dir":
		if len(args) > 1 {
			return errors.New("usage: vbear harness state-dir [DIRECTORY]")
		}
		dir := ""
		if len(args) == 1 {
			dir = args[0]
		}
		sel, err := workingSelection(l, dir)
		if err != nil {
			return err
		}
		if sel.Repository == "" {
			return errors.New("this checkout has no origin remote")
		}
		state, err := l.StateDir(sel.Repository)
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Out, state)
		return nil
	case "test-tools":
		flags := a.flagSet("harness test-tools")
		nodeProject := flags.String("node-project", "", "package directory whose TypeScript the AST tool tests use")
		release := flags.String("release", "", "exported general harness to test in place of the selected release")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() > 1 || flags.NArg() == 1 && *release != "" {
			return errors.New("usage: vbear harness test-tools [--node-project DIRECTORY] [DIRECTORY | --release EXPORTED_DIRECTORY]")
		}
		var files []harness.File
		what := *release
		if what != "" {
			var err error
			if files, err = harness.ReleaseFiles(what); err != nil {
				return err
			}
		} else {
			sel, err := workingSelection(l, flags.Arg(0))
			if err != nil {
				return err
			}
			files, what = sel.Release.Files, fmt.Sprintf("%s %s (%s)", sel.Name, sel.Version, sel.Digest)
		}
		scratch, err := os.MkdirTemp("", "vbear-tool-tests-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratch)
		if *nodeProject != "" {
			if *nodeProject, err = filepath.Abs(*nodeProject); err != nil {
				return err
			}
		}
		cmds, err := l.TestCommands(files, filepath.Join(scratch, "release"), *nodeProject)
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Out, "Testing tools of", what)
		for _, cmd := range cmds {
			fmt.Fprintln(a.Out, "$", strings.Join(cmd.Args, " "))
			cmd.Stdout, cmd.Stderr = a.Out, a.Err
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("%s: %w", strings.Join(cmd.Args, " "), err)
			}
		}
		fmt.Fprintln(a.Out, "All release tool tests passed.")
		return nil
	case "agent-setup":
		flags := a.flagSet("harness agent-setup")
		binary := flags.String("binary", "", "vbear executable the agent plugins start")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if *binary == "" {
			var err error
			if *binary, err = harness.StableBinary(); err != nil {
				return err
			}
		}
		// Agents run it from any folder, so find it now and keep the full path.
		found, err := exec.LookPath(*binary)
		if err != nil {
			return err
		}
		if *binary, err = filepath.Abs(found); err != nil {
			return err
		}
		claude, codex, err := harness.AgentHomes()
		if err != nil {
			return err
		}
		// First, because a file vbear didn't write stops it before any change.
		written, err := harness.InstallCommands(*binary, claude, codex)
		if err != nil {
			return err
		}
		plugins, err := l.AgentSetup(*binary)
		if err != nil {
			return err
		}
		written = append(written, plugins...)
		return a.emitValue(map[string]any{"binary": *binary, "files": written}, "Agent plugins now start "+*binary+". Update the Claude plugin with `claude plugin update vbear@vbear-local` and open fresh sessions.")
	case "extension":
		return a.harnessExtensionCommand(l, args)
	case "config":
		return a.harnessConfigCommand(l, args)
	case "subharness":
		return a.harnessSubharnessCommand(l, args)
	}
	return errors.New(harnessHelp)
}

// splitFlags separates leading positional arguments from trailing flags.
func splitFlags(args []string) (positional, flags []string) {
	for i, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return args[:i], args[i:]
		}
	}
	return args, nil
}

// nameList collects names from a comma-separated flag that may repeat.
func nameList(list *[]string) func(string) error {
	return func(value string) error {
		for _, name := range strings.Split(value, ",") {
			if name = strings.TrimSpace(name); name == "" {
				return errors.New("expected names separated by commas")
			}
			*list = append(*list, name)
		}
		return nil
	}
}

// currentProject identifies the project of the working directory. It is empty
// in a folder without one, where named projects can still be used.
func currentProject(l harness.Library) string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	id, _ := l.ResolveRepository(dir)
	return id
}

func (a *App) harnessConfigCommand(l harness.Library, args []string) error {
	var on, off, also []string
	flags := a.flagSet("harness config")
	flags.Func("on", "subharnesses to switch on", nameList(&on))
	flags.Func("off", "subharnesses to switch off", nameList(&off))
	flags.Func("also", "other projects the user agreed to change", nameList(&also))
	positional, rest := splitFlags(args)
	if err := flags.Parse(rest); err != nil {
		return err
	}
	if positional = append(positional[:len(positional):len(positional)], flags.Args()...); len(positional) > 1 {
		return errors.New(configHelp)
	}
	target := append(positional, ".")[0]
	if !harness.ValidRepositoryID(target) {
		var err error
		if target, err = filepath.Abs(target); err != nil {
			return err
		}
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			return fmt.Errorf("%s is neither a directory nor a repository identity", target)
		}
	}
	project, err := l.ProjectConfig(target)
	if err != nil {
		return err
	}
	if len(on)+len(off) > 0 {
		reach := harness.Reach{Here: currentProject(l), Also: also}
		if err := reach.Check(project.Repository, project.Repository); err != nil {
			return err
		}
		if err := l.SwitchExtensions(project.Repository, on, off); err != nil {
			return err
		}
		if len(on) > 0 {
			a.noteWithoutGeneral(l)
		}
		if project, err = l.ProjectConfig(target); err != nil {
			return err
		}
	}
	if a.JSON {
		return a.printHarness(project)
	}
	fmt.Fprintln(a.Out, "Subharnesses for", project.Repository)
	for _, e := range project.Extensions {
		mark, note := " ", ""
		if e.On {
			mark = "x"
		} else if e.Suggested {
			note = " · Suggested"
		}
		fmt.Fprintf(a.Out, "[%s] %s (%s)%s\n    %s\n", mark, e.Title, e.Name, note, e.Description)
	}
	if len(project.Extensions) == 0 {
		fmt.Fprintln(a.Out, "None yet. Add one with vbear harness subharness save.")
	}
	if len(on)+len(off) > 0 {
		fmt.Fprintln(a.Out, "New chats in this project follow the change.")
	}
	return nil
}

func (a *App) harnessExtensionCommand(l harness.Library, args []string) error {
	if len(args) == 0 {
		return errors.New(extensionHelp)
	}
	repoID := func(value string) (string, error) {
		if harness.ValidRepositoryID(value) {
			return value, nil
		}
		dir, err := filepath.Abs(value)
		if err != nil {
			return "", err
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return "", fmt.Errorf("%s is neither a repository identity nor a checkout", value)
		}
		return l.ResolveRepository(dir)
	}
	switch args[0] {
	case "show":
		target := "."
		if len(args) == 2 {
			target = args[1]
		} else if len(args) > 2 {
			return errors.New(extensionHelp)
		}
		id, err := repoID(target)
		if err != nil {
			return err
		}
		ext, digest, err := l.SelectedExtension(id)
		if err != nil {
			return err
		}
		if ext == nil {
			return fmt.Errorf("no repository extension is selected for %s", id)
		}
		files := []string{}
		for _, f := range ext.Files {
			files = append(files, f.Path)
		}
		value := map[string]any{"repository": id, "version": ext.Version, "digest": digest, "files": files}
		if a.JSON {
			return a.printHarness(value)
		}
		fmt.Fprintf(a.Out, "%s %s %s\n", id, ext.Version, digest)
		for _, f := range files {
			fmt.Fprintln(a.Out, "  "+f)
		}
		return nil
	case "import":
		flags := a.flagSet("harness extension import")
		base := flags.String("base", "", "currently selected extension digest")
		var also []string
		flags.Func("also", "other repositories the user agreed to change", nameList(&also))
		rest := []string{}
		for i := 1; i < len(args); i++ {
			if strings.HasPrefix(args[i], "--") {
				if err := flags.Parse(args[i:]); err != nil {
					return err
				}
				rest = append(rest, flags.Args()...)
				break
			}
			rest = append(rest, args[i])
		}
		if len(rest) != 3 {
			return errors.New(extensionHelp)
		}
		id, err := repoID(rest[0])
		if err != nil {
			return err
		}
		if err := (harness.Reach{Here: currentProject(l), Also: also}).Check(id, id); err != nil {
			return err
		}
		ext, err := harness.ExtensionFromDirectory(id, rest[2], rest[1])
		if err != nil {
			return err
		}
		digest, err := l.SaveExtension(ext, *base)
		if err != nil {
			return err
		}
		return a.emitValue(map[string]any{"repository": id, "version": rest[2], "digest": digest, "files": len(ext.Files)},
			fmt.Sprintf("Selected repository extension %s %s for %s (%d files).", rest[2], digest, id, len(ext.Files)))
	case "export":
		if len(args) != 3 {
			return errors.New(extensionHelp)
		}
		id, err := repoID(args[1])
		if err != nil {
			return err
		}
		ext, _, err := l.SelectedExtension(id)
		if err != nil {
			return err
		}
		if ext == nil {
			return fmt.Errorf("no repository extension is selected for %s", id)
		}
		if err := harness.WriteExtensionDirectory(*ext, args[2]); err != nil {
			return err
		}
		return a.emitValue(map[string]any{"repository": id, "directory": args[2]}, "Exported "+id+" to "+args[2])
	}
	return errors.New(extensionHelp)
}
