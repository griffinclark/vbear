# Security

Report a security problem privately through [GitHub's report form](https://github.com/griffinclark/vbear/security/advisories/new). Please don't open a public issue for it. Fixes go into the newest version.

## What to expect from vbear

- It makes no network requests. The editor's server listens only on `127.0.0.1` and needs the private link that `vbear harness ui` prints.
- A harness can contain tools, and your agents can run them with your permissions. Import or install a harness only from someone you trust.
- The same goes for a skill from a file. vbear shows you all of it before it saves anything and points out text that a formatted page hides. It can't tell whether the instructions are safe, or whether the source named in the file is true. It never runs a skill's scripts, and it doesn't grant the permissions a skill asks for: Claude Code gets such a skill's name and description from vbear and reads the rest as text, so commands and tool permissions in the file have no effect.
- The rules in a harness are instructions to an agent. They are not a sandbox and can't stop an agent from ignoring them.
