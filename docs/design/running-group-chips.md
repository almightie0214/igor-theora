# 실행 중 묶음 머리의 칩으로 실행 중·일시정지를 나눠 본다 (running-group-chips)

Task 보드 상태별에서 상태가 섞이는 묶음은 실행 중(running + paused) 하나뿐이다. 막힘·대기 묶음은 모두 한 상태다. 그래서 실행 중인 것과 일시정지한 것을 나눠 보는 조작을 표 전체 머리의 `진행` 필터가 아니라 실행 중 묶음 머리에 둔다. 표 머리의 `진행` 정렬·필터는 지운다.

이 파일이 이 Goal의 설계 정본이다. `paused-in-running`(일시정지는 실행 중 묶음), `table-sort-filter`·`progress-filter-status`(표 머리 정렬·필터) 위에서 바꾼다.

## 0. 결과

사용자 검토(2026-10-19, G-223 착륙 뒤): 전체 머리 말고 각 묶음에서 거르고 싶다. 섞이는 묶음이 실행 중뿐이므로 그 묶음 머리에 칩 두 개를 두고, 진행 열 머리 필터·정렬은 지우기로 했다.

결과(착륙 뒤 참이어야 하는 것):
1. 실행 중 묶음 머리에 묶음 접기 버튼과 나란히 칩 버튼 두 개가 있다: `실행 중 n`, `일시정지 n`. n은 그 묶음에 들어온 행(프로젝트·검색·Goal 열 필터 적용 뒤) 중 화면 상태가 각각 running·paused인 수다. 칩은 묶음에 일시정지 행이 하나 이상 있거나 칩 하나가 눌려 있을 때만 보인다.
2. 칩은 하나만 고르는 토글이다(`aria-pressed`). 칩을 누르면 실행 중 묶음 안에서 그 상태 행만 보이고, 눌린 칩을 다시 누르면 풀린다. 다른 칩을 누르면 그쪽으로 바뀐다. 막힘·대기 묶음과 헤더 상태 요약 숫자는 영향받지 않는다. 묶음 머리 숫자는 지금처럼 묶음 전체 행 수다.
3. 칩이 눌린 채 그 상태 행이 0개가 되어도 묶음과 칩은 남고(칩 개수 0), 칩을 풀면 다시 보인다. 묶음이 접혀 있어도 칩은 누를 수 있고 접힘은 바꾸지 않는다.
3a. 칩을 누르거나 SSE 갱신으로 묶음 머리가 다시 그려져도 포커스가 칩에 있었으면 같은 칩(`running`/`paused`)으로 돌아간다. 그 칩이 사라졌으면(결과 1의 표시 조건이 풀림) 같은 묶음의 접기 버튼으로 간다. 묶음까지 숨겨졌으면(빈 묶음) 보이는 다음 묶음의 접기 버튼, 없으면 표 스크롤 영역(`.table-scroll`)으로 간다.
4. 칩 선택은 다른 보드 정렬·필터처럼 페이지 메모리에만 둔다: SSE 갱신·보기 전환·상세 열고 닫기에는 남고 새로고침·프로젝트 선택 변경이면 풀린다. 빈 상태의 `필터 지우기`도 칩 선택을 푼다.
5. 상태별 표 머리의 `진행`은 정렬 버튼도 필터 버튼도 없는 일반 머리다. 상태별 정렬 가능 열은 `ID·제목·Goal`, 필터 가능 열은 `Goal`이다. 진행 열 필터 상태와 진행 정렬 분기는 코드에 남지 않는다. Goal별 `상태` 정렬·필터, Goal 열 필터, 작업 이력은 바꾸지 않는다.

확인: 착륙 뒤 운영자가 실행 중 Task 하나를 일시정지하고 실행 중 묶음 머리의 `일시정지` 칩을 눌러 그 행만 남는지, 막힘·대기 묶음이 그대로인지 1440×900으로 캡처한다. 자동 검사로 대신하지 않는다.

## 1. 부족한 것

- 1-1 `views.js` `groupRow`는 묶음 접기 버튼 하나만 그린다. 칩 자리가 없다.
- 1-2 `console.js` `board()`는 묶음 머리를 `innerHTML`로 다시 그린 뒤 접기 버튼(`data-group`)과 실행 명령만 포커스를 되돌린다. 실행 중 묶음 안을 상태로 거르는 상태가 없고, 진행 열 거르기는 `columnMatches`의 `filters.stage`로 모든 묶음에 걸린다. 정렬 비교에 `stage` 분기가 있다.
- 1-3 `table.js` `sortColumns.board`·`filterColumns.board`에 `stage`가 있다.
- 1-4 기준 문서: `docs/core/design/18-console.md` §18.5의 상태별 정렬·필터 문장이 진행 정렬·필터를 적는다. `docs/core/ui-design-standard.md` 열 필터 목록 창 항목이 진행을 정해진 값 열로 적는다.

## 2. 변경

- `groupRow`: 실행 중 묶음일 때 칩 두 개를 접기 버튼의 형제 버튼으로 그린다(버튼 안에 버튼을 넣지 않는다). 칩 모양은 표준의 칩·토글 규칙을 따르고 눌림은 `--accent-soft` 배경이다.
- `console.js`: 칩 선택(`''|'running'|'paused'`) 하나를 보드 페이지 메모리에 두고, `board()`가 실행 중 묶음 행에만 적용한다. 칩 클릭 처리, `필터 지우기`와 프로젝트 변경 시 초기화, 결과 3a의 포커스 복원(`board()`의 기존 포커스 기억·복원에 칩 키를 더한다). 진행 열의 `filters.stage`·정렬 `stage` 분기는 지운다(Goal별 `status`는 그대로).
- `table.js`: 상태별 정렬·필터 열에서 `stage`를 뺀다.
- 문서: §18.5에 실행 중 묶음 칩(결과 1~4)과 상태별 정렬·필터 열 변경(결과 5)을 적고 진행 정렬·필터 문장을 지운다. 표준의 목록 창 항목에서 진행을 빼고(정해진 값 열은 Goal별 상태만), 표 묶음 머리 칩 규칙(결과 1~2의 모양·토글)을 한 줄 더한다.

## 3. 하지 않는 것

- 막힘·대기 묶음에는 칩을 두지 않는다. Goal별 보기의 Goal 묶음 머리도 바꾸지 않는다.
- 진행 열 문장, 묶음 순서, 헤더 상태 요약은 바꾸지 않는다.
- 새 테스트 함수를 더하지 않는다. 진행 열 정렬·필터를 고정한 기존 단언은 결과 5대로 바꾸고, 기존 상태별 fixture에 칩 토글·개수·포커스 복원(같은 칩, 칩이 사라지면 접기 버튼, 묶음이 숨으면 다음 묶음 또는 표 영역) 단언을 더하는 것까지 한다(DESIGN §3.5). 전체 검사는 gate가 한다.

## 4. Task

1. **`running-group-chips` — 실행 중 묶음 머리의 칩으로 실행 중·일시정지를 나눠 본다** (production 약 30~60줄, 진행 열 장치 삭제로 일부 상쇄 + 문서). 읽기: 이 설계 §0~3, `docs/core/design/18-console.md` §18.5, `docs/core/ui-design-standard.md` 칩·토글·열 필터 목록 창 항목, DESIGN §3(§3.5). 코드: `cmd/theora/console/views.js`(`groupRow`), `cmd/theora/console/console.js`(`board`, `columnValue`·`columnMatches`·정렬 비교, `data-clear-filter` 처리기, 프로젝트 변경 초기화, 묶음 클릭 처리), `cmd/theora/console/table.js`(`sortColumns`, `filterColumns`), `cmd/theora/console/console.css`(묶음 머리 칩). 부족한 것: 1-1~1-4. 완료 조건: §0 결과 1~5가 코드와 문서에 반영되고, 옛 값을 고정한 기존 테스트가 새 값으로 바뀌어 gate가 통과한다. 리뷰 전 필수 검사는 `go test ./cmd/theora -run Console -count=1`이다. 변경 허용 경로: `cmd/theora/console/`, `cmd/theora/console_`(접두어, 테스트 포함), `docs/core/ui-design-standard.md`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/table.js`, `cmd/theora/console/console.css`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/ui-design-standard.md`, `docs/core/design/18-console.md`. deps: 없음.
