package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/internal/harness"
)

func (a *App) personalHarnessCommand(l harness.Library, catalog harness.Catalog, command string, args []string) error {
	switch command {
	case "primary":
		digest := catalog.Primary
		switch {
		case len(args) == 0:
		case len(args) == 1 && (args[0] == "push" || args[0] == "pull"):
			return removedError("vbear harness primary " + args[0])
		case len(args) == 1:
			digest = args[0]
			if err := l.SelectPrimary(catalog.Primary, digest); err != nil {
				return err
			}
		default:
			return errors.New(harnessHelp)
		}
		message := "No harness yet. Run vbear init in one of your projects."
		if digest != "" {
			message = "Primary harness on this computer: " + digest
		}
		return a.emitValue(map[string]string{"primary": digest}, message)
	case "document", "roles", "role":
		if command == "roles" && len(args) != 1 || command != "roles" && len(args) != 2 {
			return errors.New(harnessHelp)
		}
		view, err := l.RuntimeView(args[0])
		if err != nil {
			return err
		}
		if command == "roles" {
			roles := view.ManagedRoles()
			if a.JSON {
				return a.printHarness(map[string]any{"managed_subagents": roles})
			}
			for _, role := range roles {
				if _, err = fmt.Fprintf(a.Out, "%s\t%s\t%s\n", role.Name, role.Source, role.Purpose); err != nil {
					return err
				}
			}
			return nil
		}
		file := args[1]
		if command == "role" {
			file = ""
			for _, role := range view.ManagedRoles() {
				if role.Name == args[1] {
					file = role.Path
					break
				}
			}
			if file == "" {
				return errors.New("managed subagent was not found in this harness")
			}
		}
		doc, err := view.Document(file)
		if err != nil {
			return err
		}
		if a.JSON {
			return a.printHarness(doc)
		}
		_, err = io.WriteString(a.Out, doc.Content)
		return err
	case "view", "register":
		if len(args) != 1 {
			return errors.New(harnessHelp)
		}
		var view harness.RepositoryView
		var err error
		if command == "register" {
			view, err = l.Register(args[0])
		} else {
			view, err = l.View(args[0])
		}
		if err != nil {
			return err
		}
		if a.JSON {
			return a.printHarness(view)
		}
		_, err = fmt.Fprintf(a.Out, "Repository  %s\nPrimary     %s\n", view.Path, view.Primary)
		if err != nil {
			return err
		}
		for _, skill := range view.Skills {
			if _, err = fmt.Fprintf(a.Out, "%-12s%s\n", skill.Source, skill.Name); err != nil {
				return err
			}
		}
		if command == "register" {
			_, err = fmt.Fprintln(a.Out, "Personal harness enabled. Run vbear run codex or vbear run claude in this checkout.")
		}
		return err
	case "skill":
		if len(args) < 3 || len(args) > 4 {
			return errors.New(harnessHelp)
		}
		var doc []byte
		var err error
		if args[2] == "-" {
			doc, err = io.ReadAll(io.LimitReader(a.In, harness.MaxBytes+1))
		} else {
			doc, err = config.ReadPinnedRegularFile(args[2], harness.MaxBytes)
		}
		if err != nil {
			return err
		}
		base := ""
		if len(args) == 4 {
			base = args[3]
		}
		view, err := l.SaveSkill(args[0], args[1], string(doc), base)
		if err != nil {
			return err
		}
		for _, skill := range view.Skills {
			if skill.Name == args[1] {
				return a.emitValue(skill, fmt.Sprintf("Saved %s in %s\nRevision %s", skill.Name, view.Path, skill.Revision))
			}
		}
	}
	return errors.New(harnessHelp)
}
