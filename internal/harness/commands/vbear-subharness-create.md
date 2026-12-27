---
name: vbear-subharness-create
description: Create a vbear subharness, either a shared set of rules that projects can switch on or a project's first own rules. Use when the user runs vbear-subharness-create, or when vbear-harness-update finds that nothing covers a topic yet.
---

<!-- vbear: generated command -->

# Create a subharness

## 1. Check that it is new

```sh
{{vbear}} --json harness subharness list
```

If `vbear-harness-update` sent you here, it has already chosen the kind and the project, so go to step 2. Otherwise, if one already covers the topic, use `vbear-subharness-update` instead. If a deleted one did, tell the user it can be restored. Then choose the kind:

- **Shared:** for a topic several projects could use. Name it in lowercase words with dashes, such as `open-source`.
- **Project:** for rules that only make sense in one repository. Its name is `project` for the current one, or `github.com/owner/repo`.

## 2. Write the files

Work in a new temporary folder outside any repository.

A shared subharness has:

- `extension.json` with `title` (up to 80 characters), `description` (one line, up to 200), and optionally `brief` (up to 600) and `suggest`. `brief` reaches agents at the very start of a chat, so give it only the rules that must hold before anything is read. `suggest` is a list of groups of file patterns, such as `[["LICENSE*"], ["CONTRIBUTING*"]]`. The subharness is suggested in projects with a match in every group.
- `rules.md` with the rules themselves.
- Optionally `skills/NAME/SKILL.md`, `documents/` and `tools/`.

A project's own rules have `project.md`, and optionally `project.json`, `skills/`, `documents/`, `tools/` and `adapters/`.

Write only what the user said or what you checked. Give each rule once, with its reason when that helps apply it. Never include credentials or private records. Keep project names, people and customers out of a shared subharness, because it can be switched on in a public project.

## 3. Save it and switch it on

```sh
{{vbear}} --json harness subharness save NAME DIR
```

A project's own rules are on at once. Switch a shared subharness on in each project the user named, or in the current one if they named none:

```sh
{{vbear}} --json harness config --on NAME
{{vbear}} --json harness config github.com/owner/repo --on NAME --also github.com/owner/repo
```

`--also` says that the user agreed to change that project, so a project they didn't name needs their yes first. The same goes for saving another project's own rules. Take identities from the list or from `git remote get-url origin`, never from memory.

## 4. Check and report

Run `{{vbear}} harness context` in the project and confirm that it lists the subharness. Report its name, what it covers and where it is on. New chats follow it, and `vbear-config` switches it.
