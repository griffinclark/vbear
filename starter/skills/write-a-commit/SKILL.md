---
name: write-a-commit
description: Prepare a clean commit with a clear message. Use when asked to commit work or to write or improve a commit message.
---

# Write a commit

1. Look at the status and the full difference. Leave out unrelated edits, generated files and anything secret.
2. Put one purpose in each commit. Split the work if the message needs the word "and".
3. Run the project's checks.
4. Read recent commits and match their style. If there is none, use this:
   - a first line of up to 72 characters that says what the commit does, such as "Show an error when the file is missing"
   - a blank line, then why the change was needed and anything a reviewer could miss
5. Commit only what was asked. Do not push, change earlier commits or skip hooks unless told to.
