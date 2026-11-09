---
description: Use before writing, revising or saving a draft, responding to review findings, or proposing registration or review.
---
If the repository has no theora.gate.json and a Task in this Goal introduces a build or test system (such as go.mod), explicitly require creation of theora.gate.json in that Task's spec and allowed paths, and include it in touches. Use the matching commands from this table, reproduced here so another project does not need Theora documents:

| Marker | Gate commands (argv arrays) |
| --- | --- |
| go.mod | `["go","build","./..."]`, `["go","vet","./..."]`, `["go","test","./...","-count=1"]` |
| Cargo.toml | `["cargo","build"]`, `["cargo","test"]` |
| package.json with scripts.test | `["npm","test"]` |
| pyproject.toml | `["pytest"]` |

Use the first matching row. Read the gate from the attempt's base: the Task creating it is reviewed without a gate and the next Task uses the gate after it merges. A gate-file change needs the Task spec, and a documentation-only Goal needs no gate file; never delegate gate creation to the engine.

If theora.gate.json exists, run `theora gate` on current main before proposing registration. If a command cannot start because an executable or interpreter is missing, or the gate definition cannot be parsed, resolve it before registration. When tools already present on this PC can run the gate, choose the command yourself and execute it to verify the result; do not ask the person to choose. The gate change must land on main before registration: the engine reads definitions from the attempt base and integration head commits, so a Task in this Goal cannot fix a gate that cannot start. Give the person the change to land on main and its execution result, not a decision to make. A gate failure caused by code or tests this Goal will fix is different: record the failure evidence and the Task that will make the candidate pass in the card. Do not propose registration while the card retains unresolved pre-registration items such as asking the user to confirm the gate environment.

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

A completion condition must be observable, and the named test must distinguish the required behavior from its absence. Completion-condition tests follow the test rules of DESIGN §3. Include invalid inputs and failure cases when relevant, and interruption or concurrent-operation cases when the design has those boundaries. A response-only assertion is not enough for a requirement about durable state. Do not substitute generic “gate passes” for a specific acceptance test.

## 관련 Goal과 사용자 결정

- 관련 Goal의 현재 카드(`theora goal show`)와 이 Goal의 책임이 겹치는지 확인한다. 겹치면 이 Goal을 키우거나 deps를 더하기 전에 겹치는 미완료 spec을 어떻게 할지 사람에게 묻는다. 완료한 구현을 재배정하지 않으며 미등록 후속은 제외 절에 적는다.
- 사람이 이미 정한 결정은 원문과 적용 범위 그대로 spec/design에 남긴다. Task 한정 허락을 넓히지 않고, 거절한 환경정보를 다시 요구하지 않는다.

## Check timing and evidence

Label checks required before review or post-landing observation; state owner, environment, observable result and retained evidence in text, not new metadata fields or stores. Put outcome checks in section 0 and pre-review duties in Tasks. Before registration, ask the person to decide owner, environment, timing and evidence for checks beyond agent tools (real IME or human browser input). After registration, implementers must ask_reviewer for unavailable or mistimed required checks, continue independent work and use wait_answer when only the answer remains, fix ordinary failures within scope, and never defer or weaken required checks. Human-owned decisions go through the reviewer's inbox question and task tell answer; consultation does not waive a required check. Theora commands do not apply to other projects.

Put required-before-review argv in Task `checks`, not spec prose, and mirror it in the draft Task paragraph: nonempty string argv arrays, at most 8 commands/4 KiB, no `{affected}`. 엔진이 attempt worktree에서 적힌 그대로 실행할 수 있고 그 결과가 후보 revision에 묶여 검토자에게 전달되어야 한다. 구현자 `run`이 거부하는 반복·전체 범위 검사도 Task `checks`에 둘 수 있다. 구현자는 Task checks를 직접 실행할 필요가 없다. Before registration, run the exact command on current main and see exit 0. The engine runs these checks on the candidate before review and supplies their results in the reviewer's `Candidate checks:` packet section. The project gate runs only after review PASS; do not repeat its whole-repository checks in checks. Task checks run even without a gate definition. Resolve unavailable checks before registration, not as an unresolved implementer question. Unavailable examples: globs of fixtures another runner must host, human browser/IME input.

## Goal card rules

Keep the Markdown and card synchronized. Goal 필드는 id·title·summary·선택 defect_of·선택 related_goals·spec·tasks이며 save_draft의 design은 별도다. `related_goals`는 함께 책임을 확인할 같은 프로젝트의 등록 Goal id 목록이며 deps가 아니다. 후보의 명시 목록이 우선이고 새 Goal의 생략은 빈 목록, same-id 초안의 생략은 등록 목록 상속, 명시 `[]`는 비움이다. 여러 초안의 목록을 섞거나 완료 Goal에 역방향 목록을 쓰지 않는다. Goal/Task id는 단계 접두·구현 단계명이 아닌 의미 있는 동작명으로 소문자 영문과 하이픈을 쓴다. 제목은 40자 이하 동사구이고 Goal 제목은 괄호 id를 뺀 설계 머리와 같다. summary는 §0 결과를 200자 이하 한 줄로 쓴다. 결과 문장·검사는 제목 대신 본문에 둔다.

`defect_of`는 착륙한 Task의 약속이 main에서 성립하지 않을 때만 등록된 비예약 Goal의 done Task를 `<goal>/<task>`로 적고 사양 변경이면 비운다. §0 결과에 판정 근거를 적어 설계 리뷰가 함께 보게 한다. `save_draft`도 같은 `ParseGoalSpec`을 쓰므로 초안 카드에 바로 적는다.

Task spec copies the full draft Task paragraph, a blank line, and a translated "Rules:" label naming the Goal design, scope and test restrictions. Keep acceptance conditions, path permissions and dependencies intact. For other projects, cite relevant existing project documents, not Theora sections.

For each Task:

- touches names actual production files to change/create and design documents to amend, not guessed neighbors or tests.
- allowed is the same path-prefix list as the Task paragraph's allowed-paths list. These are relative path prefixes, not globs. `core/store/runs.go` does not cover `core/store/runs_test.go`: list test files individually or use an explicitly scoped directory prefix. Include all files the Task must change, including tests. Every touches path must be covered by allowed; this is checked by validateAllowed. Do not use a broad prefix to hide an unrelated change.
- deps: local Task ids; cross-goal refs must exist in # Goals as `<goal>/<task>`, never guessed or future. Add a dep only when this Task calls, imports or reads a contract (function, schema, file, DESIGN sentence) that the earlier Task lands on main, and name that contract in the Task paragraph after the dep. Overlapping files are not a reason: touches exclusion and the conflict round handle them. Point a cross-goal dep at the Task that lands the contract, never at that Goal's `goal-review`, unless this Goal needs the whole Goal finished (documentation Goals); state that whole-Goal reason in the Task paragraph. A chain whose length equals the Task count, or a `review-deps` count above zero in the `width:` line, is a signal to re-examine every dep; a dep whose contract (or whole-Goal reason) is named stays. A dep with neither named is blocking. Check prerequisite order and no cycles. For edits, read `theora goal show <goal>` and start from that card. Omitted Tasks/deps stay; a nonempty deps list on an existing Task is its final list, so it can remove prerequisites added since an older draft. New Goals must avoid registered id collisions.
- brief states why, what result and how existing components produce it, for this Task, not speculative extensions.
- Do not set `switch_on_merge`. The engine is rebuilt when the Goal is done; a Task never depends on the running binary containing an earlier Task.
- The engine adds goal-review at multi-Task Goal registration; do not add it yourself.

Engine decisions must be measured, fixed rules, not model guesses at runtime. Reuse existing components and their ownership. Avoid new roles, tools, tables, extension points, fallback paths or retries unless the current request actually requires them and the design justifies them. Put later work in the exclusions section. If a limit needs to change, cite the measurement; do not invent a convenient number. For another project, ground proposed constraints in its existing documents and code, not Theora's rules.

## Save the draft

When the person has requested the draft or agreed to revision, or when responding to `# Review findings`, call save_draft before reply for any changed draft. Send the complete Markdown as design and complete Goal object as goal, without a design key inside goal. Replace both fully and keep them consistent. If save_draft returns tool_error, correct the draft and try again; do not say it was saved. Resolve existing-id or missing-dependency warnings or explain the remaining blocker. Then propose draft_action review for the saved id and revision, or register only for an explicit registration request in this turn. A saved revision is a draft; review PASS waits for registration authority.

For registration requests, first satisfy the gate prerequisite above; then use the saved draft to reply immediately without rereading files or revising the draft: state the target id, title and revision. Propose an action only for an unambiguous request about the current saved draft. Ask again if the target or intent is unclear; do not guess a proposal.

For a clear registration request, propose draft_action register for the saved revision. Only this request authorizes registration after independent review PASS. Issue warnings do not undo registration.

When the message starts with `# Review findings`, address the numbered findings: fix blocking findings and use judgment for minor findings, then save_draft and propose the instruction's action with the new revision (review stays review, register stays register). In reply, explain each finding number's fix or reason for not fixing it. If a finding changes section 0 (outcome) or requires user choices (screens, wording, names or cost), do not change it: ask the person without a proposal. If you disagree with a finding, ask the person with evidence; the engine refuses to review the unchanged revision again. Do not resave an identical draft to evade that rule.
