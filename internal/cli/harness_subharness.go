package cli

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/griffinclark/vbear/internal/harness"
)

const subharnessHelp = `vbear harness subharness list
vbear harness subharness show NAME
vbear harness subharness export NAME DIRECTORY [--digest DIGEST]
vbear harness subharness save NAME DIRECTORY [--base DIGEST] [--version VERSION] [--also PROJECT,...]
vbear harness subharness delete NAME [--also PROJECT,...]
vbear harness subharness restore NAME [--digest DIGEST] [--only PROJECT,...] [--also PROJECT,...]

A subharness is a set of rules, skills, documents and tools for coding agents.
NAME is one of:
  open-source            a shared subharness, which any project can switch on
  project                the current project's own rules
  github.com/owner/repo  another project's own rules
  general                the general harness, for export and save only

save stores a new version; --base is the digest it was edited from. A command
that would change a project other than the current one is refused until --also
names it, or --also all. delete switches a subharness off everywhere and keeps
its versions. restore brings it back where it was on, or only in the projects
that --only names. With --digest it makes a stored version current; show lists
those, also for a deleted subharness.

A shared subharness has extension.json (title, description, and optional brief
and suggest patterns), rules.md, skills/, documents/ and tools/. A project's own
rules have project.md, project.json, skills/, documents/, tools/ and adapters/.`

func (a *App) harnessSubharnessCommand(l harness.Library, args []string) error {
	if len(args) == 0 {
		return errors.New(subharnessHelp)
	}
	command := args[0]
	positional, rest := splitFlags(args[1:])
	flags := a.flagSet("harness subharness " + command)
	var also []string
	flags.Func("also", "other projects the user agreed to change", nameList(&also))
	var only []string
	flags.Func("only", "projects a deleted subharness returns to", nameList(&only))
	base := flags.String("base", "", "digest the new version was edited from")
	digest := flags.String("digest", "", "stored version")
	version := flags.String("version", "", "version label; the default is today's next number")
	if err := flags.Parse(rest); err != nil {
		return err
	}
	allowed := map[string][]string{"export": {"digest"}, "save": {"also", "base", "version"}, "delete": {"also"}, "restore": {"also", "digest", "only"}}[command]
	var misplaced error
	flags.Visit(func(f *flag.Flag) {
		if !slices.Contains(allowed, f.Name) {
			misplaced = fmt.Errorf("--%s does not apply to %s", f.Name, command)
		}
	})
	if misplaced != nil {
		return misplaced
	}
	positional = append(positional[:len(positional):len(positional)], flags.Args()...)
	want, ok := map[string]int{"list": 0, "show": 1, "export": 2, "save": 2, "delete": 1, "restore": 1}[command]
	if !ok || len(positional) != want {
		return errors.New(subharnessHelp)
	}

	here := currentProject(l)
	reach := harness.Reach{Here: here, Also: also}
	if command == "list" {
		return a.listSubharnesses(l, here)
	}
	name := positional[0]
	if name == harness.ProjectExtension {
		if here == "" {
			return errors.New("this folder is not in a checkout with an origin remote; name the project, such as github.com/owner/repo")
		}
		name = here
	}
	if name == harness.GeneralHarness {
		return a.generalHarness(l, command, positional, *base, *digest, *version, reach)
	}
	list, _, err := l.Subharnesses()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(s harness.Subharness) bool { return s.Name == name })
	find := func() (harness.Subharness, error) {
		if i >= 0 {
			return list[i], nil
		}
		names := []string{}
		for _, s := range list {
			names = append(names, s.Name)
		}
		return harness.Subharness{}, fmt.Errorf("there is no subharness %q; available: %s", name, strings.Join(names, ", "))
	}

	switch command {
	case "show":
		versions, err := l.StoredVersions(name)
		if err != nil {
			return err
		}
		found, err := find()
		if err != nil && len(versions) > 0 {
			// Deleted, but any stored version can still be restored.
			if a.JSON {
				return a.printHarness(map[string]any{"name": name, "deleted": true, "versions": versions})
			}
			fmt.Fprintf(a.Out, "%s is deleted. ", name)
			a.printVersions(versions)
			return nil
		} else if err != nil {
			return err
		}
		files, _, err := readSubharness(l, name, found.Digest)
		if err != nil {
			// Its stored versions are the way back, so still list them.
			found.Description = "Damaged: " + err.Error()
			fmt.Fprintln(a.Err, found.Description)
		}
		paths := []string{}
		for _, f := range files {
			paths = append(paths, f.Path)
		}
		if a.JSON {
			return a.printHarness(struct {
				harness.Subharness
				Files    []string                `json:"files"`
				Versions []harness.StoredVersion `json:"versions"`
			}{found, paths, versions})
		}
		fmt.Fprintf(a.Out, "%s (%s) %s %s\nOn in: %s\nFiles:\n", found.Title, found.Name, found.Version, found.Digest, projectNames(found.Projects))
		for _, p := range paths {
			fmt.Fprintln(a.Out, "  "+p)
		}
		a.printVersions(versions)
		return nil
	case "export":
		if *digest == "" {
			found, err := find()
			if err != nil {
				return err
			}
			*digest = found.Digest
		}
		_, write, err := readSubharness(l, name, *digest)
		if err != nil {
			return err
		}
		if err := write(positional[1]); err != nil {
			return err
		}
		return a.emitValue(map[string]any{"name": name, "digest": *digest, "directory": positional[1]}, "Exported "+name+" "+*digest+" to "+positional[1])
	case "save":
		if *version == "" {
			stored, err := l.StoredVersions(name)
			if err != nil {
				return err
			}
			used := []string{}
			for _, v := range stored {
				used = append(used, v.Version)
			}
			*version = harness.NextVersion(time.Now(), used)
		}
		saved, err := l.SaveSubharness(name, *version, positional[1], *base, reach)
		if err != nil {
			return err
		}
		a.noteWithoutGeneral(l)
		return a.emitValue(saved, fmt.Sprintf("Saved %s %s %s. On in: %s.", saved.Name, saved.Version, saved.Digest, projectNames(saved.Projects)))
	case "delete":
		if _, err := find(); err != nil {
			return err
		}
		gone, err := l.DeleteSubharness(name, reach)
		if err != nil {
			return err
		}
		return a.emitValue(gone, fmt.Sprintf("Deleted %s %s. It was on in: %s. Bring it back with vbear harness subharness restore %s.", gone.Name, gone.Version, projectNames(gone.Projects), gone.Name))
	default:
		// Naming a project in --only is agreeing to change it.
		for i, id := range only {
			if id == harness.ProjectExtension && here != "" {
				only[i] = here
			}
		}
		reach.Also = append(reach.Also, only...)
		restored, err := l.RestoreSubharness(name, *digest, only, reach)
		if err != nil {
			return err
		}
		return a.emitValue(restored, fmt.Sprintf("Restored %s %s. On in: %s.", restored.Name, restored.Version, projectNames(restored.Projects)))
	}
}

func (a *App) printVersions(versions []harness.StoredVersion) {
	fmt.Fprintln(a.Out, "Stored versions:")
	for _, v := range versions {
		fmt.Fprintf(a.Out, "  %s %s %s\n", v.Version, v.Digest, v.Saved.Local().Format("2006-01-02 15:04"))
	}
}

func projectNames(projects []string) string {
	if len(projects) == 0 {
		return "no project"
	}
	return strings.Join(projects, ", ")
}

// readSubharness returns a stored version's files and a function that writes them.
func readSubharness(l harness.Library, name, digest string) ([]harness.File, func(string) error, error) {
	if harness.ValidRepositoryID(name) {
		e, err := l.ReadExtension(name, digest)
		return e.Files, func(dir string) error { return harness.WriteExtensionDirectory(e, dir) }, err
	}
	s, err := l.ReadShared(name, digest)
	return s.Files, func(dir string) error { return harness.WriteSharedDirectory(s, dir) }, err
}

func (a *App) listSubharnesses(l harness.Library, here string) error {
	list, deleted, err := l.Subharnesses()
	if err != nil {
		return err
	}
	if a.JSON {
		return a.printHarness(map[string]any{"repository": here, "subharnesses": list, "deleted": deleted})
	}
	for _, s := range list {
		fmt.Fprintf(a.Out, "%s (%s) %s\n    On in: %s\n", s.Title, s.Name, s.Version, projectNames(s.Projects))
	}
	for _, d := range deleted {
		fmt.Fprintf(a.Out, "Deleted: %s %s\n", d.Name, d.Version)
	}
	if len(list)+len(deleted) == 0 {
		fmt.Fprintln(a.Out, "No subharnesses yet. Add one with vbear harness subharness save.")
	}
	return nil
}

// noteWithoutGeneral warns that saved rules have no effect yet: chats load a
// subharness together with a general harness.
func (a *App) noteWithoutGeneral(l harness.Library) {
	if catalog, err := l.Catalog(); err == nil && catalog.Primary == "" {
		fmt.Fprintln(a.Err, "No general harness is chosen on this computer, so only projects with a pinned release load subharnesses. Run vbear init to create one, or add yours with vbear harness import FILE.")
	}
}

func (a *App) generalHarness(l harness.Library, command string, positional []string, base, digest, version string, reach harness.Reach) error {
	switch {
	case command == "export" && digest == "":
		digest, err := l.ExportGeneral(positional[1])
		if err != nil {
			return err
		}
		return a.emitValue(map[string]any{"name": harness.GeneralHarness, "digest": digest, "directory": positional[1]}, "Exported the general harness "+digest+" to "+positional[1])
	case command == "save":
		saved, err := l.SaveGeneral(positional[1], version, base, reach)
		if err != nil {
			return err
		}
		message := "Saved the general harness " + saved.Version + " " + saved.Digest + ". Every project on this computer follows it, except those with a pinned release."
		if saved.NotIncluded != "" {
			message += " It leaves out the changes in " + saved.NotIncluded + ", a newer release that was not in use."
		}
		return a.emitValue(saved, message)
	}
	return errors.New("the general harness supports export and save. Use vbear harness status, primary, export and import for its releases")
}
