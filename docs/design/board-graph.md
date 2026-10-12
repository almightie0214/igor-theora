# Task 보드를 Goal별 묶음과 그래프로도 보기 (board-graph)

Task 보드 위에 보기 전환 `상태별 · Goal별 · 그래프`를 두고, 지금 보기(상태별)는 그대로 남긴 채 Goal별 묶음과 deps 깊이별 열의 SVG 그래프를 더한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-12, main `f9627acb`, 운영 DB 읽기 전용)

사용자 요청(2026-10-12): "태스크보드의 표시를 goal 별로 묶고, legacy처럼 graph로도 보여줄 수 있었으면 좋겠어. 지금과 같은 진행중인것들을 한눈에 파악하는것도 남겨놓은 채로."

**지금 보드.**
- `console.js` 167–188행 `board()`: 한 표(`V.boardTable()`, `views.js` 136–138행)에 상태 그룹 띠 `blocked → running → ready → pending`(`groupRow`, 139–141행)과 Task 행(`taskRow`, 142–148행)을 바뀐 행만 다시 그린다. Goal은 첫 열의 글자일 뿐 묶음이 없다. 그룹 접기는 `[data-group]` click(983행)이 `tr.dataset.collapsed`를 뒤집는다.
- 필터: Goal 선택·검색(`header` 132–134행, 1001행). 화면 도구 자리 `#page-tools`는 프로젝트·사용량 화면만 쓴다 (`applyRoute` 16–18행). 사용량 화면의 탭이 `.segments` 단추 묶음이다 (206행).
- `/api/snapshot`(`console_snapshot.go` 53–70행): `tasks`는 **done이 아니고 closed Goal이 아닌** Task만 싣는다. done Task는 수만 센다. 그래서 지금 snapshot만으로는 열린 Goal 안의 끝난 Task도, 다른 Goal의 끝난 선행 Task도 그릴 수 없다. 각 Task 행에는 `before`(모든 선행)·`after`(모든 후행)·`deps`(미완료 선행)가 있고, 다른 Goal 쪽은 `<goal>/<task>` 문자열이다 (`consoleTaskRow` 224–249행, §17.47). `consoleTasks`(131–187행)는 모든 Goal의 모든 Task 행을 이미 만든다 (snapshot이 거른다). `goals`는 열린 Goal 먼저, seq 큰 순(§17.25-2)이며 `done`·`total`을 가진다.
- `/api/goal/<id>`(`console_api.go` 187–201행)는 Goal의 Task 전부를 `{id,title,status,seq}`로 준다 (상세 Goal 탭이 쓴다).
- CSP는 `default-src 'self'`(`ui.go` 54행)라 인라인 `style` 속성·외부 스크립트가 막힌다. SVG의 위치 속성(`x`·`y`·`width`·`d`)과 CSS 클래스는 된다.
- 재렌더 결함(로그 스크롤이 맨 위로, 사이드바 한도 패널 접힘)은 G-109 `console-nav-fast`(`af6d549c`)가 고쳤다: 화면 안 이동(`navigate`·`applyRoute`), refresh 합치기, `loadLog`가 새 section만 붙이고 `scrollTop`을 지킴. 이 Goal은 `#sidebar`·`#detail`을 건드리지 않고 `#content`만, 그것도 HTML이 바뀐 때만 다시 그린다.

**운영 DB (읽기 전용).** Goal 116개(done 98, 나머지 대부분 closed), Task 283개(done 251). 지금 열린 Goal은 `fake-git-tests` 하나(Task 7, done 2). `task_edges` 131개 중 Goal을 건너는 것 16개이며 열린 Goal의 것은 `fake-git-tests/rules`·`gate-skip-passed` ← `task-to-main/docs`(done Goal의 Task) 둘이다. Goal당 Task는 최대 11개.

**레거시 그래프 (`git show legacy-core:…`).** `web/tasks.js` 40행의 `목록 | 그래프` 전환, `web/task-graph-model.js` 163행 `graphLayout`·219행 `graphLayers`(선행이 남지 않은 Task를 한 열씩 떼는 깊이별 열), `web/task-graph.js` 262행 `graph()`(SVG 하나에 `foreignObject` 카드 184px와 `<path>` 간선, 화살표 marker, 인접 열은 곡선·먼 열은 카드 위 우회 통로, 실제 카드 높이 측정과 `ResizeObserver`), `web/graph-viewport.js`(드래그 이동·휠 확대), `docs/ui-design.md` 6절(전체화면). 외부 라이브러리는 없다. 그래프는 **Goal 하나씩**만 열었다 (Goal 사이 간선이 없던 시절이다).

## 1. 무엇을 따르고 무엇을 버리나

- 따른다: 보기 전환, SVG 직접 배치(라이브러리 없음), 열 = deps 깊이, 카드 = `foreignObject` 안 HTML, 곡선 간선 + 화살표, 카드 누르면 Task 상세.
- 바꾼다: Goal 하나씩이 아니라 **열린 Goal 전부를 가로 띠(lane)로 한 SVG에** 둔다. 깊이를 Goal을 건너 함께 계산하므로 다른 Goal 선행이 왼쪽 열에 오고 cross-goal 간선이 띠 사이를 잇는다 (사용자가 cross-goal 관계를 보려면 한 그림이어야 한다).
- 버린다(6절): 카드 높이 측정·우회 통로·확대/이동·전체화면. 카드는 고정 크기이고, 큰 그림은 `#content-wrap`의 기존 스크롤로 본다.
- 레거시 코드는 복사하지 않는다 (배치 규칙만 따른다. §2.2 출처 기록 대상 아님).

## 2. 보기 전환

- Task 보드 화면(`screen==='tasks'`)에서 `#page-tools`를 보이고 `<nav class="segments" aria-label="보드 보기">`에 단추 셋 `상태별`(`data-board-view="status"`) · `Goal별`(`goals`) · `그래프`(`graph`)를 둔다. 지금 보기는 `active`. 위쪽 막대의 상태 카운터(`Blocked n · Running n …`)와 `완료 n →`는 세 보기 모두 그대로다 — "진행 중을 한눈에"는 카운터와 `상태별` 보기가 맡는다.
- 기본은 `상태별`(지금 화면 그대로). 고른 보기는 `localStorage`의 `boardView`에 기억한다 (기존 `remember`, 읽기 실패·모르는 값이면 `status`).
- 바꾸면 `#content`를 비우고 `board()`가 그 보기를 그린다. `board()`는 맨 앞에서 `state.boardView`가 `goals`면 `goalBoard()`, `graph`면 `graphBoard()`로 넘기고, 그 밖은 지금 코드 그대로다 (호출자 — 검색 입력, Goal 선택, 갱신 — 는 그대로 `board()`를 부른다).
- 필터: Goal 선택은 세 보기 모두에 적용한다. 검색은 `상태별`·`Goal별`에 적용하고 `그래프`에서는 검색 칸을 숨긴다.
- `/task/<goal>/<task>` 경로·상세 열기·닫기·뒤로가기는 보기와 무관하게 지금 규칙(§17.20-3, console-nav-fast 2절) 그대로다.

## 3. snapshot의 그래프용 행 (`graph_tasks`, `depth`)

`/api/snapshot`에 최상위 `graph_tasks`를 더한다. `tasks`·`counts`·`inbox`의 내용과 뜻은 바꾸지 않는다 (상태별 보기·Telegram 상태·받은편지함이 그대로다).

- `graph_tasks`: `tasks`와 같은 행 형식(`consoleTaskRow`)으로 (a) 열린 Goal(상태가 `done`·`closed`가 아닌 것)의 done Task, (b) `tasks`와 (a)의 행이 `before`에 `<goal>/<task>`로 가리키는 다른 Goal Task 중 `tasks`·(a)에 없는 것(끝난 Goal이나 closed Goal의 Task). (b)는 한 단계만 따라간다 (선행의 선행은 넣지 않는다). 순서는 `tasks`와 같은 Goal·Task 순.
- `depth`: `tasks`와 `graph_tasks`의 모든 행에 정수 `depth`를 단다. 두 목록을 합친 집합 안에서 선행(`before`; `/`가 없으면 같은 Goal) 중 집합에 있는 것의 `depth+1`의 최댓값, 없으면 0. 순환이 있는 손상 자료는 그 행을 0으로 두고 끝난다 (요청이 멈추지 않는다). 엔진이 덧붙인 `goal-review`(Task 둘 이상인 Goal)도 같은 행이며 그 Goal의 모든 Task 뒤 열에 온다.
- 구현: `consoleSnapshot`의 기존 거르기 반복에서 (a)를 모으고, 끝에 `consoleGraphSources`(b)와 `consoleDepths`를 한 번씩 부른다. 행은 map이라 `depth`는 `tasks`·`graph_tasks` 양쪽에 함께 실린다. 지금 크기: (a) 2행 + (b) 1행.
- 문서: §17.11 API 표의 `GET /api/snapshot` 행(`17-11-console.md` 158행)에 "`graph_tasks`: 열린 Goal의 done Task와 Goal을 건너는 선행 중 `tasks`에 없는 것(같은 행 형식). `tasks`·`graph_tasks` 행의 `depth`는 두 목록 안의 deps 깊이(그래프 열)"를 더한다.

## 4. Goal별 묶음

- 한 표 `<table id="goal-board" class="goal-board">`, 머리 `<thead>` 열 `ID · 제목 · 상태` 셋 (Goal 이름은 띠에 있으니 Goal 열이 없다). `task-table` 클래스는 쓰지 않는다: 그 열 폭 규칙(`console.css` 8행 첫 열 180px·둘째 열 64px·넷째 열 210px, 상세가 열리면 120px·150px, 19행 640px 미만 둘째 열 54px)이 7열 표 기준이라 3열 표에서는 제목 칸이 64px가 된다. `.goal-board` 자체 규칙: `table-layout:fixed`, 머리 높이 32px, `ID` 64px, `상태` 210px, `제목`은 나머지(최소 120px), 칸은 `overflow:hidden; white-space:nowrap`. 상세가 열려도 같은 폭이다 (3열이라 줄일 칸이 없다). 640px 미만은 `ID` 54px, `상태` `clamp(0px,calc(100vw - 254px),108px)`(지금 보드의 좁은 화면 상태 칸과 같은 식). 그룹 띠·행 hover·선택 색은 전역 `tr.group`·`tr[data-task]` 규칙을 그대로 쓴다.
- **열린 Goal 띠** (`snapshot.goals` 순서, 상태 `done`·`closed`가 아닌 것): `<tr class="group">` 안 단추 `[data-goal-group="<id>"]`(`aria-expanded`) — `▾/▸`, 굵은 `G-<n> | <제목>`, 상태 배지, 흐린 `<done>/<total>`. 기본 펼침. 그 아래 그 Goal의 Task를 `tasks`와 `graph_tasks`에서 모아 seq 순으로 `<tr data-task tabindex="0" role="button">`: `T-<n>` · 제목 · 상태 배지 + 보조 문구(done이 아니면 지금 `taskRow`와 같은 문구: blocked 사유·`<stage> · r<round>`·`대기: …`·`다음 선택 예정`). 행을 누르거나 Enter면 지금처럼 상세가 열린다.
- **끝난 Goal**: 열린 Goal 띠들 아래 한 줄 `[data-goal-group="@finished"]` `끝난 Goal <n>개`(상태 `done`·`closed`), 기본 접힘. 펼치면 끝난 Goal마다 같은 모양의 띠가 접힌 채 나온다. 끝난 Goal 띠를 펼칠 때 `/api/goal/<id>`를 받아 그 Task 행을 그린다. 받은 행은 `state.goalTasks`에 `{done, snapshot, rows}`로 둔다. `done`은 **받은 응답의 Goal 상태가 `done`이었는지**, `snapshot`은 받을 때의 `state.snapshot` 객체다. 다시 쓰는 규칙은 하나다: `항목.done`이면 계속 다시 쓰고(done Goal의 Task는 바뀌지 않는다), 아니면(closed 포함) `항목.snapshot===state.snapshot`일 때만 쓴다. 곧 펼쳐져 있는 동안 새 snapshot이 올 때마다 다시 받는다 (같은 Goal의 요청이 진행 중이면 겹쳐 보내지 않는다). closed Goal은 `retry`(`core/store/actions.go` 78–100행, `graph.Next`의 Retry는 closed 사유의 blocked도 받는다)로 Task 하나만 다시 돌 수 있고, 그 Task가 끝나도 나머지가 closed면 Goal은 다시 `closed`다 (`graph.GoalStatus`). 상태·Task 수로는 이 변화를 알 수 없어 비교하지 않는다. 접으면 done이 아닌 항목은 지운다. 다시 열린 Goal은 snapshot에서 열린 Goal이 되어 위의 열린 Goal 띠로 옮겨 가고 그 행은 snapshot에서 온다. 받는 동안은 `불러오는 중…` 한 줄, 실패하면 `fail(error)`와 `불러오지 못함 — 다시 펼치세요` 한 줄이며 다음 펼치기에서 다시 받는다.
- 접힘 상태는 페이지가 열려 있는 동안 `state.goalFolds`(Map)에만 둔다.
- 검색어가 있으면 맞는 Task가 없는 Goal 띠는 숨긴다 (받지 않은 끝난 Goal은 맞는 Task가 없는 것으로 본다). Goal 선택이 있으면 그 Goal 띠만.
- 다시 그리기: 만든 `tbody` HTML을 **직전에 만든 문자열**(`state.goalBoardHTML`)과 비교해 다를 때만 `innerHTML`을 바꾼다. 살아 있는 `innerHTML`과 비교하지 않는다: `markSelected()`가 행에 `selected` 클래스를 붙여(`console.js` 87행) 데이터가 같아도 매번 다르게 보이기 때문이다. 표 뿌리(`#goal-board`)를 새로 만들 때(보기 전환·화면 이동)는 이 문자열을 비운다. 바꿀 때는 바꾸기 전 포커스가 표 안의 `[data-task]` 행이나 `[data-goal-group]` 단추였으면 바꾼 뒤 같은 값의 요소에 `focus({preventScroll:true})`. 그 뒤 `markSelected()`.

## 5. 그래프

`views.js`의 순수 함수 `boardGraph(nodes, goals)`가 SVG 문자열을 만들고 `console.js`의 `graphBoard()`가 `<div id="board-graph" class="board-graph">`에 넣는다.

- **노드 집합.** Goal 선택이 없으면 `tasks`+`graph_tasks` 전부. 있으면 그 Goal의 행과, 그 행들의 `before`가 가리키는 행. 비면 `열린 Goal이 없습니다.` 빈 상태.
- **띠(lane).** 노드가 있는 Goal마다 한 띠, 순서는 `snapshot.goals`. 띠 머리 글자 `G-<n> | <제목>`(끝난·closed Goal이면 뒤에 ` · 다른 Goal 선행`). 띠 배경은 둥근 `rect.graph-lane`.
- **배치(고정 규칙).** 열 = `depth − (노드 집합의 최소 depth)`. 띠 안에서 같은 열의 노드는 seq 순으로 아래로 쌓는다. 카드 180×52px, 열 간격 48px, 행 간격 12px, 띠 머리 28px, 바깥 여백 16px. 띠 높이 = 머리 + (그 띠의 한 열 최대 노드 수)×(52+12). SVG 크기는 열 수·띠 높이 합으로 정한다.
- **노드.** `<foreignObject>` 안 `<div class="graph-node" data-task="<goal>/<task>" data-status="<status>" tabindex="0" role="button" title="T-<n> | <제목>">`: 첫 줄 고정폭 `T-<n>` + 상태 배지, 둘째 줄 말줄임 제목. 상태 색은 왼쪽 3px 테두리(`data-status`별 기존 색 변수 `--pending`·`--ready`·`--running`·`--blocked`·`--done`)다 (`.running` 같은 기존 상태 클래스는 글자색을 바꾸므로 쓰지 않는다). 끝난·closed Goal 띠의 노드는 `outside` 클래스로 흐리게. 누르거나 Enter면 기존 `[data-task]` 처리로 상세가 열리고, 선택한 노드는 `selected`(기존 `markSelected`가 `tr[data-task]`와 함께 `.graph-node[data-task]`도 표시).
- **간선.** 노드마다 `before`의 선행이 집합에 있으면 선행 카드 오른쪽 가운데 → 이 카드 왼쪽 가운데의 3차 곡선 `<path class="graph-edge">`(중간 x에서 꺾임), 끝에 회색 화살표 marker(`<defs>` 하나). 다른 Goal 선행이면 `graph-edge cross`(accent 색 점선). 간선을 노드보다 먼저 그려 카드가 위에 온다.
- **다시 그리기.** Goal별과 같은 규칙: 직전에 만든 문자열(`state.graphHTML`, `#board-graph`를 새로 만들 때 비움)과 다를 때만 `innerHTML`을 바꾸고 (노드의 `selected` 클래스 때문에 살아 있는 `innerHTML`과 비교하지 않는다), 바꾸기 전 포커스가 그래프 노드에 있었으면 같은 `data-task` 노드에 `focus({preventScroll:true})`. 스크롤은 상자(`#content-wrap`)가 그대로라 유지된다.
- 인라인 `style` 속성과 외부 URL을 쓰지 않는다 (CSP). 색·선은 `console.css` 클래스로만.

## 6. 하지 않는 것

- 카드 높이 측정·여러 열을 건너는 간선의 우회 통로: 긴 간선이 다른 카드 뒤로 지나갈 수 있다 (카드가 위에 그려진다). 지금 열린 Goal은 Task 11개 이하라 겹침이 드물다. 읽기 어렵다는 보고가 오면 레거시 `graphLayout`의 우회 통로를 따로 본다.
- 확대·축소, 드래그 이동, 전체화면: 기존 스크롤로 본다.
- 선택한 Task의 선행 경로 강조, 그래프 안 검색.
- 끝난 Goal의 그래프(그래프는 열린 Goal과 그 직접 선행만), 끝난 Goal 접힘 상태의 저장.
- snapshot 크기 줄이기·`/api/goal` 응답 확장.

## 7. 문서

- §17.11 "Task 보드" 단락(`17-11-console.md` 50–57행): 첫 줄에 "보드 위 보기 전환 `상태별 · Goal별 · 그래프`(board-graph). 아래 규칙은 `상태별`이다. `done` Task가 보드에 없다는 규칙은 `상태별`의 것이며, `Goal별`은 열린 Goal의 done Task와 접힌 `끝난 Goal`을, `그래프`는 열린 Goal의 done Task와 다른 Goal 선행을 보인다"를 더한다. API 표의 snapshot 행은 3절.
- §17.24-3(`17-24-console-layout.md` 27행 뒤): "보기 전환과 Goal별·그래프의 모양은 `docs/design/board-graph.md` 2·4·5절" 한 줄.

## 8. Task (Goal `board-graph`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`board-data` — snapshot에 그래프용 행과 깊이 싣기** (약 90줄) — 3절. 완료 조건 테스트: `TestConsoleSnapshotGraphTasks`(`AddGoal`은 Task가 둘 이상인 Goal에 `goal-review`를 덧붙인다 — `core/store/tasks.go` 18행, `core/graph/goal_review.go` 35–39행. 열린 Goal A — done `a1`, pending `a2`(deps `a1`), pending `a3`(deps `b/b1`), 덧붙은 pending `goal-review`(deps `a1`·`a2`·`a3`) —, done Goal B — `b1`·`b2`와 덧붙은 `goal-review`까지 모두 done —, closed Goal C로 `/api/snapshot`: `tasks`는 `a2`·`a3`·`a/goal-review`뿐이고 `counts`는 지금 규칙 그대로(pending 3), `graph_tasks`는 `a/a1`·`b/b1`만(`b2`·B의 `goal-review`·C의 Task 없음), `depth`가 `a1` 0·`a2` 1·`b1` 0·`a3` 1·`a/goal-review` 2), `TestConsoleDepthsCycle`(손으로 만든 두 행이 서로를 `before`로 가리켜도 `consoleDepths`가 끝나고 두 `depth`가 정수), 기존 `TestDetailOverviewShowsSlug`·`TestSnapshotCrossGoalDeps`·`TestConsoleGoalOrder` 통과. 변경 허용 경로: `cmd/theora/console_snapshot.go`, `cmd/theora/console_snapshot_test.go`, 새 `cmd/theora/console_graph_test.go`, `docs/core/design/17-11-console.md`(API 표의 snapshot 행만), `theora.budget.json`. touches: `cmd/theora/console_snapshot.go`, `docs/core/design/17-11-console.md`. deps: 없음.
   brief — 왜: 그래프와 Goal별 묶음은 열린 Goal의 끝난 Task와 다른 Goal의 선행까지 그려야 하는데 snapshot `tasks`는 done을 뺀다. 무엇을: `tasks`는 그대로 두고 그래프용 행 `graph_tasks`와 행마다 deps 깊이 `depth`를 싣는다. 어떻게: `consoleTasks`가 이미 만든 전체 행에서 열린 Goal의 done 행과 `before`가 가리키는 다른 Goal 행을 고르고, 두 목록 안에서 깊이를 메모 재귀로 계산한다 (순환은 0).

2. **`board-views` — 보드 보기 전환, Goal별 묶음, 그래프** (약 250줄) — 2·4·5·7절. 완료 조건 테스트(제공되는 정적 자산 문자열 검사, 기존 `console_*_test.go` 방식): `TestConsoleBoardViews`(`console.js`: `data-board-view` 단추 셋 `status`·`goals`·`graph`와 글자 `상태별`·`Goal별`·`그래프`, `remember('boardView'`와 `localStorage.getItem('boardView')`, `board()`가 `goalBoard()`·`graphBoard()`로 넘김, `applyRoute`가 tasks 화면에서 `#page-tools`를 보임, 그래프 보기에서 검색 칸 숨김), `TestConsoleGoalBoard`(`views.js`에 `data-goal-group`·`aria-expanded`·`끝난 Goal`과 `<thead>`, `console.js` `goalBoard`가 `graph_tasks`를 쓰고 `done`·`closed` Goal을 기본 접고, 끝난 Goal을 펼칠 때만 `/api/goal/`을 받으며 `state.goalTasks` 항목에 받은 응답이 done이었는지와 받을 때의 `state.snapshot`을 적고, done 항목만 snapshot이 바뀌어도 다시 쓰며 그 밖은 `항목.snapshot===state.snapshot`일 때만 쓰고, 접을 때 done이 아닌 항목을 지움, `total` 비교가 없음, `tbody`를 바꾸는 조건이 `state.goalBoardHTML`과의 비교이고 `innerHTML!==` 비교가 아님, 바꾼 뒤 `[data-task]`·`[data-goal-group]` 포커스를 되돌림, `console.css`의 `.goal-board` 규칙에 `table-layout:fixed`와 640px 미만 규칙이 있고 `goal-board` 표에 `task-table` 클래스가 없음), `TestConsoleBoardGraph`(`views.js` `boardGraph`에 `<svg`·`foreignObject`·`class="graph-node"`·`data-task`·`data-status`·`role="button"`·`t.depth`·`graph-edge cross`·`marker-end`가 있고 `style=`·`http`·`<script`가 없음, `console.js`의 `markSelected`와 Enter 처리가 `.graph-node[data-task]`를 다룸, `graphBoard`가 `state.graphHTML`과 비교한 뒤에만 바꾸고(`innerHTML!==` 비교가 아님) 포커스를 되돌림, `console.css`에 `.graph-edge.cross`의 `stroke-dasharray`와 `.graph-node[data-status=running]`), 기존 `TestBoardTableMarkup`·`TestConsoleLabelsUseSeq`(보조 문구를 `taskHint`로 뺄 때는 `taskRow`와 `detailFacts` 사이에 둔다)·`TestConsoleNavigate*` 통과. 그리고 done 뒤 운영 세션이 브라우저로 세 보기를 오가고, 새로고침 뒤 고른 보기가 남고, 그래프 노드 클릭이 상세를 열고, cross-goal 간선이 점선이고, `끝난 Goal` → Goal 펼치기가 Task를 보이고, closed Goal을 펼쳐 둔 채(접지 않고) 그 Task 하나만 `재시도`해 끝나게 하면 — 나머지가 closed라 Goal은 다시 closed로 끝난 Goal 쪽에 있다 — 그 행이 옛 blocked가 아니라 done으로 보이며, 폭 390px에서 Goal별 표의 제목 칸이 보이고 표가 가로로 넘치지 않고, 상세를 연 채로 갱신이 와도 Goal별·그래프 DOM이 바뀌지 않으며(포커스 유지), 갱신(SSE) 동안 펼친 로그 줄 스크롤·사이드바 한도 패널이 그대로인지 확인한다. 변경 허용 경로: `cmd/theora/console/`(console.js·views.js·console.css), 새 `cmd/theora/console_board_views_test.go`, 바뀐 JS 문자열을 고정한 기존 테스트 `cmd/theora/console_board_test.go`·`cmd/theora/console_nav_test.go`·`cmd/theora/console_polish_test.go`, `docs/core/design/17-11-console.md`("Task 보드" 단락만), `docs/core/design/17-24-console-layout.md`(17.24-3 한 줄), `theora.budget.json`. touches: `cmd/theora/console/`, `docs/core/design/17-11-console.md`, `docs/core/design/17-24-console-layout.md`. deps: `board-data`.
   brief — 왜: 사용자가 보드를 Goal별로 묶어 보고 레거시처럼 의존 그래프로도 보고 싶어 한다. 지금 상태별 보기는 진행 중을 한눈에 보는 용도로 남긴다. 무엇을: 보드 위 `상태별 · Goal별 · 그래프` 전환(기억), Goal별 표(끝난 Goal은 한 줄로 접고 펼칠 때 받음), 열린 Goal을 띠로 한 SVG 그래프(열 = deps 깊이, 노드 상태 색, 클릭하면 상세, cross-goal 점선). 어떻게: `board()` 맨 앞에서 보기별 함수로 넘기고, `views.js` 순수 함수가 HTML·SVG 문자열을 만들며, 바뀐 때만 `#content` 안을 다시 그린다.

이 Goal은 다른 Goal에 의존하지 않는다 (core/engine 테스트를 쓰지 않는다. 같은 `cmd/theora/console/`을 고치는 다른 Goal과의 순서는 touches 충돌 판단에 맡긴다).
