# Goal 갱신은 바꿀 부분만 보낸다 (goal-patch)

## 0. 결과

사용자 요청(2026-10-22): Goal 갱신을 `{id, goal?, add?, update?}` 형식으로 바꾼다. 바꿀 부분만 보내고, 형식은 하나로 간다.

계기: T-794(`table-unify/detail-tables`)에서 Maestro가 detail-tables의 allowed·touches 하나를 바꾸려고 `update_goal`을 불렀다. 지금 갱신은 Goal 전체 JSON(모든 Task의 title·spec·touches·deps)을 다시 보내야 하고(`core/graph/spec.go:281`이 title·spec·touches를 필수로 받음), 저장값과 한 글자씩 비교한다(`core/store/goal_update.go:321`). Maestro가 done Task `table-frame`의 3.7 KB spec을 옮겨 쓰며 `<table>`에 백틱을 붙였고, 엔진이 `done_task_changed`로 거부해 사람에게 넘어갔다. 사람이 CLI로 고칠 때도 엔진이 덧붙인 goal-review와 deps를 "저장된 그대로" 넣어야 한다(OPERATOR-BRIEF §1). Goal에서 design 키를 빠뜨리면 저장값 유지지만, 바꾸지 않을 긴 글을 매번 옮겨 쓰는 구조 자체가 실패 원인이다.

결과로 바꿀 것:

- **`goal update`(CLI·Maestro `update_goal`)의 입력은 patch 하나다.**

  ```json
  {
    "id": "table-unify",
    "goal":   {"summary": "..."},
    "add":    [{"id": "new-task", "title": "...", "spec": "...", "touches": ["..."], "allowed": ["..."], "deps": ["..."]}],
    "update": [{"id": "detail-tables", "touches": ["..."], "allowed": ["..."], "add_deps": ["md-table-pipe/table-pipe"]}]
  }
  ```

  - `id`만 필수다. `goal`·`add`·`update`는 선택이며 다른 키는 거부한다.
  - `goal`: `title`·`spec`·`summary`·`design` 중 적은 것만 바꾼다. 값 규칙(길이·빈 값이면 지움)은 지금과 같다. Goal review run 시작 뒤 design 변경 거부도 같다.
  - `add`: 새 Task. 항목 형식은 `goal add`의 Task와 같다(title·spec·touches 필수, deps에 기존·새·다른 Goal Task). 이미 등록된 id면 `task_exists`로 거부한다. Goal review run이 시작됐으면 `review_started`. goal-review의 deps·touches·allowed 재계산은 지금과 같다.
  - `update`: 기존 Task. `id`와 바꿀 필드(`title`·`spec`·`brief`·`touches`·`allowed`)만 적고 적지 않은 필드는 저장값을 쓴다. 선행은 `add_deps`로 더하기만 한다. 등록되지 않은 id는 `task_unregistered`. 적은 값이 저장값과 모두 같으면 변경이 아니다(done Task에도 오류 없음). 값이 다르면 done Task는 지금처럼 `done_task_changed`, 선행 추가 조건(pending·blocked이고 goal-review 아님)도 지금처럼 `deps_changed`다.
  - Task 삭제·기존 deps 삭제 수단은 없다. 적지 않은 Task와 deps는 그대로다(`task_deleted` 규칙은 필요 없어진다).
  - 같은 id가 `add`·`update` 안이나 둘 사이에 두 번 나오면 `task_duplicate`로 거부한다.
  - 오류의 Path는 patch 위치(`$.add[j]…`, `$.update[j]…`)를 가리킨다. patch에 없는 저장 Task에서 난 오류(예: 재계산된 goal-review)는 `$.tasks.<id>`로 적는다.
- **구현은 지금의 검증·쓰기를 그대로 쓴다.** store가 patch를 저장된 Goal·Task·edge와 합쳐 지금과 같은 전체 정의를 만들고, 지금의 갱신 단계(`goalUpdateTasks`·`checkGoalUpdateGraph`·`writeGoalUpdate`, 기록 note `update_goal`의 `changed`·`before`)에 넘긴다. 새 검증 규칙을 따로 만들지 않는다.
- **설계 대화 등록은 그대로 동작한다.** 초안 카드는 지금처럼 전체 Goal JSON이다. 연결된 Goal의 등록(`core/store/design_goal.go`)은 카드를 patch로 바꿔 같은 경로로 갱신한다: 카드의 Goal 필드 → `goal`, 저장된 Task → `update`(카드의 title·spec·touches·allowed·brief, 카드 deps 중 저장에 없는 것만 `add_deps`), 새 Task → `add`. 카드에서 빠진 저장 Task는 지금처럼 그대로 남는다. 카드에 없는 기존 dep은 거부하지 않고 그대로 둔다(빠진 것은 삭제가 아니다).
- `goal add`, 콘솔·CLI의 다른 명령, Maestro packet의 `Registered Goal JSON:`(참고용 현재값)은 바꾸지 않는다.
- 확인:
  1. `go test ./core/store -run '^(TestGoalUpdate|TestGoalWriteTx)$' -count=1` exit 0. `TestGoalUpdate`가 patch로 다음을 단언한다: `update`에 allowed·touches만 적으면 그 Task의 title·spec·brief와 다른 Task가 그대로다. done Task를 저장값과 같은 값으로 적으면 오류 없이 변경 0이고, 다른 spec이면 `done_task_changed`다. `add_deps`가 선행을 더하고 기존 dep을 지우지 않는다. `add`가 Task를 더하고 goal-review deps를 다시 계산한다. `goal`에 summary만 적으면 design이 그대로다. `task_exists`·`task_unregistered`·`task_duplicate`와 모르는 키 거부, 오류 Path가 `$.update[0].touches` 꼴이다. 기존 시나리오(쓰기 실패 rollback, `changed`·`before` 기록)는 patch 입력으로 유지한다.
  2. `go test ./cmd/theora -run '^TestGoalCommands$' -count=1` exit 0. `GoalUpdateCommand`가 patch 파일로 `goal update`를 실행한다.
  3. `go test ./core/engine -run '^(TestDesignRegistration|TestDraftRegister|TestMaestro)$' -count=1` exit 0. 연결된 Goal의 초안 재등록이 카드에서 빠진 Task(자동 goal-review 포함)를 유지하는 `TestDraftRegister`의 기존 단언이 그대로 통과하고, `TestMaestro`의 `MaestroUpdatesGoalPatch`가 Maestro의 patch 저장과 다른 Goal 거부를 단언한다.
  4. 전체 검사는 gate가 한다.
  5. 착륙 뒤 운영자: 다음 Maestro `update_goal`이 바꿀 Task만 담은 patch를 보내는지 events의 `update_goal` 기록으로 본다. gate가 아니다.

## 1. 부족한 것

- 1-1. `core/graph/spec.go` `ParseGoalSpec`·`parseTask`가 갱신 입력에도 전체 Goal 형식(Task마다 title·spec·touches 필수)을 요구한다. patch 형식 parser가 없다.
- 1-2. `core/store/goal_update.go` `UpdateGoal`·`UpdateGoalTx`가 전체 JSON을 받아 모든 등록 Task가 있는지(`task_deleted`) 보고 값을 한 글자씩 비교한다.
- 1-3. `core/store/design_goal.go` `designGoalUpdate`가 빠진 Task를 저장값으로 채운 전체 JSON을 만들어 `UpdateGoalTx`에 넘긴다.
- 1-4. `core/engine/maestro_actions.go:105`가 `update_goal` 인자를 `ParseGoalSpec`으로 검사한다. `core/agent/maestro.go:65` `update_goal` 도구 설명이 "registered Goal object"이고, Maestro 계약(`roles/maestro/agent.md:20`)이 전체 형식 규칙(touches 필수 등)을 적는다.
- 1-5. DESIGN §10.4(`docs/core/design/10-cli.md:85-91`), §7.3 도구 표(`docs/core/design/07-agent.md:70`), §20 등록 문장(`docs/core/design/20-design-chat.md:122`)이 전체 형식을 적는다. OPERATOR-BRIEF §1(`docs/core/OPERATOR-BRIEF.md:42`)이 "엔진이 덧붙인 Task와 deps를 저장된 그대로 넣는다"를 요구한다.
- 1-6. TESTS.md GoalUpdate 계약(`docs/core/TESTS.md:195`)이 patch를 적지 않는다.

## 2. Task

**`goal-patch` — Goal 갱신은 바꿀 부분만 보낸다** — §0 전부. 부족한 것 1-1~1-6.

- `core/graph/goal_patch.go`(새 파일): `ParseGoalPatch(data) (GoalPatch, error)`. 키 검사·`goal` 필드 값 검사(지금 Goal 필드 규칙 재사용)·`add` 항목은 지금 `parseTask` 재사용·`update` 항목 키 검사(`id`·`title`·`spec`·`brief`·`touches`·`allowed`·`add_deps`)·`add_deps` 형식(`deps_format`)·id 중복(`task_duplicate`). 저장값이 필요한 검사는 store가 한다.
- `core/store/goal_update.go`: `UpdateGoal`·`UpdateGoalTx`가 patch를 받는다. 저장된 Goal·Task·edge를 읽어 patch와 합친 전체 정의를 만들고 지금의 단계에 넘긴다. `task_exists`·`task_unregistered`를 검사하고 오류 Path를 patch 위치로 바꾼다. 전체 JSON을 받던 입력 경로는 지운다.
- `core/store/design_goal.go`: §0의 카드→patch 변환으로 `designGoalUpdate`를 바꾼다.
- `core/engine/maestro_actions.go` `UpdateGoal`: 같은 Goal 검사를 `ParseGoalPatch`의 id로 한다(지금은 `ParseGoalSpec`이라 patch를 저장 전에 거부한다). 다른 Goal id면 지금처럼 거부한다.
- `core/engine/contract_maestro_test.go`·`core/engine/contracts_test.go`: `TestMaestro`에 시나리오 `MaestroUpdatesGoalPatch`를 더한다. Maestro가 needs_input Task에서 `update_goal`로 그 Task의 allowed·touches만 담은 patch를 보내면 저장되고(다른 Task·title·spec 그대로), 다른 Goal id의 patch는 도구 오류로 돌아오며 run은 계속되어 answer로 끝난다.
- `core/agent/maestro.go`: `update_goal` 설명을 "Apply a Goal patch {id, goal?, add?, update?}; continue the run on success or error."로 바꾼다. 인자 이름 `goal`은 그대로다.
- `roles/maestro/agent.md` 20행의 update_goal 문장을 patch 규칙으로 바꾼다: 바꿀 Task만 `update`에 id와 바꿀 필드로, 선행은 `add_deps`, 새 Task는 `add`; 적지 않은 것은 그대로; Task·dep 삭제와 done Task 변경은 불가. 다른 행은 고치지 않는다.
- `docs/core/design/10-cli.md` §10.4 앞 두 단락을 §0 규칙으로 다시 쓴다(셋째 단락의 goal-review 재계산은 유지하고 "파일의 goal-review touches·allowed 대신"을 patch 기준으로 고친다). `docs/core/design/07-agent.md` 70행 `goal` 객체 설명을 "`add_goal`은 Goal 객체, `update_goal`은 Goal patch"로. `docs/core/design/20-design-chat.md` 122행의 갱신 문장을 카드→patch 변환으로.
- `docs/core/OPERATOR-BRIEF.md` 11·42행: `goal update`는 patch로 바꿀 부분만 보낸다고 고치고 "저장된 그대로 넣는다" 지시를 지운다.
- `docs/core/TESTS.md` 195행 GoalUpdate 계약을 "갱신은 바꿀 부분만 담은 patch를 저장값과 합쳐 …"로 고친다.
- 테스트: `core/store/contract_goal_update_test.go`(§0 확인 1), `cmd/theora/tasks_contract_test.go`(확인 2). 다른 테스트의 갱신 입력 JSON은 §3.5 규칙 1(준비)로 patch로 바꾼다.
- 변경 허용 경로: `core/graph/goal_patch.go`, `core/store/goal_update.go`, `core/store/design_goal.go`, `core/engine/maestro_actions.go`, `core/engine/contract_maestro_test.go`, `core/engine/contracts_test.go`, `core/agent/maestro.go`, `roles/maestro/agent.md`, `core/store/contract_goal_update_test.go`, `cmd/theora/tasks_contract_test.go`, `docs/core/design/10-cli.md`, `docs/core/design/07-agent.md`, `docs/core/design/20-design-chat.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/store -run '^(TestGoalUpdate|TestGoalWriteTx)$' -count=1`, `go test ./cmd/theora -run '^TestGoalCommands$' -count=1`, `go test ./core/engine -run '^(TestDesignRegistration|TestDraftRegister|TestMaestro)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §10.3·§10.4(`10-cli.md` 59~91행), §4의 deps 규칙(`04-execution.md` 286~290행), §7.3 도구 표(`07-agent.md` 70행), §20 등록(`20-design-chat.md` 122행), §3.3·§3.5.
- deps: 없음.
- 크기: production 약 200줄(새 parser ~90, store 합치기 ~70, 설계 등록 변환은 지금 코드 대체).
- 엔진 자기 변경: 형식 전환은 parser·store·Maestro 검사·설명·계약이 한 번에 바뀌어야 하므로 한 Task다. 전환 구간: 역할 계약은 run 시작 때 파일에서 읽으므로(`core/agent/skills.go`) 착륙 뒤 교체 전까지 옛 바이너리의 Maestro가 새 계약을 읽고 patch를 보낼 수 있다. 옛 바이너리는 이를 검증 오류로 거부하고 아무것도 쓰지 않으며 run은 계속된다(update_goal은 비종료). 그 Maestro는 오류를 읽고 packet의 `Registered Goal JSON:` 전체 형식으로 다시 보내거나 escalate한다. 교체 때 취소된 Maestro run은 새 바이너리에서 새로 시작해 patch를 쓴다. 자식 엔진의 이 구간은 재빌드·교체 시간뿐이다. 감독 부모는 자식 교체 뒤에도 옛 바이너리로 남으므로(DESIGN §15.1), 부모가 엔진 실패 때 직접 돌리는 Maestro(`MaestroOnce`, `cmd/theora/parent.go`)는 부모가 재시작될 때까지 patch를 같은 방식으로 거부할 수 있다. 처리도 같다(오류를 읽고 전체 형식으로 다시 보내거나 escalate). 두 경우 모두 잘못된 쓰기가 없으므로 별도 호환 처리를 두지 않고, 이 Task는 `cmd/theora/parent*.go`를 바꾸지 않아 `status`의 "부모 … 코드 바뀜" 안내가 뜨지 않으므로, 착륙·자식 교체 뒤 안내와 무관하게 사용자가 `run` 부모를 새 바이너리로 재시작해 구간을 끝낸다(§3).

## 3. 착륙 뒤 운영자 확인

- §0 확인 5. 관찰은 `.theora/evidence/goal-patch/`에 남긴다.
- 착륙·자식 교체 뒤 `status`의 부모 안내 유무와 무관하게 사용자가 `run` 부모를 새 바이너리로 재시작한다(이 Task는 parent 파일을 바꾸지 않아 안내가 뜨지 않는다). 그 전까지 부모의 엔진 실패 Maestro는 옛 형식만 받는다.
