package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/griffinclark/vbear/internal/config"
	"github.com/griffinclark/vbear/internal/harness"
)

var codexModelSlug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$`)

func readHarnessCodexModel(l harness.Library) (string, error) {
	b, err := config.ReadPinnedRegularFile(filepath.Join(l.Dir, "codex-model"), 128)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if len(b) > 0 && !codexModelSlug.Match(b) {
		return "", errors.New("invalid saved Codex model; use vbear harness codex-model --clear to reset it")
	}
	return string(b), nil
}

func (a *App) harnessCodexModel(l harness.Library, args []string) error {
	var model string
	switch len(args) {
	case 0:
		var err error
		model, err = readHarnessCodexModel(l)
		if err != nil {
			return err
		}
	case 1:
		if args[0] != "--clear" {
			if !codexModelSlug.MatchString(args[0]) {
				return errors.New("expected a Codex model ID of up to 128 letters, digits, dots, underscores, colons, slashes, or hyphens beginning with a letter or digit")
			}
			model = args[0]
		}
		if err := config.AtomicWrite(filepath.Join(l.Dir, "codex-model"), []byte(model), 0600); err != nil {
			return err
		}
	default:
		return errors.New("usage: vbear harness codex-model [MODEL|--clear]")
	}
	message := "Harness launches use your Codex CLI default model."
	if model != "" {
		message = "Codex model for harness launches on this machine: " + model
	}
	return a.emitValue(map[string]string{"model": model}, message)
}

func harnessLaunchArgs(l harness.Library, provider string, args []string) ([]string, error) {
	if provider != "codex" || codexModelSelected(args) {
		return args, nil
	}
	model, err := readHarnessCodexModel(l)
	if err != nil || model == "" {
		return args, err
	}
	return append([]string{"-c", "model=" + strconv.Quote(model)}, args...), nil
}

func codexModelSelected(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		var setting string
		switch {
		case arg == "--":
			return false
		case arg == "--model", strings.HasPrefix(arg, "--model="),
			arg == "--profile", strings.HasPrefix(arg, "--profile="),
			strings.HasPrefix(arg, "-m"), strings.HasPrefix(arg, "-p"),
			arg == "--oss", arg == "--local-provider", strings.HasPrefix(arg, "--local-provider="):
			return true
		case arg == "-c" || arg == "--config":
			i++
			if i == len(args) {
				return false
			}
			setting = args[i]
		case strings.HasPrefix(arg, "--config="):
			setting = strings.TrimPrefix(arg, "--config=")
		case strings.HasPrefix(arg, "-c"):
			setting = strings.TrimPrefix(strings.TrimPrefix(arg, "-c"), "=")
		default:
			continue
		}
		key, _, _ := strings.Cut(setting, "=")
		switch strings.TrimSpace(key) {
		case "model", "profile", "model_provider":
			return true
		}
	}
	return false
}
