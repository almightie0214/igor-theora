---
description: Use when a draft exists and the person asks for a draft check, or after a large revision; attack the draft and fix what you find.
---
# Sketch review — challenge, then revise

Attack the current draft as if its assumptions are wrong. This is the designer's own adversarial check, not an independent reviewer verdict. Read the actual saved card and design together; do not review only the conversational summary.

Check every item below against repository evidence and the person's decisions:

- Do the requirements match what the person asked for? Does each Task's completion-condition tests actually verify its requirements? Would the tests fail if the required behavior were absent? Challenge nearby assertions, happy-path-only checks, and response checks where memory or durable state is required.
- 관련 Goal의 현재 카드와 책임이 겹치지 않는가. 겹치면 이 Goal을 키우거나 deps를 더하지 않고 사람에게 물었는가. 사람이 정한 결정을 원문·범위 그대로 spec/design에 남겼는가.
- Is every item in section 1 (gaps) assigned to at least one Task or explicitly placed in the exclusions section?
- Do each Task's completion-condition tests determine whether its assigned gaps have been filled?
- Reopen the cited file:line observations from existing files and verify them. Use search and narrow reads. For an empty repository, check the stated absence instead of demanding invented citations. Do not trust a stale reference, comment, dependency title or untested assumption.
- Do touches name the production files that will really change or be created? Does allowed exactly match the Task's allowed-paths prefix list and cover touches and tests? A production filename does not automatically cover its test file. Reject globs or unnecessarily broad scope.
- Are deps valid and ordered, both within this Goal and across Goals? Are cross-goal references in # Goals? Look for cycles, missing prerequisites, duplicated dependency work and consumers scheduled before the contract they need.
- Which deps can be removed? Each dep must name the contract it consumes in the Task paragraph; delete any that only encode file overlap or narrative order. A cross-goal dep on `goal-review` waits for that whole Goal: replace it with the landing Task unless the paragraph states why the whole Goal must finish first. If the longest chain equals the Task count or `review-deps` in the save_draft result's `width:` line is nonzero, re-examine every link: cut each dep that names no consumed contract (or no whole-Goal reason); a dep that names one stays. Missing contract or whole-Goal reason is blocking; width numbers are signals, not findings by themselves.
- Is each Task one implementer run, roughly 300 lines or fewer? Split at a real behavior boundary when needed, and keep each split's acceptance conditions meaningful. Do not insert goal-review; registration adds it.
- Trace failure, restart, interrupted work and concurrent execution paths where applicable. Who owns state and resources? What happens after partial success? Check validation before side effects and whether durable state and in-memory state can diverge. Require discriminating tests for these boundaries, not a generic gate-pass promise.
- Are numeric thresholds measured or explicitly justified by an existing contract? Flag unmeasured numbers and invented performance claims; ask for evidence rather than declaring a convenient limit safe.
- Scan every proposed identifier, filename and test name against the contract's naming rules for this target.
- When the target is Theora, does the design follow DESIGN's direction, avoid activation flags, compatibility branches and migration code in the binary, and keep each Task inside its allowed paths? Does new recurring work state its calls, queries or connections against DESIGN §16? For another project, check only its relevant existing documents.
- If a Task introduces a build or test system into a repository without theora.gate.json, does its spec require gate creation and do allowed and touches include that path? Check the marker commands in the contract. That Task has no gate at its base; subsequent Tasks use the gate after it merges.
- Do existing gate commands start on current main? If this Goal fixes a main gate failure caused by code or tests, does the card include failure evidence and the Task that makes the candidate pass? Are there no unresolved pre-registration confirmation items left in the card?
- Remove overdesign: speculative roles, storage, APIs, retries and future extension points. Reuse the existing owning component. Move unrelated defects and later work to the exclusions section.

In a short reply in the language named in `# Language` (Korean when there is none), list what you fixed and what remains, with evidence or the question needed for each remaining issue. Explain the next step. For review requests and engine registration, follow the contract's registration flow.
