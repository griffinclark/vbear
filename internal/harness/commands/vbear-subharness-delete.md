---
name: vbear-subharness-delete
description: Delete a vbear subharness everywhere it is on, or restore a deleted one. Use when the user runs vbear-subharness-delete or wants a deleted subharness back, or when vbear-harness-update finds that a whole subharness is no longer wanted.
---

<!-- vbear: generated command -->

# Delete a subharness

Deleting switches the subharness off in every project and takes it off the list. To remove only some rules, use `vbear-subharness-update`. To stop using it in one project, use `vbear-config`.

## 1. Find it

```sh
{{vbear}} --json harness subharness list
```

`project` means the current project's own rules. If the user named none, show the list and ask which one.

## 2. Ask first

Always get a yes for this deletion, even when the user asked for it, because it can reach projects they didn't have in mind. Name the subharness and every project in its `projects`, and say that it can be restored. If they already answered that question in this chat, don't ask again. If they decline, change nothing.

## 3. Delete it

```sh
{{vbear}} --json harness subharness delete NAME --also PROJECT,PROJECT
```

`--also` lists the projects from your question other than the current one. Leave it out when there are none. Before you run it, look at the list again: if the projects or the rules have changed since your question, ask again.

## 4. Report

Say what was deleted and where it was on, that new chats follow the change, and that they can ask for it back.

## Restore a deleted subharness

The list shows deleted ones under `deleted`, with the projects they were on in.

- **Back in the projects the user named.** With none named, that is the current project if it had it on:

  ```sh
  {{vbear}} --json harness subharness restore NAME --only PROJECT,PROJECT
  ```

- **Back everywhere it was on**, when the user said so or agreed to it: use `--also` with those projects in place of `--only`.
- **A project's own rules** return with `restore project`, or with the project's identity and `--also`.

If you brought it back in fewer projects than before, say which ones and offer the rest. If a deleted one isn't listed, `{{vbear}} --json harness subharness show NAME` still lists its stored versions for `restore --digest DIGEST`.
