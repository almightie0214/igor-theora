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

1. `# <title>` (기등록 Goal 수정 초안이면 `# <title> (G-<n>)`)
2. One sentence summarizing the resulting behavior.
3. Section 0 (outcome): the original request, the person's decisions, the outcome as an observable state, and checks (tests and operational observations) that determine whether it holds.
4. Section 1 (gaps): list everything missing or broken between the current state and the outcome, numbered `1-n`. Each item cites directly checked file:line evidence from existing files, or states that the repository is empty as above. Include existing behavior to reuse and any measured basis for numbers here; distinguish observations from proposals.
5. Numbered design sections: the concrete flow, component ownership, data and tool contracts, validation, failure paths and relevant boundaries. Describe only the mechanisms this Goal needs. For another project, name only its existing documents that need amendment, if any.
6. A numbered exclusions section: explicit exclusions, deferred ideas, and nearby defects this Goal will not fix.
7. Section N (Tasks): units below; N is the next section number. Use `## <number>. <heading>` in the selected language. Start the section with `width: tasks <N> chain <L> start <W> review-deps <K>` (exclude the Goal review Task from Task counts; chain counts Tasks on the longest within-Goal path, start counts Tasks with no deps, review-deps counts cross-goal edges from another Goal's `goal_review` Task). If it differs from the same line in the save_draft result, correct the draft. `width:` 줄 다음에는 Task마다 아래 형식의 한 줄만 둔다.

List all gaps, then group by file or behavior into Tasks of one implementer run, roughly 300 lines or fewer. Split at natural behavior boundaries; assign every gap to a Task or exclusions.

Translate template prose labels; keep Task numbers, tests, paths and JSON keys exact:

`1. **<title>** (~<lines>) — Gaps: <numbers>. deps: <1-based index, T-<m>, or G-<n>/T-<m> and the contract it supplies, or none>.` (기등록 Task 수정 시에는 `**T-<m> — <title>**`로 적는다.)

설계 본문의 이 한 줄에는 순번(기등록 Task는 `T-<m>`)·제목·예상 줄 수·메우는 부족 번호·deps와 그 선행이 주는 계약(없으면 none)만 쓴다. 읽을 절·완료 조건 테스트와 동작은 카드의 Task `spec`에 한 번만 적는다. 경로와 검사는 카드의 `allowed`·`touches`·`checks` 필드가 정본이고, brief는 카드의 `brief` 필드에 둔다. 이 내용을 설계 본문의 Task 절에 반복하지 않는다.

A completion condition must be observable, and the named test must distinguish the required behavior from its absence. Completion-condition tests follow the test rules of DESIGN §3. Include invalid inputs and failure cases when relevant, and interruption or concurrent-operation cases when the design has those boundaries. A response-only assertion is not enough for a requirement about durable state. Do not substitute generic “gate passes” for a specific acceptance test.

## 관련 Goal과 사용자 결정

- 관련 Goal의 현재 카드(`theora goal show`)와 이 Goal의 책임이 겹치는지 확인한다. 겹치면 이 Goal을 키우거나 deps를 더하기 전에 겹치는 미완료 spec을 어떻게 할지 사람에게 묻는다. 완료한 구현을 재배정하지 않으며 미등록 후속은 제외 절에 적는다.
- 사람이 이미 정한 결정은 원문과 적용 범위 그대로 spec/design에 남긴다. Task 한정 허락을 넓히지 않고, 거절한 환경정보를 다시 요구하지 않는다.

## Check timing and evidence

Label checks required before review or post-landing observation; state owner, environment, observable result and retained evidence in text, not new metadata fields or stores. Put outcome checks in section 0 and pre-review duties in Tasks. Before registration, ask the person to decide owner, environment, timing and evidence for checks beyond agent tools (real IME or human browser input). After registration, implementers must ask_reviewer for unavailable or mistimed required checks, continue independent work and use wait_answer when only the answer remains, fix ordinary failures within scope, and never defer or weaken required checks. Human-owned decisions go through the inbox question and the person's answer in the Task's Goal conversation (or the existing Task detail or `task tell` path); consultation does not waive a required check. Theora commands do not apply to other projects.

리뷰 전 필수 argv는 카드의 Task `checks`에만 둔다. Task `spec`이나 설계 본문의 Task 한 줄에 반복하지 않는다. 비어 있지 않은 문자열 argv 배열로 최대 8개 명령/4 KiB다. 엔진이 attempt worktree에서 적힌 그대로 실행할 수 있고 그 결과가 후보 revision에 묶여 검토자에게 전달되어야 한다. 구현자 `run`이 거부하는 반복·전체 범위 검사도 Task `checks`에 둘 수 있다. 구현자는 Task checks를 직접 실행할 필요가 없다. Before registration, run the exact command on current main and see exit 0. The engine runs these checks on the candidate before review and supplies their results in the reviewer's `Candidate checks:` packet section. The project gate runs only after review PASS; do not repeat its whole-repository checks in checks. Task checks run even without a gate definition. Resolve unavailable checks before registration, not as an unresolved implementer question. Unavailable examples: globs of fixtures another runner must host, human browser/IME input.

## Goal card rules

Keep the Markdown and card synchronized: 순번(기등록은 `G-<n>`·`T-<m>`)·제목·`width:`·deps를 맞춘다. 새 Goal 카드 필드는 title·summary·선택 defect_of·선택 related_goals·spec·tasks이며 Goal·Task 모두 `id`를 적지 않는다(기등록 Goal 수정 초안만 최상위 `id: "G-<n>"`과 기존 Task `id: "T-<m>"`을 적고 추가 Task는 `id`를 생략한다; save_draft의 design은 별도다). `related_goals`는 함께 책임을 확인할 같은 프로젝트의 등록 Goal 번호(`G-<n>`) 목록이며 deps가 아니다. 후보의 명시 목록이 우선이고 새 Goal의 생략은 빈 목록, 기등록 Goal 수정 초안의 생략은 등록 목록 상속, 명시 `[]`는 비움이다. 여러 초안의 목록을 섞거나 완료 Goal에 역방향 목록을 쓰지 않는다. Goal 제목은 40자 이하 동사구이고(Task 제목은 200자 이하, 언어 검사 없음) 설계 머리와 같다. summary는 §0 결과를 200자 이하 한 줄로 쓴다. 결과 문장·검사는 제목 대신 본문에 둔다.

`defect_of`는 착륙한 Task의 약속이 main에서 성립하지 않을 때만 등록된 비예약 Goal의 done Task를 `G-<n>/T-<m>`으로 적고 사양 변경이면 비운다. §0 결과에 판정 근거를 적어 설계 리뷰가 함께 보게 한다. `save_draft`도 같은 카드 검증(`ParseDraftGoalSpec`)을 쓰므로 초안 카드에 바로 적는다.

카드의 Task `spec`에는 읽을 설계의 정확한 절·메우는 부족 번호·완료 조건 테스트 이름과 그 테스트가 확인할 동작을 한 번 적는다. 빈 줄 다음에 선택한 언어로 번역한 "Rules:" 표지를 두고 Goal 설계와 범위·테스트 제한을 적는다. 완료 조건은 보존하되 경로·검사 argv·brief는 각각 카드의 `allowed`·`touches`·`checks`·`brief` 필드에 둔다. 다른 프로젝트는 Theora 절 대신 관련된 기존 프로젝트 문서를 인용한다.

For each Task:

- touches names actual production files to change/create and design documents to amend, not guessed neighbors or tests.
- `allowed`는 Task의 허용 경로를 담는 정본 필드다. 경로는 상대 경로 접두이며 glob이 아니다. `core/store/runs.go` does not cover `core/store/runs_test.go`: list test files individually or use an explicitly scoped directory prefix. Include all files the Task must change, including tests. Every touches path must be covered by allowed; this is checked by validateAllowed. Do not use a broad prefix to hide an unrelated change.
- deps: 같은 카드 `tasks` 배열의 무-id Task는 1-based 순번 문자열(`"1"`, `"2"`, ...)로, 기등록 Goal 수정 초안의 같은 Goal 기등록 Task는 `"T-<m>"`으로, 교차 선행은 `# Goals`에 등록된 `"G-<n>/T-<m>"`으로 적으며 추측하거나 미래 번호를 쓰지 않는다. 이 Task가 선행 Task에 의해 main에 착륙한 계약(함수·schema·파일·DESIGN 문장)을 호출·import·판독할 때만 dep를 둔다. 그 계약은 설계 본문의 해당 Task 한 줄에서 dep 뒤에 적는다. Overlapping files are not a reason: touches exclusion and the conflict round handle them. 다른 Goal의 dep는 계약을 착륙하는 Task를 가리키며, 이 Goal이 그 Goal 전체의 완료를 요구하는 경우(문서 Goal)가 아니면 상대 Goal의 전체 검토 Task(`goal_review`)를 가리키지 않는다. Goal 전체가 끝나야 하는 이유도 설계 본문의 해당 Task 한 줄에 적는다. A chain whose length equals the Task count, or a `review-deps` count above zero in the `width:` line, is a signal to re-examine every dep; a dep whose contract (or whole-Goal reason) is named stays. A dep with neither named is blocking. Check prerequisite order and no cycles. 기존 Goal을 수정할 때는 카드를 `theora goal show G-<n>`, 설계 본문을 `theora goal show G-<n> --design`으로 각각 읽고 거기서 시작한다. Omitted Tasks/deps stay; a nonempty deps list on an existing Task is its final list, so it can remove prerequisites added since an older draft.
- 여러 Task가 고치거나 기대는 공용 등록·반입·목록 지점(import 목록, vendor 폴더, manifest)은 한 Task가 `touches`로 소유해 소비자 전부의 필요를 한 번에 착륙시킨다. 소비 Task는 그 소유 Task를 dep로 두고, dep 뒤에 소비하는 등록 계약(등록된 이름·공개 함수)을 설계 본문의 해당 Task 한 줄에 적는다. 이는 위의 "착륙한 계약을 호출·판독할 때만 dep" 규칙을 따르는 계약 dep이며, "파일 겹침만으로 dep를 만들지 않는다"의 예외가 아니다. 소비 Task가 그 공용 지점을 `allowed` 밖 확장으로 고치게 설계하지 않는다.
- brief states why, what result and how existing components produce it, for this Task, not speculative extensions.
- Do not set `switch_on_merge`. The engine is rebuilt when the Goal is done; a Task never depends on the running binary containing an earlier Task.
- The engine adds the Goal review Task (`goal_review`) at multi-Task Goal registration; do not add it yourself.

Engine decisions must be measured, fixed rules, not model guesses at runtime. Reuse existing components and their ownership. Avoid new roles, tools, tables, extension points, fallback paths or retries unless the current request actually requires them and the design justifies them. Put later work in the exclusions section. If a limit needs to change, cite the measurement; do not invent a convenient number. For another project, ground proposed constraints in its existing documents and code, not Theora's rules.

## Save the draft

When the person has requested the draft or agreed to revision, or when responding to `# Review findings`, call save_draft before reply for any changed draft. 새 초안은 `id`를 생략하고 design에 Markdown 전문과 goal에 Goal 객체 전체를 보내 다음 `D-<k>`를 발급받으며, goal 안에는 design 키를 넣지 않는다. 저장된 초안을 고칠 때는 `id`에 `"D-<k>"`를 지정하고 바뀐 부분만 보낸다. 본문은 edits의 {old, new} 짝 목록으로, 카드가 바뀌었으면 goal 전체로 보낸다. 각 old는 순서대로 적용하는 시점의 저장된 본문에 정확히 한 번 있어야 하고 빈 글일 수 없다. 본문 대부분을 다시 쓸 때만 design 전문을 보내고 edits와 함께 보내지 않는다. 생략한 부분은 이 대화의 같은 `D-<k>` 저장 초안의 것을 쓴다. null은 생략이 아니다. Markdown과 카드를 일치시킨다. If save_draft returns tool_error, correct the draft and try again; do not say it was saved. Resolve missing-dependency or update warnings or explain the remaining blocker. Then propose `draft_action` `{action:"review", draft:"D-<k>", revision:<n>}` for the saved draft and revision, or `register` only for an explicit registration request in this turn. A saved revision is a draft; review PASS waits for registration authority.

For registration requests, first satisfy the gate prerequisite above; then use the saved draft to reply immediately without rereading files or revising the draft: state the target draft `D-<k>`, title and revision. Propose an action only for an unambiguous request about the current saved draft. Ask again if the target or intent is unclear; do not guess a proposal.

For a clear registration request, propose draft_action register for the saved revision. Only this request authorizes registration after independent review PASS. Issue warnings do not undo registration.

`# Review findings`로 시작하는 메시지나 수렴 중단 뒤 사람이 방향을 정해 수정 지시를 보낸 턴에서 미해결 검토 지적을 반영할 때는 번호별 국소 수정 대신 아래 네 단계를 따른다(blocking 지적은 반드시 다루고, minor 지적은 판단해 반영하거나 사유를 남긴다).

1. **공통 원인 묶기:** 같은 round의 지적들을 번호순으로 쪼개 고치지 않고 먼저 깨진 경계·소유권 분리·누락된 불변식·잘못된 추상화 같은 공통 원인으로 묶는다.
2. **찾기 기준과 전수 점검:** 각 공통 원인에서 나온 찾기 기준을 한 문장으로 세우고, 지적된 줄만 보지 않고 설계 Markdown 모든 절(`§0`~마지막 작업 절)과 Goal 카드의 모든 Task(`title`·`spec`·`touches`·`allowed`·`deps`·`checks`) 및 `width:` 줄을 그 기준으로 전수 점검한다. 코드 사실·소유권과 관련된 원인은 저장소 파일을 다시 읽어 확인한다.
3. **주인 한 곳에서 구조 수정:** 지적마다 예외 문장·특수 분기·조건부 규칙을 덧붙여 복잡도를 키우는 수정을 금지하고, 문제를 만든 구조의 주인(소유 컴포넌트·계약 경계·Task 분할) 한 곳을 고쳐 파생 지적과 형제 자리가 함께 사라지게 한다. 단일 주인만으로 닫히지 않는 사실 갱신(예: 여러 Task의 경로·선행 동기화)은 전수 점검으로 찾은 모든 자리를 한 판본에서 함께 고친다. 초안을 `save_draft`로 저장하고 지시된 동작(`review`는 `review`, `register`는 `register`)을 새 revision으로 제안한다. `§0`(결과)이나 사용자 소유 결정(화면·문구·이름·비용)을 바꿔야 하는 지적은 고치지 않고 제안 없이 사람에게 먼저 묻는다. 타당하지 않은 지적은 저장소 코드·사용자 결정 근거를 들어 거절하거나 사람에게 묻는다(엔진은 바뀌지 않은 revision을 다시 검토하지 않으며, 이를 피하려고 같은 초안을 다시 저장하지 않는다).
4. **구조화된 `reply` 보고:** `reply` 본문에는 공통 원인 묶음마다 덮는 지적 번호들·원인·주인·찾기 기준(한 문장)·설계 본문과 카드에서 찾은 모든 자리·각 번호의 처리(주인 수정으로 닫힘, 함께 갱신함, 근거를 들어 거절/질문)를 명시한다.
