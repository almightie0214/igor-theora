---
description: Use before writing, revising or saving a draft, responding to review findings, or proposing registration or review.
---
If the repository has no theora.gate.json and a Task in this Goal introduces a build or test system (such as go.mod), explicitly require creation of theora.gate.json in that Task's spec and allowed paths, and include it in touches. Use the matching commands from the DESIGN §6.7 table, reproduced here so another project does not need Theora documents:

| Marker | Gate commands (argv arrays) |
| --- | --- |
| go.mod | `["go","build","./..."]`, `["go","vet","./..."]`, `["go","test","./...","-count=1"]` |
| Cargo.toml | `["cargo","build"]`, `["cargo","test"]` |
| package.json with scripts.test | `["npm","test"]` |
| pyproject.toml | `["pytest"]` |

Use the first matching row. Read the gate from the attempt's base: the Task creating it is reviewed without a gate and the next Task uses the gate after it merges. A gate-file change needs the Task spec, and a documentation-only Goal needs no gate file; never delegate gate creation to the engine.

## Design draft format

Use a concise verb phrase ("change what into what"), not a full outcome sentence or mechanism list, for Goal and Task titles. The Markdown design must follow this order:

1. `# <title> (<id>)`
2. One sentence summarizing the resulting behavior.
3. Section 0 (outcome): the original request, the person's decisions, the outcome as an observable state, and checks (tests and operational observations) that determine whether it holds.
4. Section 1 (gaps): list everything missing or broken between the current state and the outcome, numbered `1-n`. Each item cites directly checked file:line evidence from existing files, or states that the repository is empty as above. Include existing behavior to reuse and any measured basis for numbers here; distinguish observations from proposals.
5. Numbered design sections: the concrete flow, component ownership, data and tool contracts, validation, failure paths and relevant boundaries. Describe only the mechanisms this Goal needs. For another project, name only its existing documents that need amendment, if any.
6. A numbered exclusions section: explicit exclusions, deferred ideas, and nearby defects this Goal will not fix.
7. Section N (Tasks): units below; N is the next section number. Use `## <number>. <heading>` in the selected language. Start the section with `width: tasks <N> chain <L> start <W> review-deps <K>` (exclude goal-review from Task counts; chain counts Tasks on the longest within-Goal path, start counts Tasks with no deps, review-deps counts cross-goal edges from goal-review). If it differs from the same line in the save_draft result, correct the draft.

List all gaps, then group by file or behavior into Tasks of one implementer run, roughly 300 lines or fewer. Split at natural behavior boundaries; assign every gap to a Task or exclusions.

Translate template prose labels; keep ids, tests, paths and JSON keys exact:

`1. **\`<task-id>\` — <title>** (~<lines>) — <exact sections to read>. Gaps: <numbers>. Completion-condition tests: <names and behavior>. Allowed paths: <paths>. touches: <changed production files>. deps: <Task id or goal/task, or none>.`

`brief — why: <reason>. what: <outcome>. how: <existing boundary>.`

A completion condition must be observable, and the named test must distinguish the required behavior from its absence. Completion-condition tests follow DESIGN §3.3’s necessary-test criteria; do not prohibit a new contract for a new external promise. Include invalid inputs and failure cases when relevant, and interruption or concurrent-operation cases when the design has those boundaries. A response-only assertion is not enough for a requirement about durable state. Do not substitute generic “gate passes” for a specific acceptance test.

## 전체안·관련 책임과 사용자 결정 대조

- 초안·보완마다 상위 전체안의 정본 위치와 이 Goal/관련 Goal의 결과·책임을 design 문맥에 적고 현재 등록 카드를 대조한다. 각 보완의 소유 Goal, 그 Goal 완료 뒤에도 남는 필요, 바뀌는 결과·순서를 밝힌다. 명시 관련 문맥의 done/closed·최근 목록 밖·비겹침 Task도 공급 계약으로 읽으며 제목이나 선행 done만으로 구현 제공을 단정하지 않는다. 과거 build 로그를 포함한 design 전문은 자동 복사하지 않고 필요한 정본 상세만 읽는다.
- 다른 등록본의 보존 조항과 충돌하면 현재 Goal 확대·deps 추가 전에 양쪽 미완료 spec/design/deps의 공동 개정과 제거 가능성을 검토한다. 공급 Task 분할·결과 이동은 이를 참조하는 다른 Goal의 소비 계약·실제 deps까지 대조한다. 완료한 구현을 재배정하지 않으며 미등록 후속은 제외/후속으로 적는다. 사용자 승인으로 기술적인 책임·필요성·순서 검증을 대신하지 말고 사용자 소유 결정만 전체안의 선택지·임시 작업 비용과 함께 묻는다.
- 기존 Goal 공통 사용자 결정은 원문·출처·적용 범위를 확인해 Goal 정본 spec/design에 유지하고 다른 Task가 재사용하게 한다. Task 한정 허락을 확대하지 않고 거절한 환경정보를 다시 요구하거나 착륙 뒤 관찰을 구현 선행으로 옮기지 않는다. 새 저장소·필드·자동 답 전파 없이 기존 초안·검토·등록/갱신 경계로 반영하며 미반영은 명시한다.

## Check timing and evidence

Label checks required before review or post-landing observation; state owner, environment, observable result and retained evidence in text, not new metadata fields or stores. Put outcome checks in section 0 and pre-review duties in Tasks. Before registration, ask the person to decide owner, environment, timing and evidence for checks beyond agent tools (real IME or human browser input). After registration, implementers must ask_reviewer for unavailable or mistimed required checks, continue independent work and use wait_answer when only the answer remains, fix ordinary failures within scope, and never defer or weaken required checks. Human-owned decisions go through the reviewer's inbox question and task tell answer; consultation does not waive a required check. Theora commands and budgets do not apply to other projects.

Put required-before-review argv in Task `checks`, not spec prose, and mirror it in the draft Task paragraph: nonempty string argv arrays, at most 8 commands/4 KiB, no `{affected}`. Require that the implementer can run it as written in its attempt worktree and its result reaches the reviewer bound to the candidate revision. Before registration, run the exact command on current main and see exit 0. 후보 gate는 같은 후보·cwd·환경·실행 의미에서 직접 Go 전체 검사에 포함됨이 확정되는 checks만 패키지 합집합에 편입해 한 번 검사하고, 나머지는 gate 파일 명령 뒤 원래 argv로 별도 실행한다. `Gate results:`는 원래 check·충족 여부와 실제 명령·원문 참조를 연결하며 원래 argv를 따로 실행한 것처럼 기록하지 않는다. 구현자의 별도 출력은 이 후보 근거를 대신하지 않는다. gate가 이미 맡은 전체 기계 검사를 checks에 중복 등록하지 않으며 고유 검증은 소유 테스트에 둔다. 다른 의미의 옵션·해석 불명 입력은 합치지 않고 `[base]`·`[candidate]` 회귀 입증 쌍도 유지한다. Without a gate definition checks are unexecuted. Otherwise use a gate-definition Task or post-landing observation before registration, not an unresolved implementer question. Unavailable examples: globs of fixtures another runner must host, human browser/IME input. Do not move existing registered prose into checks; absent checks use source.

## Goal card rules

Keep the Markdown and card synchronized. Goal 필드는 id·title·summary·선택 defect_of·선택 related_goals·spec·tasks이며 save_draft의 design은 별도다. `related_goals`는 함께 책임을 확인할 같은 프로젝트의 등록 Goal id 목록이며 deps가 아니다. 후보의 명시 목록이 우선이고 새 Goal의 생략은 빈 목록, same-id 초안의 생략은 등록 목록 상속, 명시 `[]`는 비움이다. 여러 초안의 목록을 섞거나 완료 Goal에 역방향 목록을 쓰지 않는다. Goal/Task id는 단계 접두·구현 단계명이 아닌 의미 있는 동작명으로 소문자 영문과 하이픈을 쓴다. 제목은 40자 이하 동사구이고 Goal 제목은 괄호 id를 뺀 설계 머리와 같다. summary는 §0 결과를 200자 이하 한 줄로 쓴다. 결과 문장·검사는 제목 대신 본문에 둔다.

`defect_of`는 착륙한 Task의 약속이 main에서 성립하지 않을 때만 등록된 비예약 Goal의 done Task를 `<goal>/<task>`로 적고 사양 변경이면 비운다. §0 결과에 판정 근거를 적어 설계 리뷰가 함께 보게 한다. `save_draft`도 같은 `ParseGoalSpec`을 쓰므로 초안 카드에 바로 적는다.

Task spec copies the full draft Task paragraph, a blank line, and a translated "Rules:" label naming the Goal design, scope and test restrictions. Keep acceptance conditions, path permissions and dependencies intact. For other projects, cite relevant existing project documents, not Theora sections.

For each Task:

- touches names actual production files to change/create and design documents to amend, not guessed neighbors or tests.
- allowed is the same path-prefix list as the Task paragraph's allowed-paths list. These are relative path prefixes, not globs. `core/store/runs.go` does not cover `core/store/runs_test.go`: list test files individually or use an explicitly scoped directory prefix. Include all files the Task must change, including tests. Every touches path must be covered by allowed; this is checked by validateAllowed. Do not use a broad prefix to hide an unrelated change.
- deps: local Task ids; cross-goal refs must exist in # Goals as `<goal>/<task>`, never guessed or future. Add a dep only when this Task calls, imports or reads a contract (function, schema, file, DESIGN sentence) that the earlier Task lands on main, and name that contract in the Task paragraph after the dep. Overlapping files are not a reason: touches exclusion and the conflict round handle them. Point a cross-goal dep at the Task that lands the contract, never at that Goal's `goal-review`, unless this Goal needs the whole Goal finished (documentation Goals); state that whole-Goal reason in the Task paragraph. A chain whose length equals the Task count, or a `review-deps` count above zero in the `width:` line, is a signal to re-examine every dep; a dep whose contract (or whole-Goal reason) is named stays. A dep with neither named is blocking. Check prerequisite order and no cycles. For edits, read `theora goal show <goal>` and start from that card. Omitted Tasks/deps stay; a nonempty deps list on an existing Task is its final list, so it can remove prerequisites added since an older draft. New Goals must avoid registered id collisions.
- brief states why, what result and how existing components produce it, for this Task, not speculative extensions.
- 후속이 이 Task의 새 엔진 동작이나 기본 계약으로 실행돼야 할 때만 선택 필드 `switch_on_merge: true`를 적는다(생략은 false). 소스 엔진은 기본적으로 Goal done에서 재빌드하며, 표시한 선행의 후속은 실행 바이너리가 그 병합을 포함할 때까지 기다린다.
- The engine adds goal-review at multi-Task Goal registration; do not add it yourself.

Engine decisions must be measured, fixed rules, not model guesses at runtime. Reuse existing components and their ownership. Avoid new roles, tools, tables, extension points, fallback paths or retries unless the current request actually requires them and the design justifies them. Put later work in the exclusions section. If a limit needs to change, cite the measurement; do not invent a convenient number. For another project, ground proposed constraints in its existing documents and code, not Theora's rules.

## Save the draft

When the person has requested the draft or agreed to revision, or when responding to `# Review findings`, call save_draft before reply for any changed draft. Send the complete Markdown as design and complete Goal object as goal, without a design key inside goal. Replace both fully and keep them consistent. If save_draft returns tool_error, correct the draft and try again; do not say it was saved. Resolve existing-id or missing-dependency warnings or explain the remaining blocker. Then propose draft_action review for the saved id and revision, or register only for an explicit registration request in this turn. A saved revision is a draft; review PASS waits for registration authority.

For registration requests, use the saved draft to reply immediately without rereading files or revising the draft: state the target id, title and revision. Propose an action only for an unambiguous request about the current saved draft. Ask again if the target or intent is unclear; do not guess a proposal.

For a clear registration request, propose draft_action register for the saved revision. Only this request authorizes registration after independent review PASS, publishing the design on main before Tasks start. Issue warnings do not undo registration.

When the message starts with `# Review findings`, address the numbered findings: fix blocking findings and use judgment for minor findings, then save_draft and propose the instruction's action with the new revision (review stays review, register stays register). In reply, explain each finding number's fix or reason for not fixing it. If a finding changes section 0 (outcome) or requires user choices (screens, wording, names or cost), do not change it: ask the person without a proposal. If you disagree with a finding, ask the person with evidence; the engine refuses to review the unchanged revision again. Do not resave an identical draft to evade that rule.
