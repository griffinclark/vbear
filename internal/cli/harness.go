package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/internal/harness"
)

const harnessHelp = `vbear harness ui [--no-open] [--port PORT] [--assets DIRECTORY]
vbear harness import RELEASE.json|REPOSITORY
vbear harness export DESTINATION.json [DIGEST]
vbear harness capture REPOSITORY NEW_VERSION RELATIVE_FILE [...]
vbear harness status
vbear harness primary [DIGEST]
vbear harness register REPOSITORY
vbear harness view REPOSITORY
vbear harness document REPOSITORY FILE
vbear harness roles REPOSITORY
vbear harness role REPOSITORY NAME
vbear harness skill REPOSITORY NAME SKILL.md|- [PREVIOUS_REVISION]
vbear harness codex-setup [--undo]
vbear harness daily
vbear harness enroll [--all]
vbear harness unenroll
vbear harness install REPOSITORY [DIGEST]
vbear harness verify REPOSITORY [DIGEST]
vbear harness rollback REPOSITORY
vbear harness run REPOSITORY codex|claude [ARGUMENTS...]
vbear harness codex-model [MODEL|--clear]
vbear harness config [DIRECTORY] [--on NAME,...] [--off NAME,...] [--also REPOSITORY]
vbear harness subharness list|show|export|save|delete|restore ...
vbear harness extension show|import|export ...
vbear harness context [DIRECTORY] [--read PATH]
vbear harness state-dir [DIRECTORY]
vbear harness test-tools [--node-project DIRECTORY] [DIRECTORY | --release EXPORTED_DIRECTORY]
vbear harness agent-setup [--binary PATH]
vbear harness mcp | hook

Everything stays on this computer. Releases never change once saved. Export a
release as JSON to back it up or move it to another computer.`

func (a *App) harnessCommand(ctx context.Context, args []string) error {
	l, err := harness.OpenLibrary()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		args = []string{"ui"}
	}
	command, args := args[0], args[1:]
	catalog, err := l.Catalog()
	if err != nil {
		return err
	}
	switch command {
	case "primary", "register", "view", "skill", "document", "roles", "role":
		return a.personalHarnessCommand(l, catalog, command, args)
	case "codex-setup":
		undo := len(args) == 1 && args[0] == "--undo"
		if len(args) > 0 && !undo {
			return errors.New("usage: vbear harness codex-setup [--undo]")
		}
		if err := l.CodexSetup(undo); err != nil {
			return err
		}
		status := "enabled"
		if undo {
			status = "removed"
		}
		return a.emitValue(map[string]string{"status": status}, "Native Codex personal harness setup "+status+". Open a fresh session to load the settings.")
	case "codex-model":
		return a.harnessCodexModel(l, args)
	case "mcp", "hook", "context", "state-dir", "test-tools", "agent-setup", "extension", "config", "subharness":
		return a.harnessAgentCommand(l, command, args)
	case "daily":
		return a.harnessDaily(ctx, l, args)
	case "enroll", "unenroll":
		return a.harnessEnrollment(l, command, args)
	case "ui":
		if slices.Contains(args, "--refresh") {
			return removedError("vbear harness ui --refresh")
		}
		flags := a.flagSet("harness ui")
		assets := flags.String("assets", "", "built webapp directory")
		port := flags.Int("port", 0, "local port")
		noOpen := flags.Bool("no-open", false, "print a launch link")
		if err = flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New(harnessHelp)
		}
		files, err := harness.EditorFiles(*assets)
		if err != nil {
			return err
		}
		return l.Serve(ctx, files, *port, func(link string) error {
			fmt.Fprintln(a.Out, "Open vbear on this computer:", link)
			if !*noOpen {
				a.openLink(link)
			}
			return nil
		})
	case "run":
		if len(args) < 2 || (args[1] != "codex" && args[1] != "claude") {
			return errors.New(harnessHelp)
		}
		dir, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		providerArgs, err := harnessLaunchArgs(l, args[1], args[2:])
		if err != nil {
			return err
		}
		row, _ := catalog.FindRepository(dir)
		var digest string
		var release harness.Release
		if row.Mode == harness.PersonalMode {
			release, digest, providerArgs, err = l.PersonalLaunch(ctx, dir, args[1], providerArgs)
		} else {
			release, digest, err = l.PinnedRelease(dir)
			if err == nil && digest == "" {
				err = errors.New("vbear is not set up here; run vbear init to use your harness, or vbear harness install to pin a release")
			}
			if err == nil && args[1] == "codex" {
				providerArgs, err = l.PinnedCodexArgs(dir, providerArgs)
			} else if err == nil && args[1] == "claude" {
				providerArgs, err = l.PinnedClaudeArgs(release, providerArgs)
			}
		}
		if err != nil {
			return err
		}
		provider := exec.CommandContext(ctx, args[1], providerArgs...)
		provider.Env = append(provider.Environ(), "VBEAR_HARNESS_VERSION="+release.Version, "VBEAR_HARNESS_DIGEST="+digest)
		provider.Dir = dir
		provider.Stdin = a.In
		provider.Stdout = a.Out
		provider.Stderr = a.Err
		return provider.Run()
	case "status":
		if slices.Contains(args, "--cloud") {
			return removedError("vbear harness status --cloud")
		}
		if len(args) != 0 {
			return errors.New(harnessHelp)
		}
		if a.JSON {
			return a.printHarness(catalog)
		}
		return a.humanHarnessStatus(catalog)
	case "import":
		if len(args) != 1 {
			return errors.New(harnessHelp)
		}
		r, err := readRelease(args[0])
		if err != nil {
			return err
		}
		digest, err := l.Publish(catalog.Current, r)
		if err != nil {
			return err
		}
		return a.emitValue(map[string]string{"digest": digest, "version": r.Version}, fmt.Sprintf("Imported %s · %s", r.Version, digest))
	case "capture":
		if len(args) < 3 {
			return errors.New(harnessHelp)
		}
		base, err := l.Read(catalog.Primary)
		if err != nil {
			return err
		}
		captured, err := harness.Capture(args[0], base, args[1], args[2:])
		if err != nil {
			return err
		}
		digest, err := l.Publish(catalog.Current, captured)
		if err != nil {
			return err
		}
		return a.emitValue(map[string]string{"version": captured.Version, "digest": digest}, "Captured reviewed files in "+captured.Version+" · "+digest)
	case "export":
		if len(args) < 1 || len(args) > 2 {
			return errors.New(harnessHelp)
		}
		digest := catalog.Primary
		if len(args) == 2 {
			digest = args[1]
		}
		r, err := l.Read(digest)
		if err != nil {
			return err
		}
		b, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return err
		}
		if args[0] == "-" {
			_, err = a.Out.Write(append(b, '\n'))
			return err
		}
		path, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		if err = config.AtomicWriteIfUnchanged(path, append(b, '\n'), 0600, nil, nil); err != nil {
			return err
		}
		return a.emitValue(map[string]string{"file": path, "digest": digest}, "Exported "+path)
	case "install", "verify", "rollback":
		if command == "install" && len(args) <= 1 && catalog.Current == "" {
			return errors.New("the library is empty; run vbear init to create a harness or vbear harness import FILE to import one, then run vbear harness install . in your project")
		}
		if len(args) < 1 || len(args) > 2 {
			return errors.New(harnessHelp)
		}
		digest := catalog.Primary
		target, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		target, err = filepath.EvalSymlinks(target)
		if err != nil {
			return err
		}
		row, known := catalog.FindRepository(target)
		if len(args) == 2 {
			digest = args[1]
		} else if known && command != "install" {
			digest = row.Digest
		}
		if command == "verify" {
			want := ""
			if len(args) == 2 {
				want = args[1]
			}
			digest, err = l.VerifyRepository(target, want)
		} else {
			err = l.RepositoryAction(command, target, digest)
		}
		if err != nil {
			return err
		}
		if command != "rollback" {
			return a.emitValue(map[string]any{"ok": true, "action": command, "path": args[0], "resolved_path": target, "digest": digest},
				fmt.Sprintf("Repository %s succeeded at %s\nRelease %s", command, target, digest))
		}
		return a.emitValue(map[string]any{"ok": true, "action": command, "path": args[0]}, "Repository "+command+" succeeded.")
	case "pull", "push":
		return removedError("vbear harness " + command)
	default:
		return errors.New(harnessHelp)
	}
}

func describeHarnessHead(catalog harness.Catalog) string {
	if catalog.Current == "" {
		return "empty"
	}
	for _, release := range catalog.Releases {
		if release.Digest == catalog.Current {
			return release.Version + "  " + catalog.Current
		}
	}
	return catalog.Current
}

func (a *App) humanHarnessStatus(local harness.Catalog) error {
	if local.Primary == "" {
		_, err := fmt.Fprintln(a.Out, "No harness yet. Run vbear init in one of your projects.")
		return err
	}
	_, err := fmt.Fprintf(a.Out, "Primary     %s\nLocal head  %s\n", local.Primary, describeHarnessHead(local))
	return err
}

// openLink opens a link that was just printed. The printed link still works on a
// machine without a browser.
func (a *App) openLink(link string) {
	open := a.OpenURL
	if open == nil {
		open = openBrowser
	}
	if err := open(link); err != nil {
		fmt.Fprintln(a.Err, "Could not open a browser. Open the link above yourself.")
	}
}

// openBrowser hands the link to the desktop's default browser.
func openBrowser(link string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", link).Run()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Run()
	}
	return exec.Command("xdg-open", link).Run()
}

func (a *App) printHarness(value any) error {
	enc := json.NewEncoder(a.Out)
	if !a.JSON {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(value)
}

func readRelease(filename string) (harness.Release, error) {
	var r harness.Release
	st, err := os.Stat(filename)
	if err != nil {
		return r, err
	}
	if st.IsDir() {
		return harness.ImportCheckout(filename)
	}
	if !st.Mode().IsRegular() {
		return r, errors.New("expected release file or installed checkout")
	}
	f, err := os.Open(filename)
	if err != nil {
		return r, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, harness.MaxJSONBytes+1))
	if err != nil {
		return r, err
	}
	if len(b) > harness.MaxJSONBytes {
		return r, errors.New("release file too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&r); err == nil && decoder.Decode(new(any)) != io.EOF {
		err = errors.New("expected exactly one JSON release")
	}
	if err != nil {
		return r, fmt.Errorf("%s is not a release that vbear harness export wrote: %w", filename, err)
	}
	return r, nil
}
