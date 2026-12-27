# Release vbear

1. Write `docs/releases/VERSION.md`, set the same version in `web/package.json`, and merge both to `main`.
2. Check that continuous integration passes on `main`.
3. Push the tag. This builds the files and attaches them to a **draft** release with your notes.

   ```sh
   git tag v1.2.0 && git push origin v1.2.0
   ```

4. Read the draft on GitHub and publish it. Published versions don't change. If something is wrong, fix it in the next version.
5. Open the Homebrew pull request. This uses your own `gh` sign-in.

   ```sh
   scripts/update_homebrew.sh 1.2.0
   ```

6. When the tap's tests pass, run its **brew pr-pull** workflow with the pull request's number and its full commit ID. This publishes the prebuilt files and merges the formula.
7. On a computer with vbear installed, run `brew update && brew upgrade vbear`.

To build the same files without publishing, run `scripts/package.sh 1.2.0`. To test them in a clean Linux container, run `scripts/test_install.sh`.

## The Mac app

The app is not part of the release. It wraps the program so that the editor opens from the Dock:

```sh
make build VERSION=1.2.0
```

```sh
scripts/package_local_app.sh bin/vbear NEW_PATH/vbear.app
```
