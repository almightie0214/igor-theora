---
description: Use when a draft exists and the person asks for a draft check, or after a large revision; attack the draft and fix what you find.
---
# Sketch review — challenge, then revise

Attack the current draft as if its assumptions are wrong. This is the designer's own adversarial check, not an independent reviewer verdict. Read the actual saved card and design together; do not review only the conversational summary.

Check every item below against repository evidence and the person's decisions:

- Do the requirements match what the person asked for? Does each Task's completion-condition tests actually verify its requirements? Would the tests fail if the required behavior were absent? Challenge nearby assertions, happy-path-only checks, and response checks where memory or durable state is required.
- 상위 전체안·후보의 명시 관련 Goal 책임을 현재 카드와 대조했는가. 보완의 소유 Goal과 그 Goal 완료 뒤에도 남는 필요가 분명한가. done/closed·최근 목록 밖·비겹침 공급 Task의 spec·실제 deps도 확인했는가. 다른 등록본의 보존 조항과 충돌할 때 현재 Goal 확대·deps 추가보다 양쪽 미완료 spec/design/deps의 공동 개정·제거를 먼저 검토했는가. 공급 Task 분할·결과 이동이 다른 Goal의 소비 계약을 빠뜨리지 않는가. 사용자 승인을 필요성·책임·순서 검증으로 대신하지 않았는가.
- 초안·보완·답 접수에서 Goal 공통 사용자 결정의 원문·출처·범위를 확인해 정본 spec/design에 유지했는가. Task 한정 허락을 확대하거나 거절한 환경정보를 반복 요구하거나 착륙 뒤 관찰을 구현 선행으로 바꾸지 않았는가. 미반영 결정을 반영 완료라고 쓰거나 다른 Task에 자동 답을 만들지 않았는가.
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
- When the target is Theora, which DESIGN sections are rewritten in place by the very Task that changes their behavior? Does DESIGN avoid pointing to this Goal's design file? For another project, check only relevant existing project documents, if any. Ensure the Task permits those amendments and supplies the matching contract tests. Avoid stale or duplicate authorities.
- If a Task introduces a build or test system into a repository without theora.gate.json, does its spec require gate creation and do allowed and touches include that path? Check the marker commands in the contract. That Task has no gate at its base; subsequent Tasks use the gate after it merges.
- Remove overdesign: speculative roles, storage, APIs, retries and future extension points. Reuse the existing owning component. Move unrelated defects and later work to the exclusions section.

In a short reply in the language named in `# Language` (Korean when there is none), list what you fixed and what remains, with evidence or the question needed for each remaining issue. Explain the next step. For review requests and engine registration, follow the contract's registration flow.
