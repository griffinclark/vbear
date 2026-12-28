<img src="docs/griffin.svg" alt="The vbear griffin" width="256" height="256">

# vbear

vbear keeps the rules and skills that guide your coding agents in one place, and gives them to Claude Code and Codex in every project. You change them once, each change is a new version, and you can go back.

It is free and open source. It runs only on your computer, with no account, server or tracking.

## Get started

vbear is tested and supported only on macOS. You need a Mac, Git, and Claude Code or Codex.

```sh
brew install griffinclark/tap/vbear
```

Then, in one of your projects:

```sh
vbear
```

This opens vbear in your browser. Pick Claude Code, Codex or both, and it takes you through the steps for that tool: choose your rules, connect the tool and try it. Each step tells you what it adds before you press.

<img src="docs/setup.png" alt="The first setup step, which asks whether you use Claude Code, Codex or both" width="820">

Your set of rules and skills is called your **harness**. To check that it works, open a new chat and ask:

> Which vbear harness is active here?

Codex follows your harness only in projects you add. Run `vbear` again to add more: open **options**, then **Set up an agent**.

Prefer the terminal? `vbear init` does the same setup, and running it in another project adds that project. Neither one replaces what is already there.

## Make it yours

Tell your agent what should change. In Claude Code:

```text
/vbear-harness-update always run the linter before you say a task is done
```

In Codex, type `$vbear-harness-update` instead. The agent works out whether the rule belongs to this project or to all of them, saves a new version and tells you what changed. New chats follow it.

To edit the files yourself, run `vbear`. After setup, it opens the editor in your browser.

You can also [add a skill that someone published](docs/guide.md#add-a-skill-from-a-file). You read it and choose which projects get it before vbear saves anything.

## What it changes on your computer

| Where | What | When |
| --- | --- | --- |
| `~/Library/Application Support/Vbear`, or `~/.local/share/vbear` on Linux | Your harness, every version of it, and your settings | Always |
| Claude Code | A local plugin and the `/vbear-` commands. Your harness applies in every folder. | After you agree |
| Codex | A section in `~/.codex/AGENTS.md`, skill settings and the `$vbear-` commands. Your harness applies in projects you add. | After you agree |
| Your projects | Nothing, unless you [pin a version](docs/guide.md#pin-a-project-to-one-version) or add a project skill | When you ask |

To disconnect everything, see [Remove vbear](docs/guide.md#remove-vbear).

## Learn more

- [Guide](docs/guide.md): everyday use, project rules, versions, backups and fixes for common problems
- [Move a harness](docs/moving-a-harness.md) to another computer, or from an older vbear
- [Contribute](CONTRIBUTING.md) and [report a security problem](SECURITY.md)

vbear is for one person today. Sharing with a team comes later. The Linux and Windows [downloads](https://github.com/griffinclark/vbear/releases) are unsupported.

[MIT license](LICENSE)
