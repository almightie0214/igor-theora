# 진행 열 정렬·필터를 실행 중·일시정지·막힘·대기 네 값으로 줄인다 (progress-filter-status)

`table-sort-filter`(G-222)는 상태별 `진행` 열의 정렬·필터에 단계·대기 이유까지 나눈 진행 값(실행·멈춤·대기 세 갈래, 20개 남짓)을 넣었다. 사용자가 원한 것은 실행 중 묶음에 섞인 실행 중 Task와 일시정지한 Task를 나눠 보는 것뿐이다. 진행 열의 정렬·필터 값을 행의 화면 상태 네 개로 줄이고, 그 때문에 생긴 진행 값 장치를 지운다.

이 파일이 이 Goal의 설계 정본이다. `wait-group`(화면 상태), `paused-in-running`(일시정지는 실행 중 묶음), `table-sort-filter`(표 머리 정렬·목록 창) 위에서 바꾼다.

## 0. 결과

사용자 검토(2026-10-19, G-222 착륙 직후): "과하다. 일시정지도 실행 중에 들어 있으니 실행 중인지 일시정지인지 필터링하고 싶었던 것뿐이다. 준비·구현 같은 상세 진행을 필터링하고 싶었던 건 아니다."

결과(착륙 뒤 참이어야 하는 것):
1. 상태별 `진행` 열의 정렬·필터 값은 그 행의 화면 상태(`taskStatus`)다: `실행 중`·`일시정지`·`막힘`·`대기`.
2. `진행` 필터 목록 창은 입력칸 없는 고정 옵션 목록이고 옵션은 `실행 중 → 일시정지 → 막힘 → 대기` 네 개뿐이다. 갈래 머리는 없다. 지금 행에 없는 옵션은 지금처럼 개수 0으로 흐리게 보이며 고를 수 있다.
3. `진행` 정렬은 `실행 중 → 일시정지 → 막힘 → 대기` 순서 다음 Task seq로 비교한다(Goal별 `상태` 정렬과 같은 순서 목록을 쓴다).
4. 진행 열에 보이는 문장(힌트)은 바꾸지 않는다. Goal별 `상태` 필터·정렬, Goal 열 필터, 작업 이력은 바꾸지 않는다.
5. 단계·대기 이유를 분류하던 진행 값 장치는 남지 않는다: `progressGroups`, 힌트 함수가 함께 내던 분류 값(`taskProgress(...).value`와 `result(value,text)`), 그것을 쓰는 정렬·목록 창 분기, 목록 창의 갈래 렌더링(`table.js` `columnFilter`의 `groups` 인자)과 그 전용 스타일(`console.css` `.column-group`). 힌트 함수는 문장만 낸다. 일시정지 행에 파일 대기가 겹칠 때 문장이 `파일 대기: …`인 것은 그대로다(G-222 이전과 같다).

확인: 착륙 뒤 운영자가 상태별 보드에서 실행 중 Task 하나를 일시정지하고 진행 필터로 `일시정지`만 골라 그 행만 남는지 1440×900으로 캡처한다. 자동 검사로 대신하지 않는다.

## 1. 부족한 것

- 1-1 `views.js`: `progressGroups`가 단계 흐름·멈춤·대기 세 갈래 목록을 만들고, 힌트 함수(`taskProgress`)가 `{value,text}`를 내며 분류 값을 계산한다.
- 1-2 `console.js`: `boardProgress`가 그 분류 값을 쓰고, `columnValue`·`columnLabel`·정렬(`sort==='stage'`)·목록 창(`menu.column==='stage'`의 갈래·고정 목록)이 진행 값 전용 분기를 둔다.
- 1-2a `table.js` `columnFilter`가 진행 열 전용 `groups`(갈래 머리)를 그리고 `console.css`에 `.column-group` 스타일이 있다.
- 1-3 기준 문서가 진행 값을 적는다: `docs/core/design/18-console.md` §18.5의 진행 정렬·필터 문장(갈래 머리, 진행 값 분기 문단), `docs/core/ui-design-standard.md` 열 필터 목록 창 항목의 진행 갈래 부분과 "문장과 함께 정한 분류 값"·`(없음)` 문장.
- 1-4 `console_board_columns_test.mjs`가 진행 값·갈래 목록·단계 옵션을 고정한다.

## 2. 변경

- 진행 열의 열 값은 `V.taskStatus(t)`, 표시 이름은 `V.statusName`, 고정 옵션은 `running, paused, blocked, pending`(Goal별 `상태`의 고정 목록 `taskStatuses` 앞부분과 같은 순서)이다. 진행·상태 열이 같은 값·비교·목록 경로를 쓰고 진행 전용 분기를 두지 않는다.
- `progressGroups`를 지우고 힌트 함수는 문장만 돌려준다(G-222 이전 `taskHint`·`executionHint` 모양). 행 그리기 호출부를 맞춘다.
- `columnFilter`의 `groups` 인자와 갈래 렌더링, `.column-group` 스타일을 지운다.
- 문서: §18.5 진행 정렬·필터 문장을 결과 1~3대로 고치고 진행 값 분기 문단을 지운다. 표준의 목록 창 항목에서 진행 갈래 머리와 "문장과 함께 정한 분류 값"·`(없음)` 문장을 지우고 진행 열은 화면 상태 네 값이라고 적는다.

## 3. 하지 않는 것

- 표 머리 정렬·필터 구조, Goal 열 autocomplete, 작업 이력 Goal 필터, 묶음 순서는 바꾸지 않는다.
- 새 테스트 함수를 더하지 않는다. 진행 값·갈래·단계 옵션을 고정한 기존 단언은 결과 1~3의 네 옵션·순서로 바꾸고, 힌트 문장 단언은 문장만 확인하게 줄인다(DESIGN §3.5). 전체 검사는 gate가 한다.

## 4. Task

1. **`progress-filter-status` — 진행 열 정렬·필터를 실행 중·일시정지·막힘·대기 네 값으로 줄인다** (production 순감소 예상 + 문서). 읽기: 이 설계 §0~3, `docs/design/table-sort-filter.md` §0 결과 1~3, `docs/core/design/18-console.md` §18.5, `docs/core/ui-design-standard.md` 열 필터 목록 창 문장, DESIGN §3(§3.5). 코드: `cmd/theora/console/table.js`(`columnFilter`), `cmd/theora/console/console.css`(`.column-group`), `cmd/theora/console/views.js`(`progressGroups`, `taskProgress`·힌트 함수, `taskStatus`, `taskStatuses`, 행 그리기), `cmd/theora/console/console.js`(`boardProgress`, `columnValue`, `columnLabel`, 정렬 비교, 목록 창 옵션). 부족한 것: 1-1~1-4(1-2a 포함). 완료 조건: §0 결과 1~5가 코드와 문서에 반영되고 진행 값 장치가 남지 않으며, 옛 값을 고정한 기존 테스트가 새 값으로 바뀌어 gate가 통과한다. 리뷰 전 필수 검사는 `go test ./cmd/theora -run Console -count=1`이다. 변경 허용 경로: `cmd/theora/console/`, `cmd/theora/console_`(접두어, 테스트 포함), `docs/core/ui-design-standard.md`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/table.js`, `cmd/theora/console/console.css`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/ui-design-standard.md`, `docs/core/design/18-console.md`. deps: 없음.
