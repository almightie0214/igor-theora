---
description: Task 보드·상세의 실행 버튼과 다시 시작(restart) 동작, Goal별 보드의 네 칸 머리와 ID 묶음 정렬, 동작 열 폭, 본문 여백, 상세 머리 줄, 우선순위 패널과 상세의 자리, 드래그 손잡이를 설명한다
---

# 콘솔 보드와 Task 상세

설계 근거는 `docs/design/console-trim.md`(`start-unblocks`, `board-trim`), `detail-head-line.md`, `priority-handle-drag.md`, `priority-over-detail.md`, `goal-id-order.md`이고 현행 규칙은 DESIGN §18.4~§18.7·§18.11, `docs/core/ui-design-standard.md`다. 콘솔 전체 구조는 [[console-ui]]를 본다.

## 막힌 Task의 "다시 시작" (restart)

**왜.** 막힌 Task를 다시 돌리려면 예전에는 `재시도`와 `시작`을 두 번 눌러야 했고 두 요청이 갈라질 수 있었다. 그렇다고 일반 `start`가 막힘을 풀면 일괄 시작이 확인창을 연 뒤 막힌 대상까지 풀어 버린다. 그래서 막힘을 푸는 동작을 `start`와 분리했다. (이 `Retry` 전이 자체는 Goal `cleanup-engine-restart`가 소진 실패의 blocked를 없앤 뒤 지워졌다.)

**현재 동작.**
- 실행 요청의 동작은 `start`·`stop`·`restart`다. `restart`는 `scope:task`에서만 받는다 (`core/store/execution.go`의 `executionSelection` 검증, `cmd/theora/console_execution.go`의 `consoleExecutionAction`). 다른 범위의 `restart`는 콘솔에서 400, 저장소에서 거부다.
- store에서 `restart`는 `start`와 같은 선택 쓰기다(`start := request.Action != "stop"`). 막힘을 푸는 `Retry` 전이는 없어졌고, 엔진이 만드는 `blocked`는 사용자 Close뿐이다. closed 대상은 `ErrExecutionTargetEnded`로 거부되며(계약 테스트 `contract_execution_commands_test.go`의 `Closed` 행), 다시 여는 길은 `task reopen` 후 명시적 start 하나다 ([[fresh-attempt]]). 소진 실패는 blocked가 아니므로 사용자 동작 없이 엔진이 재시도 뒤 분할로 이어 간다. generation 불일치·쓰기 실패는 전체 rollback이다 (`core/store/execution.go`).
- 콘솔 행·상세는 blocked Task에 선택 여부와 관계없이 `restart`(아이콘 play, 이름 `다시 시작`, 설명 "막힘을 풀고 이 Task를 처음부터 다시 시작합니다. 남은 질문·작업은 버립니다.")를 보낸다 (`views.js.d/16-board.js`의 `taskExecution`). 이 문구가 설명하는 동작과 저장소의 closed 거부가 화면에서 어떻게 보이는지는 확인하지 못했다. 공개 서버 `/task/retry`와 CLI `task retry`는 제공하지 않는다.
- 요청 중 의도 판정 `groupOn`(`console.js.d/04-execution.js`)은 대기 중인 동작이 `stop`이 아니면(`start`·`restart`) 켜짐으로 센다. Goal·프로젝트 전체 토글과 상태별 묶음 머리가 이 판정을 공유하므로, 응답을 기다리는 사이 SSE가 행을 다른 묶음으로 옮겨도 묶음 동작이 뒤집히지 않는다. 묶음·전체 전송이 보내는 동작은 계속 `start`/`stop`이다. 상태별 묶음 머리는 확인창에서 고정한 Task 목록을 프로젝트당 `scope:tasks` 한 요청으로 보내고 화면 갱신도 프로젝트 수에 비례한다 ([[task-batch-execution]]).

## 진행 중으로 세는 기준

보드의 상태별 개수는 저장 상태 `running`이 아니라 row의 `execution.active`를 따른다(Task row 표시가 어떤 필드를 읽는지는 개수 계산 밖이라 이 위키가 대조하지 않았다). 엔진이 살아 있고 Task가 `running`이면 열린 run이 없는 병합 직후(merge run은 끝났고 `AttemptMerged` 전)에도 active이고, `running`인데 엔진이 꺼져 있으면 `waiting`으로 센다. 서버(`consoleCountStatus`)와 브라우저(`console.js.d/06-board-data.js`의 검색 중 재계산)가 같은 규칙을 쓴다. 자세한 판정은 [[exec-control-selection]]의 콘솔 row 실행 상태에 있다.

## Goal별 보드: 네 칸 머리와 ID 묶음 정렬

**왜.** Goal 머리가 전 열을 덮는 한 칸이라 ID 열에 Goal 번호가 놓이지 않았고, ID 머리의 방향이 Task 비교(`seq`)에만 적용되어 Goal 순서를 바꿀 수 없었다. 정렬 대상이 Goal 묶음인지 Task인지 구별하지 않은 것이 원인이다 (`goal-id-order` Goal).

**열 구성.** `table.js`의 `tables.goals`는 `id / task(제목) / status / actions` 네 열이다. `views.js.d/16-board.js`의 `goalGroup`이 Goal 머리를 같은 네 칸으로 그리고 자식 행 `goalTaskRow`도 같은 열을 쓴다.
- `id` 칸: 접기/펴기 버튼(`data-goal-group`, `aria-expanded`, chevron, 출처 접두 Goal 번호). 접근 이름·툴팁은 프로젝트 이름과 Goal 전체 이름이라 긴 프로젝트 이름이 번호 열을 차지하지 않는다.
- `task` 칸: Goal 이름(`data-goal-read`, Task 없는 Goal은 같은 자리에서 펼쳐 읽는 `read-expand`), 대기 칩(`goalWaitChips`)·`우선 n` 칩·진행 수.
- `status` 칸: Goal 상태 배지. `actions` 칸: 우선순위 넣기/빼기와 Goal 전체 실행(`bulkExecution`). 예약 Goal(`theora-*`)과 끝난 Goal에는 동작이 없는 기존 조건 그대로다.
- 프로젝트 띠·`끝난 Goal` 띠·로딩/오류 행은 전 열 `colspan`(`V.columnCount('goals')`)을 유지한다. 칸 안 배치는 `console.css.d/32-bulk.css`의 `.goal-group-*`와 `12-tables.css`의 `tr.group .goal-group-actions`가 맡는다. 폭 저장 키는 새로 만들지 않고 기존 `theora.table.board`를 쓴다.

**정렬 세 상태.** `state.tableOrders.goals`(`console.js.d/28-board.js`의 `resetTables`)와 `table.js`의 `nextOrder`를 재사용한다. 새 저장 키·URL 값은 없고 새로고침·프로젝트 선택 변경에서 초기화된다.

| 상태 | Goal 묶음 | Goal 안 Task |
| --- | --- | --- |
| 기본 `sort:''` | 응답 순서 | 번호 오름차순 |
| ID 오름차순 | Goal 번호 오름차순 | 번호 오름차순 |
| ID 내림차순 | Goal 번호 내림차순 | 번호 오름차순 |

- ID 머리를 누르면 기본 → 오름차순 → 내림차순 → 기본으로 돈다. `tables.goals`에는 `defaultSort`가 없어 기본 상태는 방향 chevron 없이 `aria-sort='none'`이다(`table.js`의 `sortMark`). 기본 정렬 표시를 가진 쪽은 `defaultSort:'goal'`인 상태별 보드(`board`)다.
- `compareGoals`(`28-board.js`)는 출처 접두(`goalPrefix`, 현재 프로젝트 목록 기준) → 숫자 `seq` → `V.goalKey`(출처/Goal 키) 순으로 비교하고 선택 방향을 이 비교 전체에만 적용한다. 표시 문자열을 통째로 비교하지 않아 2와 10이 숫자로 정렬된다. `compareTasks`는 `sort==='id'`일 때 방향을 적용하지 않고 `seq` 오름차순을 지킨다. 제목·상태 머리는 각 Goal 안 Task만 정렬하고 Goal 묶음은 움직이지 않는다.
- 묶음 정렬은 `goalSections`(`30-goal-board.js`)가 소유한다. `boardOrder().sort==='id'`일 때 열린 Goal 목록과 끝난 Goal 목록을 각각 정렬하며 둘 사이의 `끝난 Goal` 띠는 제자리다. 정렬 대상은 `filter`로 만든 사본이라 응답·snapshot 배열을 제자리 정렬하지 않으므로 기본으로 돌아가면 받은 순서가 남는다. 프로젝트로 묶기가 켜져 있으면 `goalBoard`가 프로젝트마다 `goalSections`를 불러 출처 순서의 프로젝트 띠를 유지한 채 그 안에서만 정렬한다. 단일/전체 프로젝트, 검색·열 필터 결과, 끝난 Goal 지연 조회가 같은 함수를 지난다.
- 정렬은 화면 순서만 바꾼다. 실행 우선순위·실행 선택·generation·서버 요청·DB는 건드리지 않고, 접힘 키(출처/Goal)·포커스(`boardFocus`/`focusBoard`)·열린 상세·검색은 SSE 갱신 뒤에도 유지되도록 했다. 검색어의 본문 일치는 서버 키 조회를 거쳐 행에 붙는 `search_match`로 판정한다([[screen-demand-read]]).

자동 단언은 `cmd/theora/console/console_board_columns_test.mjs`(Goal 응답 순서 10·2·7과 뒤섞인 Task 입력, ID 세 번 클릭, 네 칸 의미, 내림차순 중 SSE 추가, 기본 복귀 시 응답 순서)와 `cmd/theora/console/console_route_project_groups_test.mjs`(프로젝트 묶기 안팎의 ID 머리)에 있다. 규칙 문장은 DESIGN §18.4·§18.5, `docs/core/uiux-principles.md` 원칙 11, `docs/core/ui-design-standard.md` §5.2, `docs/core/TESTS.md`의 ConsoleExecution·ConsoleNavigation에 있다. 이 위키는 그 테스트를 실행하지 않았고, 착륙 뒤 1440×900·1024×768·390×844 라이트·다크 화면 관찰은 운영 세션 몫이며 결과를 확인하지 못했다.

## 동작 열과 본문 여백

- `table.js`의 `columns.actions`는 기본·최소 폭이 68이다(터치 대상 44 + 칸 좌우 12×2). 상태별·Goal별 보드(`board`, `goals`)의 `saved` 열에서 `actions`를 뺐으므로 폭은 저장되지 않고 새로 열 때마다 바닥과 내용 폭에서 시작한다. 이전에 저장된 128은 `readWidths`가 `saved`만 읽어서 무시된다. 이유는 열 경계를 한 번 확정하면 모든 열 폭이 저장되어 기본값을 줄여도 화면이 바뀌지 않았기 때문이다. MCP·계정·프로젝트 표의 동작 열은 바뀌지 않았다.
- 정밀 포인터(`hover: hover` + `pointer: fine`)에서 목록 본문 `#content`의 오른쪽 padding은 4px다 (`console.css.d/30-models.css`의 마지막 줄, 900px 미만 규칙보다 뒤). 세로 스크롤이 바깥 `#content-wrap`에 생겨 이 여백이 표와 스크롤바 사이에 남기 때문이다. 터치 배치(16·12)와 설정·대화 화면의 0 여백은 그대로다.
- 폭·여백의 px 값은 자동 단언하지 않고 diff 리뷰와 착륙 뒤 캡처로 확인한다 ([[gate-and-quality-rules]]). 이 위키는 실제 화면 측정을 하지 않았다.

## Task 상세 머리 줄

넓은 화면의 상세에서 버튼만 있던 위쪽 줄을 없애고, 동작 버튼·확대·닫기를 맥락 줄(`프로젝트 · Goal 번호 · Goal 이름`) 오른쪽 끝에 붙였다. 맥락 줄이 길면 버튼 앞에서 말줄임한다. 제목 줄은 패널 폭을 다 쓰며, 좁은 배치(내용 폭 900·689 미만)와 프로젝트 상세·우선순위 패널은 바뀌지 않았다. 구현은 `console.css.d/14-detail.css`의 `#detail>.detail-head` grid(`minmax(80px,1fr) auto`)와 `.detail-context` 말줄임 규칙이다 (`detail-head-line` Goal).

## 우선순위 패널과 Task 상세의 자리

**왜.** 보드 오른쪽 자리는 우선순위 패널과 Task 상세가 번갈아 쓴다. 예전에는 보이는지 판정이 두 곳에 있었고 `우선순위` 버튼의 눌림 표시와 토글은 저장된 켜짐 값만 봤다. 그래서 상세가 열린 채 버튼이 눌려 보이고, 누르면 보이지도 않는 패널을 끄는 동작이 됐다.

**현재 동작.** 오른쪽 자리는 마지막에 연 쪽이 쓴다.
- 판정은 `priorityPanelShown()` 하나다: 보드 화면(`screen==='tasks'`)이고 `state.priorityPanel`이 켜졌으며 `state.selected`가 없을 때 보인다 (`console.js.d/30-goal-board.js`). `paintPagePanel`(`38-project-panel.js`)이 이 값으로 `#page-detail` 숨김과 버튼 `aria-pressed`를 정하고, 상세를 여는 `revealDetail`(`50-detail.js`)도 `paintPagePanel`을 거쳐 패널을 숨긴다.
- `togglePriorityPanel`은 `open=!priorityPanelShown()`으로 정한다. 상세가 열려 있으면 `closeTaskDetail`(`14-panels.js`, 닫기 버튼과 같은 경로: 초안 저장·주소를 목록으로 교체·선택 해제)로 닫고 `priorityPanel`을 `on`으로 저장한 뒤 포커스를 `#priority-title`에 둔다. 상세가 없으면 기존처럼 열기·닫기 토글이다. `⋯` 메뉴에 접힌 버튼도 같고 메뉴는 닫힌다.
- 우선순위가 켜진 채 Task를 열면 패널만 숨고 저장값은 `on`으로 남으며 버튼 `aria-pressed`는 `false`다. 상세를 닫거나 뒤로 가면 패널이 돌아온다. 새 문구·저장 키·서버 요청은 없다.
- 패널과 상세를 나란히 보이는 배치와 작업 이력·프로젝트 화면 변경은 하지 않기로 했다.

자동 단언은 `cmd/theora/console/console_board_columns_test.mjs`의 우선순위 패널 블록이 맡고, 실제 창 캡처 확인은 착륙 뒤 운영자 몫이다. 이 위키는 그 테스트를 실행하거나 화면을 보지 않았다. 규칙 문장은 DESIGN §18.5, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`에 있다.

## 순서 이동 손잡이 드래그

Goal 우선순위·역할 표·계정 표는 공용 드래그(`console.js.d/44-drag.js`의 `dragKinds`)를 쓴다. 각 항목은 `handle`(행), `touch`(손잡이 `.order-handle`), 제외 선택자(`skip`), `drop` 콜백을 가진다. `priority-handle-drag` Goal은 마우스·펜으로 손잡이를 잡아도 행 본문을 끈 것과 같은 드래그·drop·저장 경로를 타게 했다. 예외는 손잡이가 아닌 버튼·링크·입력·라벨과 각 목록의 기존 제외(역할 표의 모델 메뉴·강도 조절, 우선순위의 `x`)다. 현재 코드의 손잡이 판정 세부는 이 페이지가 확인하지 못했으니 `44-drag.js`를 직접 본다.
