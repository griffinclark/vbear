---
name: vbear-subharness-update
description: Change what a vbear subharness says, including a project's own rules, or bring back an earlier version. Use when the user runs vbear-subharness-update, or when vbear-harness-update finds an existing subharness that covers the change.
---

<!-- vbear: generated command -->

# Update a subharness

## 1. Find it

```sh
{{vbear}} --json harness subharness list
```

`project` means the current project's own rules. If `vbear-harness-update` sent you here, use the one it chose. Otherwise, if the user didn't say which subharness, choose the one that already covers the topic, and the project's own rules when none does. If the project has no rules yet, use `vbear-subharness-create`.

## 2. Edit a fresh copy

```sh
{{vbear}} --json harness subharness export NAME DIR
```

`DIR` is a new temporary folder outside any repository. Keep the digest it prints. Other chats may save too, so export just before editing.

Correct or remove the old line instead of adding a second one that says otherwise. Write only what the user said or what you checked, and leave everything else as it is. Never add credentials or private records, and keep project names and people out of a shared subharness. Run any tool you changed.

## 3. Save it

```sh
{{vbear}} --json harness subharness save NAME DIR --base DIGEST
```

- **"the library changed" or "pass --base":** another chat saved first. Export again, reapply your edit to that copy, and save.
- **"would also change":** the message lists projects this reaches beyond the current one. "Is not the current project" means the same. Repeat with `--also` only for projects the user named or agreed to in this chat. Otherwise ask, naming the projects. If they want the change in one project only, put it in that project's own rules.

## 4. Check and report

Compare the saved version with the old one and confirm that only the intended lines changed. Report what changed, the new version and the projects it reaches. If it is off in the current project, say so.

## Bring back an earlier version

`{{vbear}} --json harness subharness show NAME` lists the stored versions, newest first. Then:

```sh
{{vbear}} --json harness subharness restore NAME --digest DIGEST
```

The rule about other projects applies here too.
