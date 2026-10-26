# 대화에서 등록한 Goal을 바로 시작한다 (chat-register-start)

대화(콘솔·텔레그램)에서 Goal을 등록하면 자동시작 스위치와 상관없이, 그 등록으로 새로 생긴 Task와 그 Task에 필요한 미완료 선행 Task가 바로 실행 대상이 된다.

## 0. 결과

**처음 요청.** "대화에서 등록한 goal은 등록되자마자 바로 시작 상태로 바꼈으면 좋겠어. 대기 말고."

**사용자 결정.**
- 이 요청은 화면 다듬기와 나눠 이 Goal 하나로 다룬다.
- 새 Goal이 다른 Goal의 미완료 Task에 기대면 그 선행 Task도 함께 시작한다. 범위는 Task 행의 '시작' 버튼과 같다.
- 이미 있는 Goal을 같은 id로 고쳐 등록하면 새로 더한 Task만 시작하고, 기존 Task의 선택은 그대로 둔다. 다만 새 Task에 필요한 미완료 선행 Task는 위 결정대로 함께 시작한다.
- CLI `theora goal add` 같은 다른 등록 방법은 지금처럼 자동시작 스위치를 따른다.

**결과(관찰 가능한 상태).**
- 실행 계약 1인 프로젝트에서 설계 대화가 등록에 성공하면, 같은 writer transaction 안에서 Task 시작과 같은 쓰기 한 번으로 다음을 함께 저장한다.
  - 그 등록으로 새로 생긴 일반 Task(새 Goal이면 자동 goal-review 포함)와 그 Task들의 미완료 선행 closure가 `execution_selected=1`이 된다.
  - 명령 세대가 한 번 오른다.
  - 이번에 처음 선택된 Goal 전체가 Goal seq 순으로 최초 요청 순서를 받는다. 이미 저장된 최초 순서는 그대로다.
- 자동시작이 ON이든 OFF든 위 선택·세대·순서는 같다. 그래서 보드의 그 Task들은 `시작 대기`가 아니라 실행 중이나 실행 대기(선행·슬롯 대기)로 보인다.
- 시작했을 때 등록 성공 안내는 `Goal <id>를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects).`이다.
- 바뀌지 않는 것: CLI 등록, 자동시작 ON/OFF의 기존 의미(CLI 등록의 새 Task 선택 포함), 냉기동의 선택 초기화.

**검사.**
- 착륙 전(구현 Task, gate의 `go test ./...`): `core/store`의 `TestDesignRegistrationStart`가 확인하는 것은 다음과 같다.
  - 두 대화 등록 경로(`RegisterReadyDesign`, `BeginDesignReviewRegistration`)가 새 Task·goal-review·교차 Goal 미완료 선행을 선택하고 세대를 한 번 올린다.
  - 미요청 교차 Goal 선행이 있을 때 자동시작 ON과 OFF의 선택·Task 세대·최초 요청 순서가 같고, 선행 Goal이 새 Goal보다 앞 순서를 받는다.
  - 같은 id로 고쳐 등록하면 새 Task와 그 선행만 선택한다.
  - CLI 경로 `AddGoal`은 OFF에서 선택하지 않고 ON에서 기존처럼 새 Task만 선택한다.
  - 계약 0인 DB와 거부·rollback된 등록은 선택·세대를 바꾸지 않는다.
  - 등록 전 세대로 보낸 실행 요청은 stale로 거부된다.
- 착륙 뒤 관찰
  - 담당·환경: 사용자(운영자)가 새 바이너리로 교체한 실제 콘솔·엔진에서, 자동시작 OFF 상태로 한다.
  - 절차: 대화에서 작은 Goal 하나를 등록한다.
  - 확인할 결과: 보드의 그 Goal 행이 `시작 대기`가 아니고, `theora status`의 해당 Task STATUS 칸에 `selected`가 보인다.
  - 증거: 그 출력 원문을 `.theora/evidence/chat-register-start/status-after.txt`에 남긴다.

## 1. 빈틈

1. 등록 때 실행 선택을 정하는 것은 자동시작 스위치 하나뿐이다.
   - `insertTask`가 `selectRegisteredTask`를 부르고(`core/store/tasks.go:86`), 이 함수는 `execution_contract=1 AND auto_start=1`일 때만 선택한다(`core/store/execution.go:144-164`).
   - 그런데 냉기동은 선택과 auto_start를 비운다(`core/store/execution_schema.go:114-121`). 앱 실행도 플래그 없는 냉기동이다(`docs/core/design/10-cli.md:17`).
   - 그래서 대화에서 등록한 Task는 대부분 `시작 대기`로 남는다(`cmd/theora/console/views.js.d/16-board.js:72`).
2. 자동시작 ON에서도 선행·기존 Task로는 선택을 넓히지 않는다(`core/store/execution.go:143` 주석, `docs/core/design/04-execution.md:399`). 그래서 다른 Goal의 미완료 선행에 기댄 새 Goal은, 그 선행이 선택되지 않으면 `선행 대기`에 멈춘다.
3. 대화 등록의 두 경로에 선택 단계가 없다.
   - 리뷰 턴 등록 `BeginDesignReviewRegistration`(`core/store/design_reviews.go:97-139`)과 콘솔 직접 등록 `RegisterReadyDesign`(`core/store/design_ready.go:71-109`)은 같은 `registerDesignDraft`(`core/store/design_reviews.go:196-220`)로 Goal을 쓴다.
   - `registerDesignDraft`는 `writeDesignGoal`(`core/store/design_goal.go:17-35`)로 `AddGoalTx` 추가나 `UpdateGoalTx` 갱신만 하고 실행 선택은 하지 않는다.
4. 등록 성공 안내가 시작 여부를 알리지 않는다.
   - 리뷰 턴 경로(`core/engine/design_review.go:417`)와 콘솔 경로(`core/store/design_ready.go:105`)는 `Goal %s를 등록했습니다. [Goal 확인](/projects).`만 쓴다.
   - 번역은 `core/lang/{en,ja,zh-Hans,zh-Hant}/talk.json:30`에 있다.
5. 현행 문서가 등록 때의 선택을 자동시작으로만 설명한다.
   - DESIGN §4.10(`docs/core/design/04-execution.md:399`)과 §20.6(`docs/core/design/20-design-chat.md:177,185`)이 그렇다.
   - `docs/core/TESTS.md:238`의 DesignDrafts는 안내 문구를 옛 문구로 고정한다.
   - 대화 등록의 시작을 검사하는 계약이 없다.
6. 자동시작의 선택은 Task를 하나씩 넣는 자리에서 이루어지므로, 대화 등록 쪽에서 closure 쓰기를 뒤에 더하면 최초 요청 순서가 둘로 갈린다.
   - `selectRegisteredTask`는 Task 하나마다 그 Task만으로 `executionOrder`를 부른다(`core/store/execution.go:157-162`).
   - `executionOrder`는 `first_request_order=0`인 Goal에만 순서를 주고 기존 순서를 덮지 않는다(`core/store/execution.go:245,271`).
   - 그래서 ON일 때 새 Goal이 먼저 순서를 받는다. 뒤의 closure 쓰기에서 선행 Goal이 그다음 순서를 받게 되어, OFF와 Task 시작(closure 전체를 Goal seq 순으로 한 번에 처리)과 결과가 달라진다.
   - 삽입 경로: `AddGoalTx`(`core/store/tasks.go:33-63`)와 `UpdateGoalTx`→`writeGoalUpdate`(`core/store/goal_update.go:35-78,260-266`)가 모두 `insertTask`를 부른다.

**재사용할 기존 동작(관찰).**
- `graph.ExecutionScope(tasks, edges, "task", "<goal>/<task>", true)`는 대상과 끝나지 않은 선행 closure를 돌려주고, done과 `closed: ` blocked는 뺀다(`core/graph/execution.go:12-54`).
- `executionSnapshot`은 비교 Task와 예약 Goal(`theora-*`)을 뺀다(`core/store/execution.go:209-238`).
- `lockExecutionRequest`는 계약 1·세대 일치·int64 한계를 검사한다(`core/store/execution.go:190-207`).
- `writeExecutionSelection`은 선택, Task 세대, 최초 요청 순서(`executionOrder`로 Goal seq 순), `run_control.command_generation`을 함께 쓴다(`core/store/execution.go:94-111,240-276`). Task 행 '시작'(`scope:task`·`action:start`)이 쓰는 경로와 같다(`docs/core/design/04-execution.md:380-385`).

## 2. 흐름과 소유

1. **소유 위치.** 대화 등록의 실행 선택은 `core/store`의 `registerDesignDraft`가 혼자 맡는다. Goal을 쓰는 같은 transaction 안에서 하고, 두 대화 등록 경로가 이 함수 하나를 쓰므로 한 자리만 고친다.
2. **삽입 단계는 선택하지 않는다(빈틈 6의 원인 수정).**
   - 자동시작 선택을 Task 삽입과 함께 할지는 호출자가 정한다.
   - `insertTask`는 `selectRegisteredTask`를 부를지 정하는 인자를 받는다.
   - 비공개 `addGoalTx(…, autoSelect bool)`와 `updateGoalTx(…, autoSelect bool)`(→`writeGoalUpdate`→`insertTask`)가 그 값을 넘긴다.
   - 공개 `AddGoalTx`·`UpdateGoalTx`·`AddGoal`·`UpdateGoal`은 `true`로 부르므로 CLI·retro·수정 Goal·비교 등록의 자동시작 의미가 그대로다.
   - `writeDesignGoal`만 `false`로 부른다. 그래서 대화 등록에서는 auto_start와 상관없이 삽입 단계가 선택·세대·최초 순서를 쓰지 않는다.
3. **기존 Task 읽기.** `writeDesignGoal` 전에 카드 id Goal의 기존 Task id 집합을 읽는다. 새 Goal이면 빈 집합이다.
4. **시작 단계.** 쓰기가 끝나면 새 함수 `startDesignTasks(ctx, tx, goal, before)`를 부른다.
   - `run_control`의 계약·세대를 읽는다. 계약이 1이 아니거나 Goal id가 `theora-`로 시작하면 아무것도 쓰지 않고 `false`를 돌려준다. 등록은 그대로 성공한다.
   - `executionSnapshot`에서 이 Goal의 Task 가운데 `before`에 없는 것을 새 Task로 정한다. 비교 Task는 snapshot에 없으므로 빠진다. 새 Task가 없으면 아무것도 쓰지 않고 `false`다.
   - 새 Task마다 `graph.ExecutionScope(..., "task", goal+"/"+id, true)`를 구해 합친다. 결과는 새 Task와 그 미완료 선행이며, 다른 Goal의 선행과 선행인 기존 Task도 들어간다.
   - `lockExecutionRequest(ctx, tx, 현재 세대)`로 한계를 검사한다. 그다음 합친 refs 전체로 `writeExecutionSelection(ctx, tx, ExecutionRequest{Scope:"task", Action:"start"}, refs, 세대+1)`를 한 번 부르고 `true`를 돌려준다.
   - 이 한 번의 쓰기가 이번에 처음 선택되는 Goal 전체에 Goal seq 순으로 최초 요청 순서를 준다. 이미 순서가 있는 Goal은 그대로 둔다(`core/store/execution.go:245,271`).
   - `ErrExecutionSequenceFull` 같은 오류가 나면 transaction 전체가 되돌아가 등록도 실패한다. 사유는 기존 실패 안내 경로에 남는다(`core/engine/design_review.go:413`).
5. **안내.** `registerDesignDraft`는 `(started bool, err error)`를 돌려준다.
   - `BeginDesignReviewRegistration`의 반환도 `(started bool, err error)`로 바꾼다. 엔진(`core/engine/design_review.go:401`)은 `started`가 true면 성공 안내를 `Goal %s를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects).`로 쓴다.
   - `RegisterReadyDesign`은 같은 transaction에서 같은 규칙으로 PASS 턴 notice를 쓰고, 외부 서명은 그대로다.
   - `started`가 false면 기존 안내를 쓴다.
   - 새 문구의 번역을 `core/lang/{en,ja,zh-Hans,zh-Hant}/talk.json`에 더한다. en은 `Registered Goal %s and started it. [View Goal](/projects).`이다.
6. **동시성.** 등록은 writer transaction이므로 실행 명령과 순서대로 처리된다. 등록이 세대를 한 번 올리므로, 등록 전 세대로 보낸 콘솔 실행 요청은 기존 규칙대로 `ErrExecutionGeneration`을 받고 최신 행을 다시 읽는다(§4.10).
7. **admission.** 리뷰 턴 등록은 엔진 안에서 돌고, 콘솔 직접 등록은 commit 뒤 엔진을 깨운다(§20.6). admission은 다음 tick에 기존 규칙(§4.5)을 따른다.

## 3. 문서 갱신

- DESIGN §4.10(`docs/core/design/04-execution.md`의 자동시작 문단): 그 자리에서 다음 규칙으로 고쳐 쓴다.
  - 자동시작 선택은 공개 Goal 추가·갱신 경로의 Task 삽입에만 적용한다.
  - 대화 등록은 삽입 단계 선택 없이, 새 일반 Task와 그 미완료 선행 closure를 Task 시작과 같은 쓰기 한 번으로 선택한다. 이때 세대를 한 번 올리고 처음 선택된 Goal에 Goal seq 순으로 순서를 준다.
  - 등록이 선택을 넓히지 않는다는 문장은 CLI·자동시작 등록으로 한정한다.
- DESIGN §20.6(`docs/core/design/20-design-chat.md`의 등록 문단 둘): Goal 쓰기와 같은 transaction의 시작 단계와 시작 안내 문구를 반영한다.
- `docs/core/TESTS.md` `## core/store`: `DesignRegistrationStart` 계약을 더하고, `DesignDrafts`의 안내 문구를 시작 여부에 따른 문구로 고친다.

## 4. 제외

1. 냉기동(엔진 수동 켜기·앱 실행)이 선택·자동시작을 비우는 규칙(§15.1)은 바꾸지 않는다. 등록 뒤 엔진을 껐다 켜면 그 선택도 지워진다.
2. 자동시작 스위치의 의미, 기본 OFF, 프로젝트 전체 일시정지의 auto OFF는 바꾸지 않는다. CLI 자동시작 등록이 Task 단위로 최초 순서를 주는 기존 동작도 그대로 둔다.
3. CLI `theora goal add`·`goal update`, retro·`replace-…` 수정 Goal 등록, 비교 Goal 등록은 지금처럼 동작한다.
4. 같은 id로 고쳐 등록할 때 기존 Task와 기존 goal-review의 선택은 넓히지 않는다. 새 Task의 선행일 때만 예외다. 그래서 기존 goal-review가 꺼져 있던 Goal은 그대로 꺼져 있다.
5. 재시작 뒤 등록 확인 안내 `Goal <id> 등록을 재시작 뒤 확인했습니다.`는 바꾸지 않는다.
6. 콘솔 화면은 바꾸지 않는다. 보드는 저장된 선택을 기존 표시로 보인다.

## 5. Task

1. **`register-start` — 대화 등록의 새 Task를 바로 시작한다** (~300) — 읽을 곳: 이 설계 §0~§4, DESIGN §3(예산·§3.2 금지어·§3.3·§3.5), §4.10, §20.6. Gaps: 1, 2, 3, 4, 5, 6. Completion-condition tests: `core/store`의 새 `TestDesignRegistrationStart`. 표마다 `execution_selected`, Task `command_generation`, `run_control.command_generation`, `goals.first_request_order`, notice·반환값을 DB에서 직접 읽어 확인한다.
   - (a) 계약 1·auto_start=0에서 `RegisterReadyDesign`으로 새 Goal을 등록하면:
     - 모든 새 Task와 goal-review가 선택된다.
     - 세대가 정확히 1 오른다.
     - 최초 요청 순서가 생긴다.
     - PASS 턴 notice가 시작 문구다.
   - (b) 같은 조건에서 리뷰 턴 경로 `BeginDesignReviewRegistration`이 `started=true`를 돌려주고 같은 선택을 쓴다.
   - (c) 새 Task가 다른 Goal의 미선택 미완료 Task에 기대면, 그 선행은 선택되고 그 Goal의 무관한 Task와 done 선행은 바뀌지 않는다.
   - (d) 미요청(`first_request_order=0`)이고 seq가 더 앞선 Goal A의 미완료 Task에 기대는 새 Goal B를, auto_start=0과 auto_start=1에서 각각 같은 초기 DB로 등록한다. 두 경우 모두:
     - 선택 집합, 모든 대상 Task의 `command_generation`(=등록 전 세대+1), `run_control.command_generation`(정확히 +1)이 같다.
     - A의 최초 요청 순서가 B보다 작다.
   - (e) 같은 id로 고쳐 등록하며 Task 하나를 더하면 새 Task만 선택된다. 선행이 아닌 기존 미선택 Task와 기존 goal-review는 미선택으로 남는다.
   - (f) 새 Task 없이 필드만 바꾼 갱신은 선택·세대를 바꾸지 않고 기존 안내를 쓴다.
   - (g) CLI 경로 `s.AddGoal`은 auto_start=0에서 선택하지 않는다. auto_start=1에서는 기존처럼 새 Task만 선택하고 다른 Goal 선행은 선택하지 않는다.
   - (h) 계약 0 DB에서는 등록은 성공하지만 선택·세대가 그대로이고, `started=false`와 기존 안내다.
   - (i) 거부된 등록(`ErrDesignDraftChanged` 또는 갱신 거부)은 Goal·선택·세대를 바꾸지 않는다.
   - (j) 등록 전 세대로 보낸 `SelectExecution`은 `ErrExecutionGeneration`으로 거부된다.

   Allowed paths: core/store/design_reviews.go, core/store/design_ready.go, core/store/design_goal.go, core/store/execution.go, core/store/tasks.go, core/store/goal_update.go, core/store/contract_design_start_test.go, core/store/contract_design_drafts_test.go, core/engine/design_review.go, core/engine/draft_register_test.go, core/lang/en/talk.json, core/lang/ja/talk.json, core/lang/zh-Hans/talk.json, core/lang/zh-Hant/talk.json, docs/core/design/04-execution.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md.

   touches: core/store/design_reviews.go, core/store/design_ready.go, core/store/design_goal.go, core/store/execution.go, core/store/tasks.go, core/store/goal_update.go, core/engine/design_review.go, core/lang/en/talk.json, core/lang/ja/talk.json, core/lang/zh-Hans/talk.json, core/lang/zh-Hant/talk.json, docs/core/design/04-execution.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md.

   deps: 없음.

   brief — why: 냉기동마다 자동시작이 꺼져서, 대화에서 등록한 Goal이 늘 `시작 대기`에 머문다. what: 대화 등록이 성공하면 같은 transaction에서 쓰기 한 번으로 새 Task와 그 미완료 선행을 선택하고, 세대를 한 번 올리고, Goal seq 순으로 최초 순서를 준 뒤 시작했다고 알린다. 자동시작 ON/OFF와 결과가 같다. how: 대화 등록 삽입에서 자동시작 선택을 끈다. 그리고 `registerDesignDraft`에서 기존 `executionSnapshot`·`graph.ExecutionScope`·`lockExecutionRequest`·`writeExecutionSelection`을 재사용한다.
