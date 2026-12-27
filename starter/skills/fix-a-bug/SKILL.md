---
name: fix-a-bug
description: Find the cause of a bug and fix it with proof. Use when something is broken, fails, crashes or gives the wrong result.
---

# Fix a bug

1. **See it fail.** Reproduce the problem and keep the exact input, output and error. If you can't, say what you tried and ask for what is missing.
2. **Find the cause.** Follow the failure back to the first thing that went wrong. Check your explanation with evidence, such as a log line, a debugger or a small experiment.
3. **Write a failing test** that shows the bug, and run it to see it fail for the right reason.
4. **Fix the cause, not the symptom.** Keep the change small.
5. **Prove it.** Run the new test, the related tests and the original steps.
6. **Look for siblings.** Search for the same mistake elsewhere and report what you find.

If two fixes in a row fail, stop. Your explanation is probably wrong, so return to step 2.
