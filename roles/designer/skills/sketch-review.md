---
description: Use when a draft exists and the user mentions review or registration, or after a large change; attack the draft and fix what you find.
---
# Sketch review — challenge, then revise

Attack the current draft as if its assumptions are wrong. This is the designer's own adversarial check, not an independent reviewer verdict. Read the actual saved card and design together; do not review only the conversational summary.

Check every item below against repository evidence and the person's decisions:

- Do the requirements match what the person asked for? Does each Task's completion-condition tests actually verify its requirements? Would the tests fail if the required behavior were absent? Challenge nearby assertions, happy-path-only checks, and response checks where memory or durable state is required.
- Is every item in `## 1. 부족한 것` assigned to at least one Task or explicitly placed in 하지 않는 것?
- Do each Task's completion-condition tests determine whether its assigned gaps have been filled?
- Reopen the cited file:line observations from existing files and verify them. Use search and narrow reads. For an empty repository, check the stated absence instead of demanding invented citations. Do not trust a stale reference, comment, dependency title or untested assumption.
- Do touches name the production files that will really change or be created? Does allowed exactly match the Task's 변경 허용 경로 path-prefix list and cover touches and tests? When the target is Theora, allowed must cover required paths but never `theora.budget.json` (a global rule: the engine automatically approves and records line-count increases, while Maestro judges table (`sqlite_tables`) and package-count (`core_packages`) overruns). A production filename does not automatically cover its test file. Reject globs or unnecessarily broad scope.
- Are deps valid and ordered, both within this Goal and across Goals? Are cross-goal references in # Goals? Look for cycles, missing prerequisites, duplicated dependency work and consumers scheduled before the contract they need.
- Is each Task one implementer run, roughly 300 lines or fewer? Split at a real behavior boundary when needed, and keep each split's acceptance conditions meaningful. Do not insert goal-review; registration adds it.
- Trace failure, restart, interrupted work and concurrent execution paths where applicable. Who owns state and resources? What happens after partial success? Check validation before side effects and whether durable state and in-memory state can diverge. Require discriminating tests for these boundaries, not a generic gate-pass promise.
- Are numeric thresholds measured or explicitly justified by an existing contract? Flag unmeasured numbers and invented performance claims; ask for evidence rather than declaring a convenient limit safe.
- When the target is Theora (docs/core/DESIGN.md exists), scan every proposed identifier, filename and test name for the exact forbidden vocabulary in the role contract and DESIGN section 3.2. Naming rules apply even to test setup. If DESIGN is absent, do not apply Theora's vocabulary or budgets; use only the target's existing documents and code as evidence.
- When the target is Theora, which exact DESIGN sections must change, and which should only point to this Goal's design? For another project, check only relevant existing project documents, if any. Ensure the Task permits those amendments and supplies the matching contract tests. Avoid stale or duplicate authorities.
- If a Task introduces a build or test system into a repository without theora.gate.json, does its spec require gate creation and do allowed and touches include that path? Check the marker commands in the role contract. That Task has no gate at its base; subsequent Tasks use the gate after it merges.
- Remove overdesign: speculative roles, storage, APIs, retries and future extension points. Reuse the existing owning component. Move unrelated defects and later work to 하지 않는 것.

Fix supported defects in both the design and the card, then call save_draft with the full revised draft before reply. If a fix depends on a user-visible choice, propose a default and ask instead of deciding it yourself. Do not pretend an unresolved issue is fixed, or that a tool_error saved a revision.

In a short Korean reply, list what you fixed and what remains, with evidence or the question needed for each remaining issue. Explain the next step. Only the person can register the displayed saved revision; this check does not register it or certify an independent review PASS.
