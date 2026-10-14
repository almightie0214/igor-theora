# Goal 헤더와 그래프에 Goal 간 선행과 파일 겹침 대기를 보인다 (goal-waits-view)

콘솔의 Goal 헤더가 그 Goal이 어느 Goal을 기다리는지(선행 Task, 같은 파일)를 보여 준다. Task 그래프와 대기 문구는 직접 선행만 그리고, 파일 겹침으로 기다리는 관계도 그린다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14, 운영 세션).**
- "지금 골간 선후관계는 표시를 못하나?" → "응. 헤더에 써주면 좋겠어."
- "375의 선행이 374이고, 376의 선행이 375인 경우, 376에 374까지 선행으로 뜨는건 좀 별로같아."
- "g146이 g145를 선행으로 두고있는것 같은데, 그래프에서는 안보이네."

**관측할 결과.**
- Goal 보드의 Goal 헤더 줄과 그래프의 Goal lane 이름 옆에 `선행 G-n` 칩이 보인다. 이 칩은 이 Goal의 Task가 아직 끝나지 않은 다른 Goal의 Task를 직접 기다릴 때 나온다. 같은 자리에 `파일 대기 G-n` 칩도 보인다. 이 칩은 이 Goal의 ready Task가 다른 Goal의 running Task와 touches가 겹쳐 시작하지 못할 때 나온다.
- pending Task의 `대기:` 문구와 그래프 화살표에는 직접 선행만 나온다. T-376(retro-console)은 `대기: T-375`만 보이고 T-374는 보이지 않는다.
- ready인데 touches 겹침으로 시작하지 못한 Task의 문구는 `파일 대기: G-145 T-374`이다. 그래프에는 막는 Task에서 기다리는 Task로 의존 화살표와 구별되는 점선이 그려진다.

**확인 방법.**
1. 테스트: 4절의 완료 조건 테스트.
2. 착륙 뒤 운영 확인 (브라우저): Goal 보드와 그래프에서 위 세 가지를 본다. 그때 열린 Goal에 cross-goal 선행이나 touches 겹침이 없으면 확인 결과를 "관계 없음"으로 적는다.

## 1. 부족한 것

1-1. **Goal 단위 관계가 없다.** snapshot의 `goals[]` 행에는 선행 필드가 없다(`cmd/theora/console_snapshot.go`, [17-11-console.md:163](../core/design/17-11-console.md)). Goal 헤더(`views.js` `goalGroup`)와 lane 이름(`boardGraph`)은 Goal 번호·제목·상태·진행만 그린다. Goal 사이 관계는 그래프에서 점선(`graph-edge cross`)을 따라가야만 보인다.

1-2. **이어진 선행이 직접 선행처럼 보인다.** `consoleTaskRow`는 저장된 edge를 모두 `before`로 내보내고, 그중 미완료인 것을 `deps`로 내보낸다. 등록 파일이 이어진 선행까지 deps에 적거나 goal-review edge를 엔진이 자동으로 더하면, 그 edge가 화면에 그대로 나온다. 관측(2026-10-14 snapshot): `retro/retro-console`은 `before [retro-cards, retro-metrics, retro-run]`, `deps [retro-cards, retro-run]`이다. retro-run은 retro-cards를 거쳐 이미 닿는다.

1-3. **touches 겹침 대기가 보이지 않는다.** 스케줄러는 ready Task가 running Task와 touches가 겹치면 시작하지 않는다(`core/engine/scheduler.go` `admit` → `graph.Startable`, `limits.shared_paths` 제외). 화면에서는 그런 ready Task도 `다음 선택 예정`으로만 보인다. 관측: `register-review/review-turns`(T-379, ready)는 `retro/retro-run`(T-374, running)과 `core/store/schema.sql`·`runs_rebuild.go`·`design_chats.go`·`docs/core/design/05-storage.md`가 겹쳐 기다린다. 두 Goal 사이에 Task edge는 없다([register-review.md:222](register-review.md)가 "기능 의존은 없다"고 적는다). 사용자가 "G-146이 G-145를 선행으로 둔다"고 본 것은 이 대기다.

## 2. 설계

2-1. **직접 선행만 보이는 `links`.** `consoleTasks`가 만든 전체 Task 행(모든 Goal, done 포함)의 `before`로 각 행의 `links`를 계산한다. `links`는 `before`에서, 다른 `before` 항목에서 `before` 관계를 거꾸로 따라가 닿을 수 있는 항목을 뺀 것이다(이행 축소). 순서는 `before` 순서를 따른다. 손상 그래프 규칙: 어떤 행의 `before`를 거꾸로 따라 닿는 행(자기 포함) 중 하나라도 cycle 구성원이면(`consoleCycleRows`와 같은 판정) 그 행은 축소하지 않고 `links = before`다. 예: `b.before=[c]`, `c.before=[b]`, `x.before=[b,c]`이면 x의 `links`는 `[b,c]`다(축소하면 둘 다 사라진다). `deps`는 `links` 중 done이 아닌 것으로 바꾼다. `before`·`after`는 그대로 둔다. `before`·`after`는 run-control scope 계산(`consoleRunControl` → `graph.UpTo`)과 Task 탭이 쓰므로 바꾸지 않는다. 엔진의 대기 판정(`graph.Ready`)도 바꾸지 않는다. 이 축소는 표시에만 쓴다.

2-2. **touches 대기 `waits`는 엔진이 기록한다.** 콘솔이 시작 판정을 다시 계산하지 않는다. 엔진의 active/suspended 구분(`e.active`·`e.continued`)과 greedy 선택 순서는 엔진 메모리에만 있다. 그래서 엔진이 실제 선택 과정에서 touches 때문에 건너뛴 Task를 관측값으로 남기고, 콘솔은 그것을 읽기만 한다.
- **순수 함수 (`core/graph/ready.go`).** `TouchWaits(waiting []TaskRef, active []TaskRef, shared []string) map[string][]string`를 둔다. waiting의 각 Task에 대해 `TouchesBlock(w.Touches, a.Touches, shared)`가 참인 active Task를 모두 `"<goal>/<task>"` 목록(active 순서)으로 넣는다. 같은 id의 Task는 넣지 않는다. 막는 Task가 없으면 키를 넣지 않는다. 키는 `"<goal>/<task>"`다. `Startable`은 바꾸지 않는다.
- **기록 (`core/engine/scheduler.go`, `run_state.go`, `types.go`).**
  - `Tick`은 시작할 때 이번 tick의 값을 빈 맵으로 둔다.
  - `admit`의 시작 loop가 끝난 뒤 이 값을 `touchWaitsAfterAdmit(candidates, occupied, started, limits.SharedPaths)`로 채운다. `started(r)`는 loop 뒤 `e.active[r]`가 있는지다. `launch`가 `e.active`에 등록한 경우만 시작으로 센다. `start`가 상태 변화로 실행 없이 `nil`을 반환한 후보는 시작이 아니다. 이 함수(`core/engine/scheduler.go`의 순수 함수)는 active를 `occupied`와 started 후보로, waiting을 started가 아닌 후보로 나눈다. 그다음 `graph.TouchWaits(waiting, active, shared)`를 돌려준다.
  - 그래서 슬롯이 없거나(`slots <= 0`) `canStart`가 거짓이어서 시작하지 않은 Task는, 실제 점유 Task와 겹칠 때만 기록된다. 아직 시작하지 않은 다른 후보는 막는 Task가 되지 않는다.
  - `Tick`이 어떤 경로로 끝나든(admit 전 반환, 재빌드 전환 대기, `stopping`, 오류 포함) 끝에서 이번 tick 값을 `runState.TouchWaits`(JSON `touch_waits`, 빈 값은 `{}`)와 비교한다. 다르면 `stateMu` 아래에서 `writeStateLocked`로 `.theora/data/run.state`에 쓴다. admit이 돌지 않은 tick은 `{}`를 남기므로 지난 대기가 남지 않는다.
  - run.state는 쓰기 전용 관측이라서 어떤 엔진 판정도 이 값을 읽지 않는다(`run_state.go` 주석과 같다).
- **결과.** suspended Task는 엔진이 이번 tick에 실제로 이어 시작한 경우에만 막는 Task가 된다. stage 사이의 active Task는 occupied라서 막는 Task가 된다. draining·stopped·until 범위 밖 ready는 후보가 아니라서 기다리는 Task가 되지 않는다. goal_review run은 Task 점유가 아니라서 들어가지 않는다. 슬롯 부족만으로 시작하지 않은 Task는 실제 점유 Task와 겹치지 않으면 기록되지 않는다.
- **읽기 (`cmd/theora/console_snapshot.go`).** `consoleEngine`이 이미 읽는 run.state에서 `touch_waits`를 읽는다. 각 Task 행의 `waits`는 engine state가 `running`이고 `restarting`이 거짓일 때 `touch_waits[<goal>/<task>]`이다. 다른 경우와 키가 없는 경우는 `[]`이다. 엔진이 멈췄거나 부모만 살아 있는 재시작 구간에는 기록이 낡았을 수 있으므로 보이지 않는다(부모는 run.state의 다른 키를 보존한다).

2-3. **Goal 행의 `waits_for`.** `goals[]` 각 행에 `waits_for: [{goal, seq, kind}]`를 더한다. `kind`는 `dep` 또는 `touches`다.
- `dep`: 이 Goal의 done 아닌 Task의 `deps` 중 다른 Goal의 것. 2-1 덕분에 직접 선행만 들어간다.
- `touches`: 이 Goal Task들의 `waits` 중 다른 Goal의 것.
- 같은 Goal이 두 종류로 다 나오면 `dep` 하나만 남긴다. seq 오름차순이다. done·closed Goal은 `[]`이다.

2-4. **화면 (`views.js`, `console.js`, `console.css`).**
- `goalGroup(g,folded,goals)`와 `boardGraph`의 lane 이름 뒤에 `waits_for` 칩을 붙인다: `선행 G-n`(dep), `파일 대기 G-n`(touches). 칩의 `title`은 그 Goal의 `goalLabel(g,true)`다. `goals`에 없는 Goal(닫힘 등)은 `G-seq`만 쓴다. lane 이름의 기존 `· 다른 Goal 선행` 꼬리는 그대로 둔다.
- 참조 이름 `refLabel(dep, t)` (views.js의 새 함수): dep가 t와 같은 Goal이면 `taskLabel(dep,false)`(`T-375`)이다. 다른 Goal이면 `` `G-${dep.goal_seq} T-${dep.seq}` ``(`G-145 T-374`)이다. 행을 찾지 못한 id는 id 그대로 쓴다.
- `taskHint`: pending은 `대기: ` + `deps` 각 항목의 `refLabel`이다. `deps`는 이제 직접 선행만이고, 다른 Goal 선행도 Goal 번호가 붙는다. ready이고 `waits`가 있으면 `파일 대기: ` + `waits` 각 항목의 `refLabel`이다.
- `boardGraph`: 화살표는 `before` 대신 `links`로 그린다. `waits`의 각 항목은 막는 Task에서 기다리는 Task로 `graph-edge wait`(muted 색 점선, 화살촉 없음)로 그리고, `<title>파일 겹침</title>`을 단다.
- Goal 필터 (`console.js` `graphBoard`): 필터한 Goal의 Task 행이 가리키는 `links`와 `waits` 항목을 모두 노드로 넣는다. 지금은 `before`만 본다. 의존 edge 없이 touches만 겹치는 다른 Goal의 blocker도 필터 화면에 남아야 한다. blocker는 running이라 항상 `tasks`에 있다. 노드 선택은 views.js의 export 함수 `graphNodes(all, goal)`로 옮긴다. 이 함수는 goal이 빈 값이면 all을, 아니면 그 Goal 행과 그 행들의 `links`·`waits`가 가리키는 행을 돌려준다. `graphBoard`는 `V.boardGraph(V.graphNodes(all,goal),d.goals)`로 결과를 바로 넘긴다.
- `depth`(그래프 열)는 지금처럼 `before`로 계산한다. 열 배치는 바뀌지 않는다.

2-5. **바꾸지 않는 것.** 엔진의 선택 결과(`Startable`·`Ready`·scope), store 쿼리·schema, Task 탭(briefer)의 before/after/deps, `graph_tasks` 선택 규칙. `graph_tasks` 선택은 직접 cross-goal 선행을 `before` 기준으로 고른다. `links`로 보이지 않게 된 done 선행이 노드로 남을 수는 있지만 그 노드로 가는 화살표가 없을 뿐이다.

## 3. 하지 않는 것

- Goal 단위 별도 그래프 화면. 헤더 칩과 Task 그래프로 충분하다는 요청이다.
- 등록 시 이어진 deps를 거부하거나 저장에서 줄이는 것. 저장된 edge는 엔진 판정의 정본이라 그대로 둔다.
- 슬롯 대기·run-control 범위 밖 대기의 표시 변경.
- 엔진 판정 변경. `TouchWaits`는 관측만 하고 `Startable`·`admit`의 선택은 그대로다.

## 4. Task

1. **`goal-waits-view`** — 2절 전부. 완료 조건:
   - `TestConsoleLinksDropImplied` (`cmd/theora`): a1→a2→a3, a1→a3, 다른 Goal b1→a3인 행들에서 a3의 `links`는 `[a2, b/b1]`이고 `before`는 그대로다. a2가 pending이면 a3의 `deps`는 `[a2, b/b1]`(b1 미완료일 때)이다. a1→a2, a2→a1 cycle 행의 `links`는 `before`와 같다.
   - `TestTouchWaits` (`core/graph`):
     - (a) active y1(`core/`), waiting x1(`core/a.go`) → `{"x/x1": ["y/y1"]}`.
     - (b) shared `["docs/"]`, active y2(`docs/b.md`), waiting x2(`docs/b.md`) → 빈 맵.
     - (c) active A(`a`)·C(`a/b`), waiting B(`a`) → B의 목록은 `[A, C]`이다(active 순서).
     - (d) waiting과 같은 id의 active는 넣지 않는다.
   - `TestAdmitRecordsTouchWaits` (`core/engine` fixture):
     - (a) running Task R과 touches가 겹치는 다른 Goal의 ready Task X → tick 뒤 run.state `touch_waits`가 `{"x/X": ["r/R"]}`이다. R이 끝나고 X가 시작한 tick 뒤에는 `{}`이다.
     - (b) `max_parallel_tasks`가 꽉 차 있고, running과 겹치지 않지만 서로 겹치는 ready P·Q → `{}`이다(P가 시작하지 않았으므로 Q의 막는 Task가 아니다).
     - (c) 슬롯이 하나 남고 ready P·Q가 서로 겹침 → P가 시작하고 `{"…/Q": ["…/P"]}`이다.
     - (d) 대기를 기록한 뒤 재빌드 전환 대기로 admit을 건너뛰는 tick(또는 `stopping` tick) → 그 tick 뒤 `{}`이다.
     - (e) control `stopped`인 tick 뒤 ready X의 키가 없다.
     - (f) `touchWaitsAfterAdmit`: 서로 겹치는 후보 P·Q에서 `started`가 P에 거짓(`start`가 실행 없이 반환한 경우)이면 결과는 빈 맵이다. 참이면 `{"…/Q": ["…/P"]}`이다. occupied R과 겹치는 후보 X는 started 여부와 관계없이 X가 시작되지 않았을 때 `[R]`이다.
   - `TestConsoleTouchWaitsFromRunState` (`cmd/theora`): run.state에 `touch_waits`를 쓴 projectStore에서 engine state `running`이면 해당 행 `waits`가 그 목록이다. engine state `stopped`이거나, 부모만 살아 있는 재시작 구간(`restarting` 참)에 이전 기록이 남아 있거나, 키가 없으면 `[]`이다.
   - `TestConsoleGoalWaitsFor`: 행의 `deps`와 `waits`로 Goal x의 `waits_for`를 만든다. touches만 있으면 `[{y, seq, touches}]`이고, dep도 함께 있으면 `dep` 하나만 남는다. done Goal은 `[]`이다.
   - `TestConsoleLinksDropImplied`에 cycle 후속 사례를 더한다: `b.before=[c]`, `c.before=[b]`, `x.before=[b,c]` → x의 `links`는 `[b,c]`이다.
   - 화면 단언 (`console_board_views_test.go`). 이 저장소의 콘솔 테스트는 JS를 실행하지 않고 제공된 자원의 텍스트를 검사한다. 다음을 검사한다:
     - `goalGroup`에 `waits_for`·`선행 G-`·`파일 대기 G-`가 있다.
     - `boardGraph`의 lane 이름 부분에 `waits_for`와 같은 칩 함수 호출이 있다. 그 밖에 `t.links`·`graph-edge wait`·`파일 겹침`이 있고, `t.before` 문자열은 없다.
     - `taskHint`에 `파일 대기: `와 `refLabel(`이 있다. `refLabel`에 `` `G-${dep.goal_seq} T-${dep.seq}` ``와 `taskLabel(dep,false)`가 있다.
     - `graphNodes`에 `.links`와 `.waits`가 둘 다 있다. `graphBoard`에 정확히 `V.boardGraph(V.graphNodes(all,goal),d.goals)`가 있고 `before` 문자열이 없다. 그래서 반환값을 버리면 단언이 실패한다.
     - 기존 `boardGraph` 단언 중 `before`를 전제하는 부분은 `links`로 바꾼다.
   - 17-11-console.md:163의 snapshot 계약에 `links`·`waits`(엔진 자식이 `run.state`의 `touch_waits`에 쓰는 관측값, 엔진 판정은 읽지 않음)·`goals[].waits_for`를 적는다.
   - gate exit 0.
   - 변경 허용 경로: `core/graph/ready.go`와 새 `core/graph/touch_waits_test.go`, `core/engine/scheduler.go`·`run_state.go`·`types.go`와 새 `core/engine/touch_waits_test.go`(필요하면 `core/engine/fixture_test.go`의 fixture 보조만), `cmd/theora/console_snapshot.go`, 새 `cmd/theora/console_waits.go`와 `console_waits_test.go`, `cmd/theora/console_graph_test.go`, `cmd/theora/console_snapshot_test.go`, `cmd/theora/console_board_test.go`, `cmd/theora/console_board_views_test.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `docs/core/design/17-11-console.md`(163행 snapshot 계약만). 줄 상한은 엔진의 자동 grant와 `Budget` commit에 맡긴다(`theora.budget.json`은 Task가 고치지 않는다).
   - touches: 변경 허용 경로와 같다.

Task가 하나라 goal-review는 붙지 않는다. 열린 Goal `retro`의 retro-run·retro-cards·retro-console이 `scheduler.go`·`types.go`·`console_snapshot.go`·`console.js`·`views.js`·`17-11-console.md`를 고친다. 기능 의존은 없고, 같은 파일은 touches 직렬화와 충돌 round가 처리한다. 이 Goal 자체가 착륙 전에 `파일 대기 G-145`로 보일 것이다.
