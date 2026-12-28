# Guide

- [How it fits together](#how-it-fits-together)
- [Change your harness](#change-your-harness)
- [Rules for some projects only](#rules-for-some-projects-only)
- [Go back to an earlier version](#go-back-to-an-earlier-version)
- [Pin a project to one version](#pin-a-project-to-one-version)
- [Back up](#back-up)
- [Remove vbear](#remove-vbear)
- [Fix common problems](#fix-common-problems)

## How it fits together

A **harness** is a set of text files. `AGENTS.md` holds the rules for every task and `lifecycle.md` holds the order of work. Each skill is a `skills/NAME/SKILL.md` file that an agent reads when a task calls for it.

Each saved version is a **release**. Releases never change, so every edit makes a new one. The release your agents use is your **primary**.

`vbear harness context .` prints what an agent receives in the current project. That can be up to about 38,000 characters. If your rules are longer, the text ends by telling the agent to read the rest, so keep `AGENTS.md` short and put details in skills.

An open chat keeps the rules it started with. Open a new chat after a change.

## Change your harness

Ask your agent. These are commands in Claude Code. In Codex, type `$` instead of `/`.

| Command | What it does |
| --- | --- |
| `/vbear-harness-update` | Adds, changes or removes rules and skills. With nothing after it, it uses the corrections you gave in that chat. |
| `/vbear-config` | Shows which rule sets are on in this project, and switches them |
| `/vbear-subharness-create`, `-update`, `-delete` | Manage one rule set |

It asks first only when it would delete a rule set or change a project you didn't name.

You can also edit in the browser. `vbear` and `vbear harness ui` both open the editor. Or edit by hand:

```sh
vbear harness export my-harness.json
```

Edit the file and raise its `version`, then import it. `import` prints a digest, which is the release's ID.

```sh
vbear harness import my-harness.json
```

```sh
vbear harness primary DIGEST
```

## Rules for some projects only

A **subharness** is a set of rules, skills, documents and tools for some of your projects. It lives in your vbear library, so it adds nothing to the project's files. Where rules differ, the project's own rules win, then shared subharnesses, then your general harness.

- **One project:** ask for "only in this project". vbear recognizes the project by its `origin` Git remote, so every copy of it on this computer follows the same rules.
- **Several projects:** ask for a shared subharness, such as "open source best practices", and turn it on where you want it:

```sh
vbear harness config --on open-source
```

To share a skill with everyone who uses the project, keep it in the project instead. This adds the files for you to commit:

```sh
vbear harness skill . build-index path/to/SKILL.md
```

A project skill and a harness skill can't have the same name. Setup tells you when they do.

## Add a skill from a file

People can publish a skill as a `.zip` file. vbear doesn't go online, so you or your agent download the file first.

**With your agent:** paste the address of the skill's page into Claude Code or Codex and ask it to add the skill to your vbear harness. It downloads the file and opens it in the editor.

**By hand:** download the file, run `vbear harness ui`, open **options** at the top right and choose **Add a skill**.

Either way, you read the skill and choose where it goes before anything is saved: in every project, or only where some subharnesses are on. A skill is a set of instructions, and your agents follow it with your permissions, so read it as you would read a script.

The skill's page in the editor says where it came from. Use it to update the skill from a newer file, change where it applies, or remove it. If you edited the skill, an update shows your edits next to the new text and asks before it replaces them.

The same from the terminal:

```sh
vbear skill add write-spec.zip
```

```sh
vbear skill list
```

```sh
vbear skill remove write-spec
```

To publish a skill of your own, export it. This stops if the skill links to files that other people won't have.

```sh
vbear skill export write-spec write-spec.zip
```

## Go back to an earlier version

In the editor, open **options**, then **Version history**. It shows what each version changed and marks the one in use. From the terminal, `vbear --json harness status` lists them with their digests. This makes one of them your primary again:

```sh
vbear harness primary DIGEST
```

## Pin a project to one version

A pin copies one release into the project, so everyone who clones it gets the same rules. It stays on that release until you install another.

```sh
vbear harness install .
```

Commit the files it adds. `vbear harness verify .` checks that they are unchanged and `vbear harness rollback .` undoes the installation.

`vbear init` leaves a pinned project alone. To use your own harness there, run `vbear harness register .`.

A release can contain tools that agents run. Install or import one only if you trust its author.

## Back up

Copy the whole vbear folder, which is `~/Library/Application Support/Vbear` on macOS and `~/.local/share/vbear` on Linux. Set `VBEAR_DATA_DIR` to keep it somewhere else.

To save only the harness that is in use, or to move it, see [Move a harness](moving-a-harness.md).

## Remove vbear

Disconnect Codex, then Claude Code:

```sh
vbear harness codex-setup --undo
```

```sh
claude plugin uninstall vbear@vbear-local
```

```sh
claude plugin marketplace remove vbear-local
```

Delete the folders whose names start with `vbear-` in `~/.claude/skills` and `~/.codex/skills`. Then remove the program with `brew uninstall vbear`. Your harness stays in the vbear folder until you delete it.

## Fix common problems

| Problem | Fix |
| --- | --- |
| The agent doesn't know your harness | Open a new chat. If that doesn't help, run `vbear init` in the project. |
| Codex doesn't use it in one project | Codex applies your harness only in registered projects. Run `vbear init` there. |
| You want to connect Claude Code or Codex later | Run `vbear`, open **options**, then **Set up an agent**. |
| The agent follows old rules | Open a new chat. If `vbear harness status` shows different **Primary** and **Local head** digests, run `vbear harness primary DIGEST` with the one you want. |
| Setup could not connect an agent | Update Claude Code or Codex and check that it starts. Then press **try again**, or run `vbear init` again. |
| `has no origin remote` | Rules for one project need a Git remote named `origin`. Add one, or put the rules in the project's own `AGENTS.md`. |
| `version "…" already exists` | Raise `version` in the file and import it again. |
| The editor can't find a project's folder | Give it the new folder, or remove the project from the list. |
| No browser opens | Copy the link that `vbear harness ui` prints. It works only on this computer and only while the command runs. |
