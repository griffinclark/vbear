# Move a harness

vbear has no accounts and never uploads anything. You move a harness as a file.

## To another computer

Save the harness that is in use.

```sh
vbear harness export my-harness.json
```

Copy the file to the other computer, install vbear there and import it before you run `vbear init`. The first import becomes the harness in use.

```sh
vbear harness import my-harness.json
```

Then run `vbear init` in each project. If that computer already had a harness, choose the imported one with `vbear harness primary DIGEST`, using the digest that `import` printed.

The file holds the general harness. Rules for single projects and shared rule sets are separate:

| To move | Save it | Load it on the other computer, in the same project |
| --- | --- | --- |
| One project's rules | `vbear harness extension export . FOLDER` | `vbear harness extension import . FOLDER 1.0.0` |
| A shared rule set | `vbear harness subharness export NAME FOLDER` | `vbear harness subharness save NAME FOLDER` |

To move everything with all its versions, copy the whole vbear folder instead. [Back up](guide.md#back-up) says where it is.

## From an older vbear

Versions before 1.2 could sign in and share a library with a team. Version 1.2 works only on your computer, and it opens your existing library as it is.

Before you upgrade:

1. Run `vbear harness pull` if your team's library has a release you still need.
2. Run `vbear logout`. Version 1.2 has no sign-in, so it can't remove the old one.

If you already upgraded, the old sign-in stays unused on your computer. On macOS you can delete it in Keychain Access, where it is called `dev.vbear.cli`.

| Removed | Use instead |
| --- | --- |
| `vbear login`, `logout`, `whoami` and `team` | Nothing. There is no account. |
| `vbear harness push` and `pull` | `vbear harness export` and `import` |
| `vbear harness primary push` and `pull` | `vbear harness primary DIGEST` on each computer |
| Signed ZIP files in `vbear harness import` | A file from `vbear harness export`. The older version can import a ZIP and export it. |
| `scan`, `sync`, `populate` and the other commands for the older file format | Nothing. The files they wrote stay as they are. |
