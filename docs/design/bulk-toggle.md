# 전체 실행을 토글로 바꿔 행 ⋯를 하나로 줄인다 (bulk-toggle)

프로젝트·Goal의 전체 시작/일시정지는 범위 상태에 따라 ▶ 또는 ⏸ 하나만 보이는 버튼이 되고, 프로젝트 표 행에는 데스크톱과 터치 모두 프로젝트 메뉴 `⋯` 하나만 남는다.

## 0. 결과

**요청 (운영자, 2026-10-26, 프로젝트 표 스크린샷).** "메뉴 ... 두개보다는 하나로 합치는게 낫지." 이어서 "시작과 일시정지는 동일한 상태에서 파생될테니 토글하는게 좋겠어."

**운영자 결정 (같은 날 질문 답).**
- 행 구성: `Goal · 개요`, 실행 토글, `⋯`. 메뉴에는 프로젝트 항목(이름 수정·Goal 접두 수정·디렉터리 바꾸기·제거)만 둔다.
- 토글 기준: 범위 Task가 모두 켜짐이면 ⏸, 하나라도 꺼짐이면 ▶. 프로젝트 화면에서는 "시작하지 않은 Task를 다 시작시키는" 일이 잦기 때문이다.
- 범위: 전체 시작·일시정지 쌍을 모두 토글로 바꾼다. 대상은 프로젝트 표 행, 보드 Goal 묶음 띠, 그래프 Goal 머리, 도구 줄 프로젝트 실행 제어, Goal 상세다.
- 터치(휴대폰): 프로젝트 행은 `Goal · 개요`, 토글, `⋯`를 모두 보인다.

**착륙 뒤 참이어야 하는 것.**
1. 계약 1 출처의 프로젝트·Goal 전체 실행 버튼은 자리마다 하나다. 범위의 미완료 Task(§2의 범위 행)가 하나 이상이고 모두 켜짐이면 `전체 일시정지`(⏸ `pause`)이고, 그 밖에는 `전체 시작`(▶ `playall`)이다. 누르면 지금처럼 확인창을 거쳐 그 동작의 `/execution` 요청을 하나 보낸다.
2. 부분 일시정지 뒤에는 ▶이 보여 전체 시작을 다시 요청할 수 있다. 일부만 켜진 범위를 한 번에 일시정지하는 버튼은 없다. 이때는 ▶ 뒤 ⏸을 누르거나 행·상태별 묶음 머리로 한다. 운영자가 고른 기준의 결과다.
3. 요청 중에는 누른 동작의 아이콘 자리에 회전 아이콘이 보이고 버튼은 비활성·`aria-busy`다. 접근 이름은 `… · 전체 일시정지 요청 중…`처럼 누른 동작을 유지한다. 요청이 끝나면 범위 행의 상태로 다시 판정한다.
4. 프로젝트 표 행에는 데스크톱과 터치 모두 `⋯` 트리거가 프로젝트 메뉴 하나뿐이다. 실행 토글은 메뉴에 접히지 않고 행에 보인다. 휴대폰에서는 지금의 한 줄 가로 스크롤 영역(`24-projects.css:36-38`)에 놓인다.
5. 엔진 요청·확인창 문구·프로젝트 전체 일시정지의 자동시작 OFF·자동시작 토글은 바뀌지 않는다. 새 화면 문구도 없다.

**확인 방법.**
- 테스트: §6 Task의 완료 조건 테스트.
- 리뷰 전 필수 검사(구현자, attempt worktree): `go test ./cmd/theora -run "TestConsoleExecution|TestConsoleNavigation" -count=1`. 설계 시점 main `647a0337`에서 exit 0(70.2s)을 직접 확인했다.
- 착륙 뒤 운영 확인(운영자, 실제 콘솔, [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)):
  - 프로젝트 화면을 1440 폭(행 hover)과 390 휴대폰 폭에서 캡처한다. 계약 1 행의 `⋯`가 하나이고 토글이 행에 보이는지 본다.
  - 시작하지 않은 Task가 있는 프로젝트에서 ▶을 눌러 확정한 뒤, SSE 반영 후 ⏸로 바뀌는지 본다.
  - 보드 Goal 묶음 띠와 도구 줄도 같은 버튼 하나인지 본다.
  - 캡처는 운영 세션 기록으로 남긴다.
- 외관은 [UI 디자인 기준](../../docs/core/ui-design-standard.md)을 따른다: 아이콘 표 §(`playall`·`pause`), 터치 배치 §3.7. 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 7을 따른다: 실행 중에는 일시정지만, 행 동작은 hover·포커스·선택 때 보이고 터치에서는 늘 보임.

## 1. 부족한 것

관측은 main `647a0337` 기준이다.

1. `cmd/theora/console/views.js.d/16-board.js:42-48` `bulkExecution`은 계약 1이면 늘 `start`(`playall`)와 `stop`(`pause`) 두 버튼을 그린다(`:48`). 그래서 두 버튼이 같은 상태에서 나오는 동작인데도 둘 다 보인다.
2. 프로젝트 표 행(`views.js.d/24-projects.js:13`)의 `.row-actions`에는 `Goal · 개요`와 `bulkExecution(...,false,true)`의 두 버튼이 있어 버튼이 3개다. 그 뒤에 프로젝트 메뉴 `projectMenu`(`views.js.d/08-assistant-turn.js:38`)의 `⋯`가 따로 있다.
3. `console.js.d/20-viewport.js:35-59` `touchRows`는 `.project-table td:last-child`와 `.goal-group-actions>.bulk-execution`에서 버튼 수가 한도(데스크톱 2, 터치 1, `:36`)를 넘으면 나머지를 새 `⋯`(`.row-more`, `:43-58`)로 옮긴다. 그래서 데스크톱 프로젝트 행의 `전체 일시정지`가 두 번째 `⋯`로 접혀 프로젝트 메뉴 `⋯` 옆에 붙는다(운영자 스크린샷). 터치에서는 실행 버튼 둘이 모두 접힌다.
4. `console.js.d/04-execution.js:13-18` `bulkTarget`은 범위 이름·제어·요청 대기만 붙이고 범위 Task의 상태는 붙이지 않아, 토글을 판정할 근거가 없다. 재사용할 것은 다음과 같다(관측):
   - 행 의도 판정 `groupOn`(`:80`, G-399): 요청 중이면 그 동작, stopping은 꺼짐, 그 밖은 selected 또는 active.
   - 제외 판정 `groupExcluded`(`:84`): 닫힘·끝남·`theora-` Goal.
   - 출처별 snapshot `sourceViews`(`70-screen.js:98,123`): 그 `tasks`는 done이 아니고 닫히지 않은 Goal의 Task 전부다(`console_snapshot.go:133-146`).
5. 엔진의 범위 해석(관측, 바꾸지 않음):
   - 전체 시작은 범위의 끝나지 않은 Task 전부(막힘 포함)를 선택한다(`core/graph/execution.go:18-46`, `upto.go:62-64`). 비교·예약 Goal은 뺀다(`core/store/execution.go:210`).
   - 그래서 전체 시작이 접수되면 범위 행이 모두 켜짐이 되어 토글이 ⏸로 바뀐다.
   - 프로젝트 전체 일시정지는 자동시작도 끈다(`core/store/execution.go:106-107`).
6. 문서가 지금 동작을 적는다:
   - `docs/core/design/18-console.md:218`(§18.7)은 "토글 하나로 합치지 않는다"라고 적는다.
   - `:120`(§18.5)는 우선순위 버튼을 "`전체 시작` 앞에" 둔다고 적는다.
   - `:249`(§18.8)는 "터치의 실행 보조 동작은 공통 행 동작 `⋯`로 접는다"라고 적는다.
   - `docs/core/ui-design-standard.md:167`은 터치 행 동작을 "1개 + `⋯`"로 정한다.
   - `docs/core/TESTS.md:339`(ConsoleExecution)·`:333`(ConsoleNavigation)에는 전체 실행 토글과 터치 프로젝트 행의 약속이 없다.
7. 기존 테스트가 두 버튼을 고정한다: `cmd/theora/console_board_columns_test.mjs:51-60`(`bulkIcons`가 start·stop 둘을 찾음), `cmd/theora/console_route_execution_reply_test.mjs:88-99`(요청 중 bulk에서 두 버튼의 라벨을 봄).

## 2. 토글 판정

`bulkTarget(scope,source,goal,control)`이 범위 행으로 다음 동작을 정해 돌려주는 대상에 `execution_next`(`'start'|'stop'`)로 붙인다.

- **범위 행:** `sourceViews.get(source)?.tasks` 중 `groupExcluded`가 아닌 행이다. Goal 범위면 `goal`이 같은 행만 고른다. 각 행은 `executionTask({...row,project:source,execution_control:control})`로 행 요청 대기를 반영한다. 검색·열 필터·접힘과 무관하다. 전체 명령이 "검색과 무관하게 요청 시점의 범위 전체"를 대상으로 하므로(`bulkSentence` 문구) 판정도 같은 범위를 본다.
- **동작:** 범위 행이 하나 이상이고 모두 `groupOn`이면 `stop`, 아니면 `start`다. 범위 행이 0개면 `start`다. 지금처럼 활성이며, 프로젝트 범위의 빈 시작은 엔진에서 아무것도 바꾸지 않는다(`core/store/execution.go:82`).
- Goal 범위의 전체 시작이 끌어오는 다른 Goal의 선행은 판정에 넣지 않는다. 버튼은 그 Goal의 Task 상태를 말한다.
- 출처 snapshot이 아직 없으면 범위 행은 0개이고 동작은 `start`다.

## 3. 그리기와 접기

- `bulkExecution(task,auto,compact)`은 실행 버튼을 하나만 그린다.
  - 동작: `execution_pending`이 `start`·`stop`이면 그 값, 아니면 `execution_next`(없으면 `start`)다.
  - 아이콘: 요청 중이면 `spinner`, 아니면 `start`는 `playall`(accent), `stop`은 `pause`다.
  - 라벨·`data-app-label`·접근 이름·title(또는 compact의 `aria-description`)·비활성 조건은 지금 그 동작의 버튼 값을 그대로 쓴다. 문구는 새로 만들지 않는다.
  - 자동시작 버튼(`auto`)은 그대로다. `execution_pending`이 `auto`인 동안 실행 토글은 지금처럼 `execution_busy`로 비활성이고, 동작은 `execution_next`를 따른다.
- 호출하는 쪽(프로젝트 행 `24-projects.js:13`, 도구 줄 `04-execution.js:21`, Goal 묶음 `16-board.js:110`, 그래프 `18-graph.js:50`, Goal 상세 `28-overview.js:4`)은 바꾸지 않는다. 모두 `bulkTarget`을 거친 대상을 넘긴다(`04-execution.js:21,26`, `30-goal-board.js:39,167`, `50-detail.js:17`).
- 클릭 경로 `askBulk`→`confirmBulk`→`bulkCommand`(`04-execution.js:43-78`)는 버튼의 `data-execution-action`을 그대로 쓰므로 바꾸지 않는다.
- `touchRows`의 대상 선택자(`20-viewport.js:37`)에서 `.project-table td:last-child`와 `.goal-group-actions>.bulk-execution`을 뺀다. 이유는 둘이다.
  - 프로젝트 행은 결정 4대로 접지 않는다.
  - Goal 묶음 실행 칸은 버튼이 하나가 되어 접을 것이 없다.
  - 상태별 행 동작(`td[data-col=actions]`)의 접기는 그대로다.

## 4. 문서

- `docs/core/design/18-console.md`:
  - §18.7(`:218`) 문단을 결과 1~3과 §2로 고쳐 쓴다. 들어갈 내용: 전체 실행은 버튼 하나, 모두 켜짐이면 일시정지·아니면 시작, 부분 일시정지 뒤 시작이 다시 보임, 요청 중 누른 동작 유지, 검색과 무관한 범위, 프로젝트 일시정지의 자동시작 OFF.
  - §18.5(`:120`)의 "`전체 시작` 앞에"를 "전체 실행 버튼 앞에"로 바꾼다.
  - §18.8(`:249`)의 터치 접기 문장을 "터치에서도 `Goal · 개요`·실행 토글·프로젝트 메뉴 트리거를 접지 않고 한 줄 가로 스크롤 영역에 둔다"로 바꾼다.
- `docs/core/ui-design-standard.md:167`: 터치 행 동작 "1개 + `⋯`" 뒤에, 프로젝트 표 행은 예외로 2개 + 프로젝트 메뉴를 자기 줄 가로 스크롤로 둔다는 문장을 더한다. 이 예외는 같은 문서 `:235`의 프로젝트 표 행 동작 가로 스크롤 규칙을 따른다.
- `docs/core/TESTS.md`:
  - ConsoleExecution(`:339`)에 전체 실행 토글 판정·요청 중 표시 문장을 더한다.
  - ConsoleNavigation(`:333`)에 터치·데스크톱 프로젝트 행의 단일 `⋯`와 행에 남는 토글 문장을 더한다.
  - 계약 이름과 최상위 테스트는 그대로다.

## 5. 하지 않는 것

1. 엔진 `/execution` API·범위 해석·자동시작 규칙은 바꾸지 않는다.
2. 상태별 묶음 머리(G-399 `group-toggle`)와 Task 행 버튼은 이미 토글이므로 바꾸지 않는다.
3. 일부만 켜진 범위를 한 번에 일시정지하는 별도 수단은 더하지 않는다(결과 2, 운영자 결정).
4. 프로젝트 메뉴 항목·순서, `Goal · 개요` 버튼, 상태별 행 동작의 터치 접기는 바꾸지 않는다.
5. 확인창 문구와 새 번역 문구는 더하지 않는다(`core/lang` 변경 없음).
6. 새 최상위 테스트나 Go 목록 변경은 없다. 새 브라우저 시나리오는 자동 수집되는 `console_route_` 접두 파일로만 둔다(`browser_contract_test.go:43-48`).

## 6. Task

1. **`bulk-toggle` — 전체 시작·일시정지를 상태 토글 하나로 바꾼다** (~120)
   - 읽을 것: 이 설계 §0~5. DESIGN §3.3 테스트 규칙(`docs/core/design/03-budgets.md:42-66`). DESIGN §18.5(`docs/core/design/18-console.md:120`), §18.7(`:211-223`), §18.8 프로젝트 문단(`:249`). `docs/core/ui-design-standard.md:163-168,235,252`. `docs/core/uiux-principles.md` 7.
   - 부족한 것: 1~7.
   - 완료 조건 테스트:
     - (a) `console_board_columns_test.mjs`(TestConsoleExecution)의 `bulkIcons`를 바꾼다. 도구 줄·Goal 묶음 띠에 계약 1 실행 버튼(`data-action="bulk-execution"`, `auto` 제외)이 하나다. 꺼진 Task가 섞인 프로젝트는 `playall`·`전체 시작`이다. 범위의 열린 일반 Task를 모두 선택·active로 바꿔 다시 그리면 `pause`·`전체 일시정지`다. `theora-` Goal의 꺼진 행은 판정을 바꾸지 않는다. stopping 행이 하나 있으면 `playall`이다.
     - (b) 같은 파일에서 Goal 범위 판정을 본다. 한 Goal의 Task가 모두 켜짐이면 그 Goal 묶음 버튼은 `pause`이고, 다른 Goal의 꺼진 행은 이 판정을 바꾸지 않는다. 그 버튼을 눌러 확정하면 `/execution` 본문이 `scope:"goal"`, `action:"stop"`이다. Goal 상세(compact 아님)의 버튼 글자는 판정한 동작의 라벨이다.
     - (c) `console_route_execution_reply_test.mjs`의 요청 중 bulk 검사(`:88-99`)를 바꾼다. `execution_next:'start'`, `execution_pending:'stop'`이면 버튼 하나가 `stop`·`spinner`·`aria-busy="true"`이고 접근 이름 끝이 `전체 일시정지 요청 중…`이다. `execution_pending:'auto'`면 `execution_next` 동작으로 비활성이다.
     - (d) 새 `console_route_project_row_test.mjs`(TestConsoleNavigation)를 둔다. 계약 1 프로젝트 행과 계약 없는 행을 데스크톱과 터치(`(hover: none), (pointer: coarse)`) 배치에서 그린 뒤, 각 행의 `aria-haspopup="menu"` 트리거가 `data-action="project-menu"` 하나뿐인지 본다. 계약 1 행의 실행 토글은 `[popover]` 밖 행 안에 있다. 그 프로젝트 메뉴에서 `이름 수정`이 대화상자를 연다.
     - 이 넷은 요구 동작(토글 판정, 접지 않음)을 빼면 실패한다.
   - 리뷰 전 필수 검사(checks): `go test ./cmd/theora -run "TestConsoleExecution|TestConsoleNavigation" -count=1`.
   - 변경 허용 경로: `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console/console.js.d/20-viewport.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_route_execution_reply_test.mjs`, `cmd/theora/console_route_project_row_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console/console.js.d/20-viewport.js`, `cmd/theora/console/views.js.d/16-board.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - deps: 없음.

   brief:
   - 왜: 전체 시작·일시정지가 같은 상태에서 나오는데 두 버튼으로 그려진다. 그래서 프로젝트 행에서는 일시정지가 공통 접기의 두 번째 `⋯`로 들어가 메뉴가 둘이 된다.
   - 무엇을: 범위 Task가 모두 켜짐이면 ⏸, 아니면 ▶인 버튼 하나로 바꾸고, 프로젝트 행은 데스크톱·터치 모두 프로젝트 메뉴 `⋯` 하나만 둔다.
   - 어떻게: `bulkTarget`이 `sourceViews` 범위 행과 기존 `groupOn`·`groupExcluded`로 `execution_next`를 정한다. `bulkExecution`은 요청 중 동작 또는 그 값으로 버튼 하나를 그린다. `touchRows` 선택자에서 프로젝트 행·Goal 묶음 실행 칸을 뺀다.
