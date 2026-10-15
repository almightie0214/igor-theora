# Goal 실행 순서와 시작·종료 (goal-order)

## 현재 계약

[task-execution-parallel §§2~5](task-execution-parallel.md)가 계약 1의 정본이다. 지원 부모 냉기동의 잠금·백업·원자적 활성화 뒤에는 최초 **Goal 시작 요청 순서**, 같은 Goal 안 Task 등록순으로 실행 가능한 후보를 고른다. G5 시작 뒤 프로젝트 전체 시작을 해도 G5의 최초 순서를 유지한다. 재선택·새 Task 등록·수동 재기동은 최초 순서를 다시 매기지 않으며 active를 선점하지 않는다. 슬롯·touches·의존성은 그대로 지킨다. 숫자 우선순위나 Goal 의존 묶음·별도 큐는 없다.

일반 Goal 시작은 요청 시점 Task와 필요한 미완료 선행을 선택하고, Goal 종료는 해당 Task의 선택 해제·즉시 중단·정리를 요청한다. paused 작업은 같은 attempt로 잇는다. 공유 선행 종료가 후행을 자동 재시작시키지 않고 done은 되돌리지 않는다. Goal 종료는 미래 등록을 영구 차단하지 않는다. auto ON이면 그 Goal의 새 일반 Task만 선택하고, 미선택 선행이 남으면 대기한다. 비교는 기존 전용 어댑터의 시작/종료와 진행 중 arm 완료를 유지하며 일반 프로젝트 선택·자동시작에 포함하지 않는다.

## 계약 0 기록

이하 등록 seq 정렬과 `goals.stopped`의 새 attempt 차단은 구 부모 아래 계약 0을 유지하는 기록이며, 계약 1의 일반 Task 선택을 대체하지 않는다.

## 0. 결과

**요청 (사용자, 2026-10-14, 운영 세션).** G-146 register-review가 G-145 retro와 touches가 겹쳐 기다리는 것을 본 뒤에 나온 요청이다.
- "터치가 겹치면 goal이 먼저 들어온 순으로 움직이는게 좋을것 같기도 하고..."
- "혹은, goal 별로 시작/종료를 놓는것도 괜찮을것 같고. 혹은, 둘 다 대응하는게 좋겠다."

운영 세션은 두 방안을 제시했다. A는 시작 후보 정렬을 seq로 바꾸는 것이고, B는 앞 Goal의 끝나지 않은 Task와 겹치는 뒤 Goal Task를 막는 것이다. B는 goal-review의 touches가 Goal 전체 파일이어서 사실상 직렬화된다. 그래서 순서는 A로 하고, 사용자가 직접 거는 Goal별 시작·종료를 더한다.

**관측할 결과.**
- 같은 tick에 ready인 두 Task가 touches로 겹치면 seq가 작은 Task가 시작한다. 예: retro-run(T-374)이 끝난 tick에 retro-cards(T-375, 선행 1)와 review-turns(T-379, 선행 0)가 함께 ready이고 `design_chats.go`가 겹친다. 이때 T-375가 시작한다. 지금은 의존 수 정렬 때문에 T-379가 시작한다.
- Goal 보드의 Goal 헤더에 `종료`/`시작` 버튼이 있다. `종료`한 Goal은 새 attempt와 Goal review를 시작하지 않는다. 진행 중인 attempt는 끝까지 간다. 헤더와 그래프 lane에 `종료됨` 칩이 보인다. `시작`하면 다음 tick부터 다시 시작 후보가 된다.
- CLI `theora goal stop <goal>`과 `theora goal start <goal>`이 같은 일을 한다.

**확인 방법.**
1. 테스트: 4절의 완료 조건.
2. 착륙 뒤 운영 확인. (a) 열린 Goal 하나를 `종료`하고, 그 Goal의 ready Task가 다음 tick들에 시작하지 않는 것과 문구 `Goal 종료됨`을 본다. 다시 `시작`하면 시작한다. (b) touches가 겹치는 ready Task들이 seq 순으로 시작하는 것을 `theora status`와 로그의 `start` 순서로 본다. 그때 그런 경우가 없으면 "관측 없음"으로 적는다.

## 1. 부족한 것

1-1. **겹칠 때 순서가 등록 순서가 아니다.** `graph.Ready`는 의존 수 → Task id → Goal id로 정렬한다(`core/graph/ready.go:33-42`, [04-execution.md:37](../core/design/04-execution.md)). `Startable`은 이 순서로 greedy하게 고른다. 그래서 touches가 겹치면 선행이 적은 Task나 id가 알파벳순으로 앞인 Task가 이긴다. §17.47은 "Goal 사이에 우선순위를 주는 기능은 이 절에 없다 (필요하면 별도 설계)"라고 적는다([17-47-cross-goal-deps.md:10](../core/design/17-47-cross-goal-deps.md)). run-control은 "범위 안 시작 순서를 seq 순으로 바꾸는 것"을 하지 않는 것으로 두었다([run-control.md:289](run-control.md)).

1-2. **Goal 단위로 멈출 수 없다.** 실행 상태는 전역 한 행(`run_control`: running·until·draining·stopped)뿐이다([run-control.md §1](run-control.md)). `여기까지`는 등록 순서의 경계까지라서, 앞 Goal을 두고 뒤 Goal만 멈추거나 그 반대를 할 수 없다. 남은 방법은 `goal close`(되돌릴 수 없음)뿐이다.

## 2. 설계

### 2-1. 시작 후보 정렬 (`seq-order`)

- `graph.Ready`의 정렬 키를 **seq → 의존 수 → Task id → Goal id**로 바꾼다. seq가 같은 경우(fixture의 0 등)는 지금 순서 그대로다.
- `Startable`·`admit`·슬롯 계산은 바꾸지 않는다. 겹침이 없으면 지금처럼 슬롯만큼 함께 시작한다.
- 이어 가기(`continued`)는 run-control 2-3대로 새 attempt보다 앞에 둔다. 이 정렬은 새 attempt 사이의 순서다.
- 남는 빈틈: 앞 Goal의 다음 Task가 아직 pending인 tick에는 뒤 Goal Task가 겹치는 파일로 먼저 시작할 수 있다. 앞 Task가 끝나는 tick에 다음 Task가 함께 ready가 되는 보통의 경우는 seq 순으로 풀린다. 빈틈을 사용자가 막을 때는 2-2의 Goal 종료를 쓴다.
- 문서:
  - [04-execution.md:37](../core/design/04-execution.md)의 정렬 문장을 새 키로 바꾼다.
  - [17-47-cross-goal-deps.md:10](../core/design/17-47-cross-goal-deps.md)의 "정렬은 그대로" 뒤에 "goal-order 2-1이 seq를 첫 키로 바꿨다"를 한 줄 더한다.
  - [run-control.md:289](run-control.md)의 해당 항목을 지우고 "goal-order 2-1"을 가리킨다.

### 2-2. Goal별 시작·종료 (`goal-stop`)

1. **저장.** `goals`에 `stopped INTEGER NOT NULL DEFAULT 0`을 더한다.
   - 기존 DB에는 `addTaskAllowedColumn`과 같은 꼴로 열을 추가한다(`core/store/store.go`).
   - 새 Goal은 0(시작)이다. `goal update`는 이 값을 바꾸지 않는다.
   - `graph.Goal`에 `Stopped bool`을 더하고 `Goals()`·`Goal()`이 채운다.
   - 쓰기는 `SetGoalStopped(ctx, goal string, stopped bool) (bool, error)`이다. 바뀌었으면 true를 돌려준다.
   - 없는 Goal과 예약 Goal(`theora-` 접두)은 `ErrGoalUnknown`이다. done·closed Goal(모든 Task가 done이거나 닫힘)은 `ErrGoalFinished`다.

2. **엔진.**
   - `readControl`은 mode와 무관하게 매 tick `Goals()`에서 stopped Goal 집합을 읽어 `control.stopped`에 둔다.
   - `control.allows(r, continued)`는 `!continued && stopped[r.GoalID]`이면 false다.
     - 새 attempt와 Goal review 시작(`goal_review.go:89`가 `allows(r,false)`를 쓴다)이 막힌다.
     - 이어 가기는 전역 mode 규칙 그대로다. 종료는 "진행 중인 것은 끝까지"라서, 진행 중이거나 자식 교체로 끊긴 attempt는 끝까지 간다.
   - **`until` 범위는 둘로 나눠 쓴다.**
     - `scope`는 지금처럼 `UpTo` 전체다. 이어 가기(`allows(r,true)`)는 지금처럼 `scope[r]`로 판단한다. 그래서 stopped Goal의 끊긴 attempt도 범위 안이면 이어져 끝난다.
     - `live`는 `scope`에서 **stopped Goal의 running이 아닌 Task**를 뺀 것이다. 새 attempt(`allows(r,false)`)는 `live[r]`로 판단한다. 범위 완료 판정(비면 `draining` "until reached")도 `live`로 한다. stopped Goal의 running Task는 끝날 때까지 `live`에 남는다.
     - stopped Goal Task를 선행으로 기다리는 범위 안 Task는 범위에 남고 시작하지 못한다. 사용자가 고른 상태이며, 화면의 `선행 G-n` 칩(goal-waits-view)과 `종료됨` 칩으로 보인다.
   - `controlPlan`의 입력에 stopped 집합을 더한다(순수 판정 유지). `control`은 `scope`와 `live`를 함께 갖는다.
   - stopped Goal의 Task는 시작 후보가 아니므로 touches 점유도 하지 않는다. 다른 Goal이 그 파일로 시작할 수 있다.
   - Maestro·curator·brief·설계 발행·완료 수집·병합은 이 값과 무관하다.

3. **CLI (`cmd/theora`).**
   - `theora goal stop <goal>`과 `theora goal start <goal>`을 둔다.
   - 출력은 `G-<seq> <goal> stopped|started` 한 줄이고, 이미 그 상태여도 같은 줄에 exit 0이다.
   - `ErrGoalUnknown`·`ErrGoalFinished`는 stderr에 사유를 쓰고 exit 2다.
   - [10-cli.md](../core/design/10-cli.md)의 명령 목록에 두 줄을 더한다.

4. **콘솔.**
   - snapshot `goals[]` 행에 `stopped`(bool)를 더한다.
   - `consoleRunControl`의 `control.scope`는 엔진의 `live`와 같은 정의다. 이 계산과 `UpTo`에는 **표시 변환 전 저장 status**를 쓴다. `consoleRunStage`는 Goal review 중인 ready Task를 화면용으로 `running`으로 바꾸는데(`console_snapshot.go:362`), 지금 `consoleRunControl`은 그 표시 행으로 Task를 다시 만든다(`:118`). 그래서 `consoleTasks`가 저장 상태의 `[]graph.Task`를 함께 돌려주고, `consoleRunControl`은 그것을 쓴다. `UpTo` 결과에서 stopped Goal의 running이 아닌 Task를 뺀다. 그래야 보드의 범위 띠와 `멈춤` 문구가 엔진과 같다. 순수 함수 `graph.LiveScope(scope []TaskRef, tasks []Task, stopped map[string]bool) []TaskRef`(`core/graph/upto.go`)를 엔진과 콘솔이 같이 쓴다.
   - 쓰기 `POST /run/goal` `{"goal":"…","action":"stop|start"}`를 둔다. 응답은 `{goal, stopped}`다. 없는 Goal은 404, 끝난 Goal은 409, 그 밖의 본문 오류는 400이다.
     - 엔진을 깨우는 방식은 `POST /run/control`과 같다.
     - 엔진이 꺼져 있어도 값만 쓴다. 엔진을 띄우지 않는다.
     - 경로 allowlist(`console_write.go:56`)에 `/run/goal`을 더한다(17.11-5 경로 표에 한 줄 더함). Host·Origin 검사는 다른 쓰기와 같다. `Sec-Fetch-Site` 검사(`console_write.go:94`, 지금은 설계·설정 경로만)의 대상에 `/run/goal`을 명시적으로 더한다.
   - Goal 헤더(`views.js` `goalGroup`): 열린 Goal에 버튼을 둔다.
     - 시작 상태면 `종료`다. title은 "이 Goal의 새 Task를 시작하지 않습니다. 진행 중인 attempt는 끝까지 갑니다."이다.
     - 종료 상태면 `시작`(accent)과 칩 `종료됨`이다.
     - 버튼은 접기 버튼 밖에 둔다. 누르는 것이 접기를 바꾸지 않는다.
     - 요청 중에는 run-control의 pending처럼 disabled 문구 `종료 중…`/`시작 중…`이다.
   - 그래프 lane 이름 뒤에도 `종료됨` 칩을 둔다.
   - `taskHint`: stopped Goal의 pending·ready Task는 `Goal 종료됨 · Goal을 시작하면 진행`이다. running Task의 문구는 지금 규칙 그대로다.
   - [17-11-console.md](../core/design/17-11-console.md)의 snapshot 계약(163행)과 경로 표에 `stopped`와 `POST /run/goal`을 적는다.

## 3. 하지 않는 것

- 방안 B(앞 Goal의 끝나지 않은 Task와 겹치면 뒤 Goal을 막는 예약). 직렬화가 커서 하지 않는다.
- Goal 순서 바꾸기(드래그, 우선순위 숫자). 순서는 등록 순서 하나다.
- Goal 종료 때 진행 중 attempt를 끊는 것. 끊는 것은 전역 긴급종료다.
- Telegram·Maestro의 Goal 시작·종료, `theora status`의 표시 변경.

## 4. Task

1. **`seq-order` — 시작 후보를 등록 순서로 정렬한다** — 2-1. 완료 조건:
   - `TestReadyOrdersBySeq` (`core/graph`):
     - (a) 다른 Goal의 ready Task 둘(seq 379·선행 0, seq 375·선행 1) → `Ready` 결과에서 375가 앞이다.
     - (b) 둘의 touches가 겹치면 `Startable(Ready(…), nil, nil)`이 375만 고른다.
     - (c) seq가 같으면 지금 순서(의존 수 → Task id → Goal id)다.
   - 기존 `TestReadyOrderIsDeterministic`·`TestReadyWaitsForOtherGoal`은 seq 0이라 고치지 않고 통과한다.
   - 문서 세 곳(2-1).
   - 변경 허용 경로: `core/graph/ready.go`, 새 `core/graph/seq_order_test.go`, `docs/core/design/04-execution.md`(37행만), `docs/core/design/17-47-cross-goal-deps.md`(10행 한 줄만), `docs/design/run-control.md`(289행 항목만). touches: 같다.

2. **`goal-stop` — Goal별 시작·종료를 저장하고 엔진·CLI·콘솔이 따른다** — 2-2. 선행: `seq-order`(`core/graph` 정렬 위에서 엔진 테스트를 쓴다). 완료 조건:
   - `TestGoalStopped` (`core/store`):
     - 기존 DB에 열이 추가되고 기존 Goal은 false다.
     - `SetGoalStopped` true → `Goals()`의 `Stopped`가 true이고 반환이 true다. 같은 값을 다시 쓰면 false다.
     - 없는 Goal·`theora-` Goal은 `ErrGoalUnknown`, 모든 Task가 done인 Goal은 `ErrGoalFinished`다.
     - `goal update`가 값을 바꾸지 않는다.
   - `TestControlPlanStoppedGoals` (`core/engine`, 순수):
     - running mode에서 stopped Goal Task의 `allows(r,false)`는 false, `allows(r,true)`는 true다.
     - until에서 stopped Goal의 ready Task는 `allows(r,false)`가 false다. 같은 Goal의 running Task(이어 가기)는 범위 안이면 `allows(r,true)`가 true다.
     - stopped Goal의 running이 아닌 Task만 남은 범위에서 결과는 `busy`에 따라 나뉜다. busy가 비면(active·continued·부수 run 없음) 같은 호출에서 `stopped`이고 reason은 `drained`다. 남은 실행이 있으면 `draining`이고 reason은 `until reached`다.
     - stopped Goal의 running Task가 남아 있으면 `until`에 머문다.
     - 다른 Goal은 영향이 없다.
   - `TestStoppedGoalDoesNotStart` (`core/engine` fixture):
     - Goal A stopped, Goal B 시작, 둘의 ready Task가 touches로 겹침 → B Task가 시작하고 A Task는 ready로 남는다.
     - A를 시작으로 바꾸고 B Task가 끝난 뒤 → A Task가 시작한다.
     - A의 마지막 Task가 done이 되고 goal-review만 남았을 때 A stopped → Goal review run이 시작하지 않는다.
     - A의 진행 중 attempt는 A를 stopped로 바꿔도 끝까지 간다(같은 run이 이어져 병합).
     - until 범위 안에서 A stopped, A의 attempt가 자식 교체(fixture의 엔진 재생성)로 끊김, 범위 안 B가 A의 그 Task를 선행으로 기다림 → 새 엔진이 A의 같은 attempt를 이어 병합하고, 그 뒤 B가 시작한다.
   - `TestGoalStopCLI` (`cmd/theora`): stop·start 출력 한 줄과 exit 0, 반복도 exit 0, 없는 Goal·끝난 Goal은 exit 2.
   - `TestConsoleGoalStop` (`cmd/theora`):
     - `POST /run/goal` stop → snapshot `goals[].stopped` true. start → false.
     - 404·409·400 경우.
     - 외부 Host는 403이다. 정상 Host·Origin에 `Sec-Fetch-Site: cross-site`만 준 요청도 403이고 저장값이 바뀌지 않는다.
     - until에서 stopped Goal A의 ready Task는 snapshot `control.scope`에 없고, 시작 상태 B의 Task는 있다.
     - 다른 Goal B 때문에 until이 유지되는 동안, stopped Goal A의 goal-review가 Goal review run 중이다(저장 ready, 화면 running). 이 goal-review는 snapshot `control.scope`에 없다.
   - 화면 텍스트 단언 (`console_board_views_test.go`. 콘솔 테스트는 JS를 실행하지 않는다):
     - `goalGroup`에 `g.stopped`·`종료됨`·`'/run/goal'` 또는 그 action 이름이 있다. 버튼은 `data-goal-group` 버튼 밖에 있다.
     - `taskHint`에 `Goal 종료됨`이 있다.
     - `boardGraph` lane 부분에 `종료됨`이 있다.
     - `console.js`의 클릭 처리에 `/run/goal` POST가 있다.
   - 문서: 10-cli.md 두 줄, 17-11-console.md의 snapshot 계약·경로 표, run-control.md 2-3 표 아래에 "Goal 종료(goal-order 2-2)는 그 Goal의 새 attempt·Goal review만 막는다" 한 줄.
   - 변경 허용 경로:
     - store: `core/store/schema.sql`, `docs/core/design/05-storage.md`(schema 블록의 goals 정의와 기존 DB 열 추가 예외 문장만. `TestSchemaMatchesDesign`이 대조한다), `core/store/store.go`, `core/store/tasks.go`(Goals 읽기), `core/store/seq.go`(Goal 읽기), 새 `core/store/goal_stop.go`와 `goal_stop_test.go`, `core/graph/model.go`.
     - engine: `core/engine/run_control.go`와 `run_control_test.go`, `core/graph/upto.go`와 `upto_test.go`(공유 범위 함수 `LiveScope`), 새 `core/engine/goal_stop_test.go`, 필요하면 `core/engine/fixture_test.go`의 fixture 보조만.
     - cmd: `cmd/theora/main.go`, `cmd/theora/tasks.go`, 새 `cmd/theora/goal_stop.go`와 `goal_stop_test.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, `cmd/theora/console_api.go`, `cmd/theora/console_board_views_test.go`.
     - console: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`.
     - docs: `docs/core/design/10-cli.md`, `docs/core/design/17-11-console.md`, `docs/design/run-control.md`(2-3 아래 한 줄만).
     - 줄 상한은 엔진 자동 grant에 맡긴다(`theora.budget.json`은 고치지 않는다).
   - touches: 변경 허용 경로에서 새 테스트 파일을 뺀 것.

Task가 둘이라 등록 때 goal-review가 붙는다. 열린 Goal `retro`(G-145)·`register-review`(G-146)·`goal-waits-view`(G-148)와 `core/graph/ready.go`·`run_control`·콘솔 파일이 겹친다. 기능 의존은 없다. 같은 파일은 touches 직렬화와 충돌 round가 처리하며, 이 Goal이 착륙하면 그 직렬화 순서도 seq 순이 된다.
