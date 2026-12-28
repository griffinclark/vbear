# Release vbear

A release is one pass: the checks pass, you say yes once, and one command publishes everywhere. You need `git`, `gh` (signed in), Go, Node 22 or newer and Python 3.

1. Write `docs/releases/VERSION.md` and set the same version in `web/package.json` and `web/package-lock.json`. To set both, run `npm version VERSION --no-git-tag-version` in `web`. Merge to `main`.
2. See what is still in the way. This only reads.

   ```sh
   scripts/release.py status 1.2.1
   ```

3. Publish. The command shows what changed and asks you to type the version.

   ```sh
   scripts/release.py ship 1.2.1
   ```

Expect about 15 minutes, most of it waiting for GitHub. It works from GitHub's `main`, so work that you haven't pushed is left out. A published version doesn't change. If something is wrong, fix it in the next version.

## What `ship` does

First it stops if anything is in the way: old version number, no notes, no changes, or checks that haven't passed on `main`. Then it builds every file once and asks for your yes. After that:

| Step | What happens | Done when |
| --- | --- | --- |
| tag | Pushes `vVERSION`. The **release** workflow tests that commit again, builds the files and attaches them to a draft. | The tag is on GitHub |
| GitHub release | Downloads the draft, checks every file against `checksums.txt`, runs the program, then publishes. | The release is public |
| Homebrew | Opens the formula's pull request in the tap, waits for its tests, then publishes the prebuilt programs. | The tap serves the new version |
| install test | Installs from Homebrew on a clean Mac and a clean Linux computer. | That run passed |

If a step fails, the command says why and stops. Fix the cause and run the same command again. It skips the steps that are done.

An agent can run `ship` for you with `--approved VERSION`, once you have said yes to that exact version.

## Try it without publishing

`scripts/release.py check 1.2.1` builds every file and publishes nothing. `scripts/test_install.sh` tests a fresh install in a Linux container and needs Docker.

## The Mac app

The app is not part of the release. It wraps the program so that the editor opens from the Dock:

```sh
make build VERSION=1.2.1
```

```sh
scripts/package_local_app.sh bin/vbear NEW_PATH/vbear.app
```
