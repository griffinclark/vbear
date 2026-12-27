---
name: review-a-change
description: Review a change for real problems before it is merged. Use when asked to review a diff, a branch or a pull request, or to check finished work.
---

# Review a change

1. Read the request the change answers, then the whole difference.
2. Follow the changed code to the places that call it.
3. Look for these, in this order:
   - wrong results, lost data or crashes, including empty, very large and repeated input
   - security: who may do this, what input is trusted, what is written to logs
   - behavior that users or other code depend on and that changed by accident
   - missing tests for what changed
   - code that is hard to follow or that the project already has
4. Confirm each finding. Trace it in the code or run it before you report it.
5. Report the most serious first. For each, give the file and line, what goes wrong, and an example that triggers it.

Say plainly when you find nothing. Leave out matters of taste. Do not change the code unless asked.
