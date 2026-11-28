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
- 카드의 `touches`가 실제로 바꾸거나 만들 production 파일과 고칠 설계 문서를 가리키는가. 허용 경로의 정본인 `allowed`가 `touches`와 테스트를 모두 포함하는가. production 파일명은 테스트 파일을 자동으로 포함하지 않는다. glob이나 불필요하게 넓은 범위는 거부한다.
- 소비자가 늘 때마다 커지는 공용 등록·반입·목록 지점(import 목록, vendor 폴더, manifest)이 있는가. 한 Task가 그 지점을 `touches`로 소유해 소비자 전부의 필요를 한 번에 착륙시키는가. 소비 Task의 dep에 소비하는 등록 계약(등록된 이름·공개 함수)이 적혔으며, 그 지점을 `allowed` 밖 확장으로 고치게 설계하지 않았는가.
- Are deps valid and ordered, both within this Goal and across Goals? Are cross-goal references in # Goals? Look for cycles, missing prerequisites, duplicated dependency work and consumers scheduled before the contract they need.
- Which deps can be removed? 각 dep가 소비하는 계약은 설계 본문의 해당 Task 한 줄에서 찾는다. 파일 겹침이나 서술 순서만 나타내는 dep는 지운다. 다른 Goal의 전체 검토 Task(`goal_review`) dep는 Goal 전체를 기다리므로, 그 Task 한 줄에 Goal 전체가 먼저 끝나야 하는 이유가 없다면 계약을 착륙하는 Task로 바꾼다. If the longest chain equals the Task count or `review-deps` in the save_draft result's `width:` line is nonzero, re-examine every link: cut each dep that names no consumed contract (or no whole-Goal reason); a dep that names one stays. Missing contract or whole-Goal reason is blocking; width numbers are signals, not findings by themselves.
- Is each Task one implementer run, roughly 300 lines or fewer? Split at a real behavior boundary when needed, and keep each split's acceptance conditions meaningful. Do not insert a Goal review Task; registration adds it.
- Trace failure, restart, interrupted work and concurrent execution paths where applicable. Who owns state and resources? What happens after partial success? Check validation before side effects and whether durable state and in-memory state can diverge. Require discriminating tests for these boundaries, not a generic gate-pass promise.
- Are numeric thresholds measured or explicitly justified by an existing contract? Flag unmeasured numbers and invented performance claims; ask for evidence rather than declaring a convenient limit safe.
- Check that new Goal cards and added Tasks omit `id`, internal `deps` use 1-based index strings (`"1"`, `"2"`, ...), registered references use `G-<n>`/`T-<m>`/`G-<n>/T-<m>`, and proposed filenames and test names follow the target's rules.
- When the target is Theora, does the design follow DESIGN's direction, avoid activation flags, compatibility branches and migration code in the binary, and keep each Task inside its allowed paths? Does new recurring work state its calls, queries or connections against DESIGN §16? For another project, check only its relevant existing documents.
- If a Task introduces a build or test system into a repository without theora.gate.json, does its spec require gate creation and do allowed and touches include that path? Check the marker commands in the contract. That Task has no gate at its base; subsequent Tasks use the gate after it merges.
- Do existing gate commands start on current main? If this Goal fixes a main gate failure caused by code or tests, does the card include failure evidence and the Task that makes the candidate pass? Are there no unresolved pre-registration confirmation items left in the card?
- Remove overdesign: speculative roles, storage, APIs, retries and future extension points. Reuse the existing owning component. Move unrelated defects and later work to the exclusions section.
- 큰 수정이나 검토 지적 반영 뒤에는 증상만 가리는 예외 문장·특수 분기를 덧붙이지 않았는지 확인한다. 원인에서 나온 한 문장 찾기 기준으로 설계 본문의 모든 절과 Goal 카드의 모든 Task(`title`·`spec`·`touches`·`allowed`·`deps`·`checks`) 및 `width:` 줄에 같은 원인이 남아 있지 않은지 전수 점검한다.

In a short reply in the language named in `# Language` (Korean when there is none), list what you fixed and what remains, with evidence or the question needed for each remaining issue. Explain the next step. For review requests and engine registration, follow the contract's registration flow.
