---
name: vbear-config
description: Show and change which vbear subharnesses are on for the current project. Use when the user runs vbear-config or asks to turn a subharness, an extension or the project's own rules on or off, or to list them.
---

<!-- vbear: generated command -->

# Configure this project's subharnesses

Run every command from inside the project. If you are working in a linked worktree, that is fine: all checkouts of a repository share one list.

## 1. Read the list

```sh
{{vbear}} --json harness config
```

Each row has `name`, `title`, `description`, `scope` (`shared` works in any project, `project` holds this repository's own rules), `on` and `suggested`. If the command fails, show its message and stop.

If the user already said what to turn on or off, skip to step 3. To change what a subharness says, use `vbear-harness-update` instead.

## 2. Show a checklist

Offer changes, not the final state, because a question tool cannot show boxes already ticked and an unticked row must never switch something off by accident.

With a multiple-choice question tool that allows several answers (`AskUserQuestion` in Claude Code):

- Ask "What should change for REPOSITORY?" with several answers allowed. Use one option per row, at most four per question and four questions at once. Put suggested rows that are off first.
- Label a row that is off `Turn on TITLE`, and add ` (Suggested)` when `suggested` is true. Label a row that is on `Turn off TITLE`.
- Start each option's description with `Off now.` or `On now.`, then the row's description.
- When there is only one row, add the option `Leave it as it is`.

Without such a tool, or with more than sixteen rows, print the list and ask which names to change:

```text
[x] TITLE (name)
[ ] TITLE (name) · Suggested
```

End the turn there and wait for the answer. Never treat a suggestion as a choice the user made. If the user picks nothing, change nothing.

## 3. Save the choice

Pass every change in one command, so they all apply or none do:

```sh
{{vbear}} --json harness config --on NAME,NAME --off NAME
```

Leave out a flag that has no names. For a project other than the current one, put its identity after `config` and in `--also`, as in `config github.com/owner/repo --on NAME --also github.com/owner/repo`, and only when the user named that project. Report what the returned list shows as on, and say that new chats in this project follow it. Turning something off keeps it in the library. Nothing is written to the repository.
