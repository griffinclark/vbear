package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/internal/harness"
)

const skillHelp = `vbear skill add FILE.zip [--to TARGET,...] [--no-open]
vbear skill add FILE.zip --to TARGET,... --yes [--replace] [--also PROJECT,...|all]
vbear skill list
vbear skill remove NAME [--from TARGET,...] [--also PROJECT,...|all]
vbear skill export NAME FILE.zip [--from TARGET]

add opens the editor, where you read the skill and choose which projects use it.
It waits for your choice and then prints it. FILE can also be a SKILL.md. --to
only ticks places in the editor.

With --yes it saves without the editor. It then keeps a skill you edited or
wrote yourself, unless you add --replace, and refuses to change a project other
than the current one until --also names it.

TARGET is one of:
  primary                every project (--yes also needs --also all)
  open-source            a shared subharness; shared/primary if it is called primary
  project                the current project's own rules
  github.com/owner/repo  another project's own rules

vbear doesn't go online. Download the file first, and add only skills you trust:
an agent that uses one follows what it says.`

func (a *App) skillCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(skillHelp)
	}
	l, err := harness.OpenLibrary()
	if err != nil {
		return err
	}
	command := args[0]
	positional, rest := splitFlags(args[1:])
	flags := a.flagSet("skill " + command)
	var to, from, also []string
	flags.Func("to", "places to add the skill to", nameList(&to))
	flags.Func("from", "places to take the skill from", nameList(&from))
	flags.Func("also", "other projects the user agreed to change", nameList(&also))
	yes := flags.Bool("yes", false, "save without opening the editor")
	replace := flags.Bool("replace", false, "replace a skill that was edited or written by hand")
	noOpen := flags.Bool("no-open", false, "print a link instead of opening the browser")
	assets := flags.String("assets", "", "built webapp directory")
	if err := flags.Parse(rest); err != nil {
		return err
	}
	allowed := map[string][]string{"add": {"to", "also", "yes", "replace", "no-open", "assets"}, "remove": {"from", "also"}, "export": {"from"}}[command]
	var misplaced error
	flags.Visit(func(f *flag.Flag) {
		if !slices.Contains(allowed, f.Name) {
			misplaced = fmt.Errorf("--%s does not apply to %s", f.Name, command)
		} else if (f.Name == "replace" || f.Name == "also") && command == "add" && !*yes {
			misplaced = fmt.Errorf("--%s needs --yes; without it, you choose in the editor", f.Name)
		}
	})
	if misplaced != nil {
		return misplaced
	}
	positional = append(positional[:len(positional):len(positional)], flags.Args()...)
	want, ok := map[string]int{"add": 1, "list": 0, "remove": 1, "export": 2}[command]
	if !ok || len(positional) != want {
		return errors.New(skillHelp)
	}
	here := currentProject(l)
	reach := harness.Reach{Here: here, Also: also}

	switch command {
	case "add":
		pkg, err := readSkillFile(positional[0])
		if err != nil {
			return err
		}
		ids, err := skillTargets(l, to, here)
		if err != nil {
			return err
		}
		if *yes {
			return a.addSkill(l, pkg, ids, reach, *replace)
		}
		return a.reviewSkill(ctx, l, harness.SkillRequest{Skill: pkg, Here: here, Selected: ids}, *assets, *noOpen)
	case "list":
		return a.listSkills(l)
	case "remove":
		ids, err := skillTargets(l, from, here)
		if err != nil {
			return err
		}
		return a.removeSkill(l, positional[0], ids, reach)
	default:
		if len(from) > 1 {
			return errors.New("--from names one place for export")
		}
		ids, err := skillTargets(l, from, here)
		if err != nil {
			return err
		}
		data, err := l.ExportSkill(positional[0], strings.Join(ids, ""))
		if err != nil {
			return err
		}
		path, err := filepath.Abs(positional[1])
		if err != nil {
			return err
		}
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s already exists; choose another name", path)
		}
		if err := config.AtomicWriteIfUnchanged(path, data, 0644, nil, nil); err != nil {
			return err
		}
		return a.emitValue(map[string]string{"name": positional[0], "file": path}, "Exported "+positional[0]+" to "+path)
	}
}

func readSkillFile(name string) (harness.SkillPackage, error) {
	if lower := strings.ToLower(name); strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:") {
		return harness.SkillPackage{}, errors.New("vbear doesn't go online. Download the .zip from that page, then run: vbear skill add FILE.zip")
	}
	info, err := os.Stat(name)
	if err != nil {
		return harness.SkillPackage{}, err
	}
	if !info.Mode().IsRegular() {
		return harness.SkillPackage{}, fmt.Errorf("%s is not a file; choose a .zip or a SKILL.md", name)
	}
	f, err := os.Open(name)
	if err != nil {
		return harness.SkillPackage{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, harness.MaxSkillFileBytes+1))
	if err != nil {
		return harness.SkillPackage{}, err
	}
	return harness.ReadSkillFile(filepath.Base(name), data)
}

func skillTargets(l harness.Library, names []string, here string) ([]string, error) {
	ids := []string{}
	for _, name := range names {
		id, err := l.SkillTargetID(name, here)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > 1 && slices.Contains(ids, harness.PrimaryTarget) {
		return nil, errors.New("primary already reaches every project, so it can't be combined with other places")
	}
	return ids, nil
}

// agreedTargets refuses places that would change a project the user didn't name.
func agreedTargets(places []harness.SkillPlace, ids []string, reach harness.Reach) ([]harness.SkillTarget, error) {
	targets := []harness.SkillTarget{}
	for _, id := range ids {
		i := slices.IndexFunc(places, func(p harness.SkillPlace) bool { return p.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("%s is not there anymore", harness.SkillTargetName(id))
		}
		place := places[i]
		switch {
		case place.Kind == "primary" && !slices.Contains(reach.Also, harness.AllProjects):
			return nil, errors.New("the primary harness applies to every project. If the user agreed to that, repeat with --also all")
		case place.Kind == "shared":
			if err := reach.Check(harness.SkillTargetName(id), place.Projects...); err != nil {
				return nil, err
			}
		case place.Kind == "project":
			if err := reach.Check(id, id); err != nil {
				return nil, err
			}
		}
		targets = append(targets, harness.SkillTarget{Place: id, Digest: place.Digest, Projects: place.Projects})
	}
	return targets, nil
}

func (a *App) addSkill(l harness.Library, pkg harness.SkillPackage, ids []string, reach harness.Reach, replace bool) error {
	if len(ids) == 0 {
		return errors.New("--yes needs --to, which names where the skill goes")
	}
	review, err := l.ReviewSkill(pkg, reach.Here, ids)
	if err != nil {
		return err
	}
	targets, err := agreedTargets(review.Places, ids, reach)
	if err != nil {
		return err
	}
	change, err := l.AddSkill(pkg, targets, replace, !replace)
	if err != nil {
		return err
	}
	added := []string{}
	for _, s := range change.Saved {
		added = append(added, s.Place)
	}
	if places := review.Overrides(added); len(places) > 0 {
		change.Warnings = append(change.Warnings, fmt.Sprintf("Where %s is on, agents now use this %s instead of the one in the primary harness.", strings.Join(places, " or "), pkg.Name))
	}
	return a.printSkillOutcome(pkg, harness.SkillOutcome{Status: "added", Change: change})
}

func (a *App) reviewSkill(ctx context.Context, l harness.Library, request harness.SkillRequest, assets string, noOpen bool) error {
	// This reports a library without a harness before a page opens.
	if _, err := l.ReviewSkill(request.Skill, request.Here, request.Selected); err != nil {
		return err
	}
	files, err := harness.EditorFiles(assets)
	if err != nil {
		return err
	}
	outcome, err := l.ReviewInEditor(ctx, files, 0, request, func(link string) error {
		// Standard output has only the result.
		fmt.Fprintf(a.Err, "Review %s in your browser: %s\nThis command waits until you choose there, for up to 30 minutes.\n", request.Skill.Name, link)
		if !noOpen {
			a.openLink(link)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return a.printSkillOutcome(request.Skill, outcome)
}

// skillPlaceResult and what is printed around it never hold the skill's own
// text, because an agent reads them before the person's next message.
type skillPlaceResult struct {
	Target   string   `json:"target"`
	Title    string   `json:"title"`
	Version  string   `json:"harness_version"`
	Projects []string `json:"projects"`
}

func (a *App) printSkillOutcome(pkg harness.SkillPackage, outcome harness.SkillOutcome) error {
	label := strings.TrimSpace(pkg.Name + " " + pkg.Version)
	added, removed, kept := []skillPlaceResult{}, []skillPlaceResult{}, []string{}
	for _, s := range outcome.Change.Saved {
		result := skillPlaceResult{harness.SkillTargetName(s.Place), s.Title, s.Version, s.Projects}
		if s.Removed {
			removed = append(removed, result)
		} else {
			added = append(added, result)
		}
	}
	for _, id := range outcome.Change.Kept {
		kept = append(kept, harness.SkillTargetName(id))
	}
	warnings := append([]string{}, outcome.Change.Warnings...)
	if n := len(pkg.Hidden); n > 0 {
		warnings = append(warnings, fmt.Sprintf("The skill has %d lines with text that is easy to miss, such as comments or invisible characters.", n))
	}
	if len(pkg.AllowedTools) > 0 || pkg.UnclearTools {
		warnings = append(warnings, "The skill asks to use tools without checking with the user. vbear doesn't allow that.")
	}
	if n := len(pkg.Scripts); n > 0 {
		warnings = append(warnings, fmt.Sprintf("The skill has %d scripts. vbear gives them to agents as text and doesn't run them.", n))
	}
	if a.JSON {
		return a.printHarness(map[string]any{"status": outcome.Status, "name": pkg.Name, "version": pkg.Version, "source": pkg.Source,
			"files": len(pkg.Files), "added": added, "removed": removed, "kept": kept, "warnings": warnings})
	}
	switch outcome.Status {
	case "canceled":
		fmt.Fprintf(a.Out, "Nothing was added. You canceled the review of %s.\n", label)
		return nil
	case "closed":
		fmt.Fprintf(a.Out, "Nothing was added. The page with %s was closed.\n", label)
		return nil
	case "expired":
		fmt.Fprintf(a.Out, "Nothing was added. Nobody answered the review of %s in 30 minutes.\n", label)
		return nil
	}
	if len(added)+len(removed)+len(kept) == 0 {
		fmt.Fprintf(a.Out, "%s is already there. Nothing changed.\n", label)
	}
	describe := func(verb string, results []skillPlaceResult) {
		for _, r := range results {
			where := "On in: " + projectNames(r.Projects)
			if r.Target == harness.PrimaryTarget {
				where = "Every project uses it, except those with a pinned release"
			}
			fmt.Fprintf(a.Out, "%s %s (%s). %s.\n", verb, r.Title, r.Target, where)
		}
	}
	describe("Added "+label+" to", added)
	describe("Removed "+label+" from", removed)
	for _, name := range kept {
		fmt.Fprintf(a.Out, "Kept %s as it is, because it has its own %s. To replace that, repeat with --replace.\n", name, pkg.Name)
	}
	if len(added)+len(removed) > 0 {
		fmt.Fprintln(a.Out, "New chats follow the change. Open chats keep the skills they started with.")
	}
	for _, warning := range warnings {
		fmt.Fprintln(a.Out, "Note:", warning)
	}
	return nil
}

func (a *App) listSkills(l harness.Library) error {
	installed, err := l.InstalledSkills()
	if err != nil {
		return err
	}
	type row struct {
		Name     string   `json:"name"`
		Version  string   `json:"version"`
		Source   string   `json:"source"`
		Target   string   `json:"target"`
		Title    string   `json:"title"`
		Projects []string `json:"projects"`
		Edited   []string `json:"edited"`
	}
	rows := []row{}
	for _, s := range installed {
		rows = append(rows, row{s.Name, s.Version, s.Source, harness.SkillTargetName(s.Place), s.Title, s.Projects, s.Edited})
	}
	if a.JSON {
		return a.printHarness(rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(a.Out, "No skills from a file yet. Add one with vbear skill add FILE.zip.")
	}
	for i, r := range rows {
		if i == 0 || rows[i-1].Name != r.Name {
			fmt.Fprintln(a.Out, r.Name)
		}
		notes := []string{}
		for _, note := range []string{r.Version, r.Source} {
			if note != "" {
				notes = append(notes, note)
			}
		}
		if len(r.Edited) > 0 {
			notes = append(notes, "edited here")
		}
		fmt.Fprintf(a.Out, "  in %s (%s)", r.Title, r.Target)
		if len(notes) > 0 {
			fmt.Fprint(a.Out, ": ", strings.Join(notes, " · "))
		}
		fmt.Fprintln(a.Out)
	}
	return nil
}

func (a *App) removeSkill(l harness.Library, name string, ids []string, reach harness.Reach) error {
	installed, err := l.InstalledSkills()
	if err != nil {
		return err
	}
	places, names := []harness.SkillPlace{}, []string{}
	for _, s := range installed {
		if s.Name != name {
			continue
		}
		kind := "project"
		if s.Place == harness.PrimaryTarget {
			kind = "primary"
		} else if strings.HasPrefix(s.Place, harness.SharedTarget) {
			kind = "shared"
		}
		places = append(places, harness.SkillPlace{ID: s.Place, Kind: kind, Digest: s.Digest, Projects: s.Projects})
		names = append(names, harness.SkillTargetName(s.Place))
	}
	if len(places) == 0 {
		return fmt.Errorf("there is no skill called %s that came from a file; vbear skill list shows them", name)
	}
	if len(ids) == 0 && len(places) > 1 {
		return fmt.Errorf("%s is in %s. Choose where to remove it with --from", name, strings.Join(names, ", "))
	}
	if len(ids) == 0 {
		ids = []string{places[0].ID}
	}
	for _, id := range ids {
		if !slices.ContainsFunc(places, func(p harness.SkillPlace) bool { return p.ID == id }) {
			return fmt.Errorf("%s has no %s that came from a file. It is in %s", harness.SkillTargetName(id), name, strings.Join(names, ", "))
		}
	}
	targets, err := agreedTargets(places, ids, reach)
	if err != nil {
		return err
	}
	change, err := l.RemoveSkill(name, targets)
	if err != nil {
		return err
	}
	return a.printSkillOutcome(harness.SkillPackage{Name: name, Version: change.Version}, harness.SkillOutcome{Status: "removed", Change: change})
}
