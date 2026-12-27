# Contribute

Bug reports and small fixes are welcome. For anything larger, open an issue first so that we agree on the direction before you write code.

## Build it

You need Go (the version in `go.mod`) and Node 22 or newer.

```sh
make build
```

This builds the editor, then `bin/vbear` with the editor inside it. Set `VBEAR_DATA_DIR` to a scratch folder while you try things, so that you don't touch your own harness:

```sh
VBEAR_DATA_DIR=/tmp/vbear-dev bin/vbear harness ui
```

`vbear init` also changes your Claude Code and Codex settings. Answer no when it asks, or set `CLAUDE_CONFIG_DIR` and `CODEX_HOME` to scratch folders too.

## Test it

`make test` runs the quick tests. `make check` adds the browser tests. `scripts/test_install.sh` needs Docker and tests a fresh Homebrew install on Linux. A pull request must pass all of them.

## Find your way around

| Folder | What is in it |
| --- | --- |
| `cmd/vbear`, `internal/cli` | The program and its commands |
| `internal/harness` | The library, installs, agent connections and the editor's local server |
| `internal/config` | The data folder, file locks and safe writes |
| `web` | The editor, a React app that `vbear harness ui` serves |
| `starter` | The harness that `vbear init` creates |
| `packaging`, `scripts` | Homebrew, release files and the Mac app |

## Rules that protect users

- vbear makes no network requests. Keep it that way.
- A release never changes after it is saved, and its digest must stay the same across versions of vbear.
- Never overwrite a file that vbear did not write. Ask before changing an agent's settings.
- Add a test for each behavior you change.
