# 표 머리에서 정렬하고 값 목록으로 거른다 (table-sort-filter)

Task 보드(상태별·Goal별)와 작업 이력의 표 머리를 눌러 정렬하고, 머리의 필터 버튼으로 그 열의 값 목록을 열어 입력으로 좁히며 골라 거른다. 지금은 작업 이력만 머리 정렬이 있고, 거르기는 화면 전체의 프로젝트 선택과 검색칸뿐이다.

이 파일이 이 Goal의 설계 정본이다. `wait-group`(G-220)의 화면 상태와 `paused-in-running`의 묶음(실행 중 → 막힘 → 대기) 위에서 바꾼다.

## 0. 결과

사용자 결정(2026-10-19):
- 대상 표: Task 보드 상태별, Task 보드 Goal별, 작업 이력.
- 상태별 보드에서 정렬해도 묶음은 그대로 두고 묶음 안에서만 정렬한다.
- 열 필터는 autocomplete처럼 값 목록이 뜨고, 입력하면 목록이 좁혀진다. 단, `진행`·`상태`처럼 정해진 값만 있는 열은 입력칸 없이 옵션을 미리 박은 목록이다.
- 정렬·열 필터 상태는 기억하지 않는다(새로고침하면 기본으로 돌아간다).
- 상태별의 `진행` 열도 정렬·거르기 대상이다. 예: 일시정지한 Task만 보기.

결과(착륙 뒤 참이어야 하는 것):
1. 정렬할 수 있는 머리(버튼, `aria-sort`):
   - 상태별: `ID`·`제목`·`Goal`·`진행`. 기본은 `ID` 오름차순(지금의 Task seq 순)이고 묶음 순서는 바뀌지 않는다.
   - Goal별: `ID`·`제목`·`상태`. Goal 묶음 순서는 바뀌지 않고 각 Goal 안 Task만 정렬한다. 기본은 `ID` 오름차순. `상태` 정렬은 가나다가 아니라 화면 상태 순서(실행 중 → 일시정지 → 막힘 → 대기 → 완료 → 닫힘)다.
   - 작업 이력: 정렬 가능 열·기본 방향·동률 규칙은 지금 그대로다(`Goal`·`제목` 기본 오름차순, `시도`·`완료` 기본 내림차순, 동률은 출처→Goal→Task). 바뀌는 것은 결과 5의 기억 방식뿐이다.
   - 보드(상태별·Goal별)에서 활성 머리를 다시 누르면 방향을 뒤집고, 다른 머리를 누르면 오름차순으로 바뀐다. `ID`는 Task seq(행의 `T-n`), `Goal`은 Goal seq(`G-n`) 다음 Task seq, `제목`은 문자열 다음 Task seq, `상태`는 위 순서 다음 Task seq, `진행`은 결과 2a의 진행 값 순서 다음 Task seq로 비교한다.
2. 거를 수 있는 열: 상태별의 `Goal`·`진행`, Goal별의 `상태`, 작업 이력의 `Goal`. 이 머리에는 라벨 옆에 `filter` 아이콘 버튼이 있다. ID·제목은 지금 검색칸이 맡는다.
2a. `진행` 열은 행마다 문장(힌트)이 다르므로 정렬·거르기는 문장이 아니라 **진행 값**을 쓴다. 진행 값은 지금 힌트를 고르는 분기에서 함께 정한다(예외는 일시정지 하나).
   - 실행 선택 자료가 있는 행(`executionHint` 분기): `stopping` → `일시정지 중`, `active` → 단계 이름(`stageName(stage)`, 단계가 없으면 `실행 중`), `blocked` → `막힘`, 그다음 `status`가 `paused`면 `일시정지`, `waits` → `파일 대기`, `pending` → `선행 대기`, 선택됨 → `실행 대기`, 선택 안 됨 → `시작 대기`. 일시정지를 `waits`보다 먼저 보는 것이 유일한 예외다: 지금 일시정지한 행에 파일 대기가 겹치면 힌트는 `파일 대기: …`이지만 진행 값은 `일시정지`여서 "일시정지만 보기"에 빠지지 않는다. 힌트 문장은 그대로 둔다.
   - 실행 선택 자료가 없는 행(`taskHint` 분기): `Goal 종료됨 · …` → `Goal 종료됨`, `멈춤 · …` → `멈춤`, `blocked` → `막힘`, `running` → 단계 이름(단계가 없으면 `단계 대기`), `pending` → `선행 대기`, `ready`+`waits` → `파일 대기`, 나머지(빈 힌트) → `없음`(목록에는 `(없음)`).
   - 고정 옵션과 정렬 순서는 아래 세 갈래 순서 그대로다. 단계는 attempt 흐름 순서다.
     - 실행: `준비`(prepare) → `구현` → `후보 기록`(capture) → `Gate` → `검토` → `병합` → `Goal 리뷰` → 그 밖의 단계(나타날 때만, `stageNames` 이름, 가나다순) → `실행 중` → `단계 대기`
     - 멈춤: `일시정지 중` → `일시정지` → `멈춤` → `막힘` → `Goal 종료됨`
     - 대기: `파일 대기` → `선행 대기` → `실행 대기` → `시작 대기` → `없음`
   - 진행 열에 보이는 문장은 바꾸지 않는다.
3. 필터 버튼을 누르면 머리 아래에 목록 창이 뜬다. 목록 창은 열 종류에 따라 두 가지다.
   - **열린 값 열**(`Goal`, 상태별·작업 이력): 맨 위 입력칸(`role="combobox"`, `aria-autocomplete="list"`)에 포커스가 가고, 아래 목록(`role="listbox"`, 다중 선택)에 지금 행에 있는 값이 개수와 함께 나온다. 입력하면 목록이 대소문자 무시 부분 일치로 좁혀진다.
   - **정해진 값 열**(상태별 `진행`, Goal별 `상태`): 입력칸이 없고 목록(`role="listbox"`, 다중 선택)에 포커스가 간다. 옵션은 미리 정해진 전체 목록이 고정 순서로 늘 나온다: `진행`은 결과 2a의 세 갈래(갈래 이름을 목록 안 작은 머리로 보인다), `상태`는 `실행 중 → 일시정지 → 막힘 → 대기 → 완료 → 닫힘`. 지금 행에 없는 옵션도 개수 0으로 흐리게 보이며 고를 수 있다(2a의 "그 밖의 단계"만 행에 있을 때 나타난다).
   - 개수는 프로젝트 선택·검색·다른 열 필터를 적용한 행에서 센다(이 열 자신의 필터는 빼고 센다). 두 목록 모두 위·아래 화살표로 옮기고 Enter·Space로 체크를 바꾼다. 마우스로 눌러도 체크가 바뀐다. 체크하면 표가 바로 거른다.
   - 목록 창 아래에 `지우기`(이 열 필터 해제)가 있다. Esc·바깥 누름으로 닫히고 포커스는 필터 버튼으로 돌아간다.
   - 고른 값이 있으면 필터 아이콘이 강조(`--accent`)되고 aria-label에 고른 개수가 들어간다.
   - 열린 값 열에서 데이터 갱신으로 고른 값이 행에서 사라져도 그 옵션과 체크는 남고 개수 0으로 보인다.
4. 거른 결과가 비면 지금 빈 상태(`일치하는 Task가 없습니다.` + `필터 지우기`)를 쓰고, `필터 지우기`는 검색어와 열 필터를 함께 지운다.
5. 세 표의 정렬·열 필터는 페이지 메모리에만 둔다. 데이터 갱신(SSE)·보기 전환·상세 열고 닫기·작업 이력 페이지 이동에는 남고, 새로고침·프로젝트 선택 변경이면 기본으로 돌아간다. URL·localStorage에 쓰지 않는다. 작업 이력의 정렬·Goal 필터는 API 요청에는 싣지만 주소창 URL에는 쓰지 않는다(지금 URL의 `sort`·`dir`은 쓰지도 읽지도 않는다).
6. 작업 이력은 서버가 페이지를 나누므로 Goal 필터도 서버에서 건다. `/api/project-done`은 `goal` 값(여러 개, 출처/Goal 키)을 받아 검색과 함께 전체 완료 집합에 먼저 적용하고, 정렬·페이지는 그 뒤에 한다. 응답의 `goal_options`는 검색만 적용한 전체 완료 집합의 Goal 값·표시 이름·개수다(현재 페이지가 아니다).

확인: 착륙 뒤 운영자가 상태별·Goal별·작업 이력에서 머리 정렬과 열 필터(입력으로 좁히기, 여러 개 고르기, 지우기, Esc)를 1440×900으로 캡처하고 키보드만으로 한 번 고른다. 자동 검사로 대신하지 않는다.

## 1. 부족한 것

- 1-0 `views.js` `taskHint`·`executionHint`는 문장만 내고 분류 값이 없다. 진행 열로 정렬·거를 기준이 없다.
- 1-1 `table.js` `columnHead`가 작업 이력(`done`)에서만 정렬 버튼을 그리고 필터 버튼은 없다. 정렬 상태 인자 `order`는 작업 이력 전용이다.
- 1-2 `console.js` `board()`는 묶음 안 행을 받은 순서(seq)로만 두고, `goalBoard()`는 Goal 안 행을 `seq`로 고정 정렬한다. 열 필터 상태가 없다.
- 1-3 `console.js`의 `data-clear-filter` 처리기는 검색어만 지운다.
- 1-4 `console_project_data.go` `consoleProjectQuery`·`consoleProjectDonePage`가 Goal 필터를 받지 않고 `goal_options`를 내보내지 않는다.
- 1-5 `console.js`가 작업 이력 정렬을 주소 URL의 `sort`·`dir`에 쓰고(`listPath`) 읽는다(`route`).
- 1-6 기준 문서에 표 머리 필터와 목록 창 규칙이 없다. `docs/core/uiux-principles.md` 원칙 11은 필터·정렬을 새로고침 뒤에도 지키라고 하고 18-console 작업 이력 절은 정렬을 URL로 지킨다고 하는데, 사용자 결정으로 표 정렬·열 필터는 기억하지 않는다.

## 2. 변경

- `table.js`: 머리 그리기가 화면별 정렬 가능 열과 필터 가능 열 목록을 받아 정렬 버튼(`data-sort`)과 필터 버튼(`data-column-filter`)을 그린다. 작업 이력의 기존 `data-done-sort`·`done-sort` 마크업은 같은 머리 함수로 합친다(중복 두지 않음). 비교 규칙은 합치지 않는다: 보드는 결과 1의 클라이언트 비교, 작업 이력은 지금 서버 비교. 목록 창 마크업도 한 함수이며 입력칸 유무와 옵션 출처(행에서 모음 / 고정 목록)만 인자로 다르다.
- `views.js`: `taskHint`·`executionHint`를 진행 값과 문장을 함께 내는 한 함수로 바꾼다. 행 힌트는 그 문장을, 정렬·필터는 그 값을 쓴다(분기를 두 벌 두지 않는다).
- `console.js`: 보드 정렬·열 필터 상태(`state` 메모리, 화면 키별)와 비교 함수 하나. `board()`는 묶음을 정한 뒤 묶음 안에서, `goalBoard()`는 Goal 안에서 같은 비교 함수로 정렬하고 같은 거름 함수로 거른다. 목록 창 열기·입력 좁히기·키보드·닫기, `필터 지우기`의 열 필터 해제, 프로젝트 변경 시 초기화. 작업 이력은 Goal 필터를 API 요청에 더하고 `goal_options`로 목록을 채운다.
- `console_project_data.go`: `goal` 쿼리 값을 검증해 검색과 함께 적용, `goal_options` 계산.
- `console.css`: 머리 필터 버튼·강조, 목록 창(메뉴와 같은 표면·그림자 토큰).
- 문서:
  - `docs/core/design/18-console.md`: Task 1은 §18.5(상태별·Goal별 정렬 가능 열, 필터 열, 메모리만)와 작업 이력 절의 정렬 기억 문장(URL → 페이지 메모리). Task 2는 작업 이력 절(Goal 필터, 서버 적용 순서, URL에 쓰지 않음)과 API 표의 `/api/project-done`(`goal` 입력, `goal_options` 출력).
  - `docs/core/ui-design-standard.md`: 표 머리 정렬 버튼·필터 버튼과 목록 창 규칙: 열린 값 열은 입력칸 + 다중 선택 목록, 정해진 값 열은 고정 옵션 목록(갈래 머리, 개수 0 흐림), 공통으로 개수·지우기·키보드.
  - `docs/core/uiux-principles.md` 원칙 11: 표 머리 정렬·열 필터는 페이지를 새로 읽기 전까지만 지키고 새로고침하면 기본으로 돌아간다는 예외.

## 3. 하지 않는 것

- 검색칸·프로젝트 선택·작업 이력 Goal별/Task별 보기 전환은 바꾸지 않는다.
- 그래프 보기에는 머리가 없으므로 넣지 않는다. 시도·Commit·완료 열 필터는 두지 않는다. 진행 열 문장 자체는 바꾸지 않는다.
- 정렬·필터를 저장하지 않는다(사용자 결정).
- 새 테스트 파일·함수를 더하지 않는다. 기존 표 검사(`console_board_columns_test.mjs`, `console_project_route_test.mjs`, 작업 이력 Go 검사)의 fixture에 정렬·필터 단언을 더하는 것까지 한다(전체 화면 조합 행렬은 만들지 않는다). 전체 검사는 gate가 한다.

## 4. Task

1. **`board-sort-filter` — Task 보드 상태별·Goal별 표 머리 정렬과 열 필터** (production 약 150~230줄 + 문서). 읽기: 이 설계 §0~3, G-220 설계 `docs/design/wait-group.md`, `docs/design/paused-in-running.md`, `docs/core/design/18-console.md` §18.5, `docs/core/ui-design-standard.md` 표·메뉴 절, `docs/core/uiux-principles.md` 원칙 11, DESIGN §3(§3.5). 코드: `cmd/theora/console/table.js`(`columnHead`, `tableFrame`), `cmd/theora/console/console.js`(`board`, `goalBoard`, `data-clear-filter`, 작업 이력 정렬 처리기), `cmd/theora/console/views.js`(`goalTaskRow`, `taskMatches`, `taskHint`, `executionHint`, `stageNames`), `cmd/theora/console/console.css`. 완료 조건: §0 결과 1~5(2a 포함)(작업 이력 Goal 필터 제외, 작업 이력 정렬의 URL 제거 포함)와 표 머리 공통 함수(작업 이력 정렬 마크업 합침 포함), 18-console §18.5·표준·원칙 11 문서 반영, gate 통과. 리뷰 전 필수 검사는 `go test ./cmd/theora -run Console -count=1`이다. 변경 허용 경로: `cmd/theora/console/`, `cmd/theora/console_`(접두어, 테스트 포함), `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/table.js`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`. deps: `paused-in-running/paused-in-running`.
2. **`done-goal-filter` — 작업 이력 Goal 열 필터** (production 약 50~90줄 + 문서). 읽기: 이 설계 §0(특히 2·3·5·6)~3, `docs/core/design/18-console.md` 작업 이력 절·API 표, DESIGN §3(§3.5). 코드: `cmd/theora/console_project_data.go`(`consoleProjectQuery`, `consoleProjectDonePage`), `cmd/theora/console/console.js`(작업 이력 요청·그리기), `cmd/theora/console/views.js`(`doneTable`), Task 1이 만든 표 머리·목록 창 함수. 완료 조건: §0 결과 2~6의 작업 이력 부분과 18-console 작업 이력 절·API 표 반영, gate 통과. 리뷰 전 필수 검사는 `go test ./cmd/theora -run Console -count=1`이다. 변경 허용 경로: `cmd/theora/console/`, `cmd/theora/console_`(접두어, 테스트 포함), `docs/core/design/18-console.md`. touches: `cmd/theora/console_project_data.go`, `cmd/theora/console_project_data_contract_test.go`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`. deps: `board-sort-filter`.
