package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type codexCall func(method string, params, result any) error

// Configuration values can include private environment and authorization data.
// Decode only the fields required by the caller and never log the payload.
func withCodexRPC(dir string, options []string, action func(codexCall) error) error {
	return codexRPCInHome(dir, "", options, action)
}

func codexRPCInHome(dir, home string, options []string, action func(codexCall) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", append(options, "app-server")...)
	cmd.Dir = dir
	if home != "" {
		cmd.Env = append(cmd.Environ(), "CODEX_HOME="+home)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { in.Close(); cancel(); cmd.Wait() }()
	write, read := json.NewEncoder(in), json.NewDecoder(out)
	id := 0
	call := func(method string, params, result any) error {
		id++
		if err := write.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
			return err
		}
		for {
			var msg struct {
				ID     int
				Result json.RawMessage
				Error  json.RawMessage
			}
			if err := read.Decode(&msg); err != nil {
				return fmt.Errorf("read Codex %s: %w", method, err)
			}
			if msg.ID != id {
				continue
			}
			if len(msg.Error) != 0 {
				return fmt.Errorf("Codex could not complete %s; reload current settings and retry", method)
			}
			if result != nil {
				return json.Unmarshal(msg.Result, result)
			}
			return nil
		}
	}
	if err := call("initialize", map[string]any{"clientInfo": map[string]string{"name": "vbear", "version": "1"}}, nil); err != nil {
		return err
	}
	if err := write.Encode(map[string]string{"method": "initialized"}); err != nil {
		return err
	}
	return action(call)
}

// Keep command-line values used to read the effective config and preserve
// the arguments that are not composed by the launcher.
type codexLaunchArgs struct {
	probe      []string
	leading    []string
	forwarded  []string
	ignoreUser bool
}

func parseCodexLaunchArgs(args []string, personal bool) (codexLaunchArgs, error) {
	var launch codexLaunchArgs
	var explicit []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			launch.forwarded = append(launch.forwarded, args[i:]...)
			break
		}
		if arg == "--ignore-user-config" {
			launch.ignoreUser = true
		}
		var key string
		group := []string{arg}
		switch {
		case arg == "-c" || arg == "--config" || arg == "-p" || arg == "--profile":
			if i+1 == len(args) {
				return launch, fmt.Errorf("%s requires a value", arg)
			}
			i++
			group = append(group, args[i])
			if arg == "-c" || arg == "--config" {
				key = args[i]
			}
		case strings.HasPrefix(arg, "--config="):
			key = strings.TrimPrefix(arg, "--config=")
		case strings.HasPrefix(arg, "-c") && len(arg) > 2:
			key = strings.TrimPrefix(arg[2:], "=")
		case strings.HasPrefix(arg, "--profile="), strings.HasPrefix(arg, "-p") && len(arg) > 2:
		default:
			launch.forwarded = append(launch.forwarded, arg)
			continue
		}
		launch.probe = append(launch.probe, group...)
		name, _, _ := strings.Cut(key, "=")
		switch strings.TrimSpace(name) {
		case "developer_instructions":
			if !personal {
				launch.forwarded = append(launch.forwarded, group...)
			}
			explicit = append(explicit, group...)
		case "skills.config":
			explicit = append(explicit, group...)
		case "skills":
			if personal {
				return launch, errors.New("set individual skills.config overrides when launching a personal harness")
			}
			// The caller may replace the entire skills table. Preserve it before
			// the composed selector list so its other fields remain effective.
			launch.leading = append(launch.leading, group...)
			explicit = append(explicit, group...)
		default:
			launch.forwarded = append(launch.forwarded, group...)
		}
	}
	if launch.ignoreUser {
		launch.probe = explicit
	}
	return launch, nil
}
