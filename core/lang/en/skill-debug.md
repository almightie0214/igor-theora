---
name: debug
description: Use this to find and fix the cause of an error, a failing test, or unexpected behavior. Reproduce the symptom, narrow down the cause, and explain it before making a fix.
---
# Debugging

1. **Reproduce the symptom.** Make it reproducible with one command or test and record the exact error. If you can't reproduce it, explain what you tried and what's missing, then ask the user. Don't guess at a fix.
2. **Find the first point of divergence.** Start where the error surfaced and trace the value back to its source. Check logs, recent commits, settings, and inputs.
3. **List possible causes and rule them out one at a time.** For each one, first decide what you'd expect to see if it were the cause, then check. Change only one thing at a time.
4. **Explain the cause before fixing it.** Briefly tell the user what's wrong and why, whether the same cause occurs elsewhere, and where and how you'll fix it.
5. **Fix the problem at its source.** Don't add checks or exception handlers that merely hide the symptom. Fix all occurrences of the same cause together.
6. **Check against the original symptom.** Verify that the command from step 1 now passes and that nearby tests still pass. Remove diagnostic output you added and temporary files you created.
