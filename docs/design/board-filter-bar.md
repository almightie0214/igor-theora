# Task 보드·완료 필터를 표 위 한 줄로 옮긴다 (board-filter-bar)

Task 보드·완료 화면의 필터(프로젝트 선택·보기 버튼·검색)를 위쪽 막대에서 빼서 표 바로 위 한 줄에 둔다. 쓰지 않는 Goal 선택은 없앤다. 위쪽 막대는 제목·상태 카운터·운영 버튼 한 줄로 돌아간다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16, Task 보드 스크린샷 1장).** "UI가 많이 이상해졌어. 상단을 두줄로 할거면 차라리 프로젝트~검색까지를 아래로 내리는게 맞지. 모든 goal 은 필요없으니 지우는게 낫겠어. 그리고 저건 '필터링' 이니까, 상단 헤더가 아니라 테이블 위쪽에 놓는게 바람직할것 같고."

**관측 (main f429d96b, 운영자 스크린샷 2000px 폭).** `index.html:35`의 `#filters`가 위쪽 막대 `<header>` 안에 있고 순서는 프로젝트 선택 `#project-filter` → 보기 버튼 `#page-tools` → 검색 `#search` → Goal 선택 `#goal-filter`다. CSS `#filters{flex:1 1 900px}`(`console.css:9`)가 막대 폭을 먼저 차지해서 2000px 폭에서도 `#top-right`(CLI status·테마·종·실행 제어)가 둘째 줄로 밀린다. 필터는 `screen`이 `tasks`·`done`일 때만 보인다(`console.js:139-149`). Goal 선택 값은 `state.goalFilter`와 URL `goal`에만 쓰인다(`console.js:15,95-96,130,453,540,581-586,1642-1643`, `views.js` `graphNodes`·`graphGroups`·`boardGraph`의 `goal` 인자). Goal 선택 말고 `goal=`을 새로 만드는 곳은 없다. 상세 주소(`taskAddress`, `console.js:25`)는 목록 조회값을 그대로 복사하므로 `goal`도 따라간다. 표 머리는 sticky가 아니다(`console.css:11`). 900px 미만에서 `#content` 좌우 여백은 12px이고 상세 패널은 `z-index:6` 전체 덮개가 된다(`console.css:19`).

**바뀐 뒤.**
- 위쪽 막대: 제목, 상태 카운터와 `완료 n →`, 오른쪽 `#top-right`. Task 보드·완료에서 필터가 없다. 1440px 이상에서 한 줄이다. 좁은 화면에서 줄바꿈·60vh 스크롤 규칙(§17.24-2)은 그대로다.
- 필터 줄 `#filters`: `#content-wrap`의 첫 자식으로 `#content` 바로 위에 있고, 순서는 프로젝트 선택 → 보기 버튼 → 검색(기본 320px)이다. 표 영역 폭만 쓰며 상세 패널(`#detail`·`#page-detail`) 아래로 뻗지 않는다. `#content-wrap`을 스크롤해도 맨 위에 붙어 있다(`position:sticky;top:0`, 배경 `var(--bg)`, 표 머리보다 위). 좌우 여백은 `#content`와 같다(기본 16px, 900px 미만 12px). 쌓임 순서는 표 내용보다 위, 좁은 화면의 상세 덮개(`z-index:6`)보다 아래다. 좁은 화면에서 상세를 열면 덮개가 필터 줄을 가리고, 닫으면 다시 쓸 수 있다. 공간이 부족하면 줄바꿈하며 입력 폭은 줄 안에 제한한다. `tasks`·`done`이 아니면 숨긴다(지금과 같음).
- 보드의 `#page-tools`(보기 버튼)는 지금처럼 `tasks`·`done`에서 검색 앞, 그 밖의 화면(프로젝트·사용량)에서는 위쪽 막대의 `#page-summary` 앞에 둔다.
- Goal 선택 `#goal-filter`, `state.goalFilter`, URL의 `goal` 조회값(목록 주소와 상세 주소 모두), `views.js` 그래프 함수의 `goal` 인자를 지운다. 예전 `?goal=` 주소로 열면 값은 무시하고 전체를 보인다. 프로젝트 선택을 바꾸면 페이지 1로 가는 동작은 그대로다.
- 바뀌지 않는 것: 필터·검색의 동작과 URL `project`·`q`·`view`·`page`, 보기 버튼 종류, 상세 패널, 토스트 위치(위쪽 막대 아래), 프로젝트·사용량·설정 화면의 위쪽 막대.

**확인 방법.**
1. 테스트: 2절의 완료 조건.
2. 착륙 뒤 운영 확인(운영 세션, UI 교체 뒤): Task 보드·완료를 1440×900·2000×900·390×844에서 열어 위쪽 막대가 넓은 폭에서 한 줄이고, 필터 줄이 표 바로 위에 있으며, 표를 스크롤해도 필터 줄이 남는지, Task 상세를 열었을 때 필터 줄이 표 영역 안에 있는지 스크린샷으로 확인해 운영자에게 보낸다.

## 1. 부족한 것

1. `index.html`의 `#filters`가 `<header>` 안에 있고 `#goal-filter`를 포함한다.
2. `console.css`의 `#filters`·`#goal-filter` 규칙이 위쪽 막대 기준이다(`flex:1 1 900px`). 표 위 sticky 줄 규칙이 없다.
3. `console.js`의 `state.goalFilter`·URL `goal`·Goal 선택 렌더와 `onchange`, 보드·Goal별·그래프의 Goal 거르기, `views.js` 그래프 함수의 `goal` 인자가 남는다.
4. 기존 테스트가 header 안 배치와 Goal 선택을 본다: `console_polish_test.go:63`, `console_shell_test.go:287-291,482-488,511,516-517`, `console_nav_test.go:33`(`$('goal-filter').hidden`), `console_project_route_test.mjs:157-160`, `console_graph_test.mjs`·`console_graph_route_test.go`(그래프 함수 인자), `console_toggle_place_test.go:37,48,55`(그래프 호출의 Goal 인자·거르기 식·export 시그니처).
5. 현행 설계 문서가 위쪽 막대 안 필터와 Goal 선택을 정한다: `docs/core/design/17-24-console-layout.md:22`(위쪽 막대)·`:27`(보기 전환 사이 Goal 필터 유지), `docs/core/design/17-11-console.md:65`(필터)·`:184`(URL `goal`). 과거 기록(`docs/design/toggle-in-place.md` 등)은 고치지 않는다.

## 2. Task

### filter-bar — 필터를 표 위로 옮기고 Goal 선택을 없앤다

읽을 것: 본 설계 §0~1, DESIGN §17.24-2(`docs/core/design/17-24-console-layout.md`), §17.11의 필터 문단과 프로젝트 탐색 문단(`docs/core/design/17-11-console.md:65,184`).

새 dependency·API·서버 변경 없이 콘솔 정적 파일과 테스트·문서만 고친다. 생산 변경 예상 약 30~60줄(대부분 삭제). 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/console/index.html`
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console/views.js`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_shell_test.go`
- `cmd/theora/console_nav_test.go`
- `cmd/theora/console_board_views_test.go`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_graph_test.mjs`
- `cmd/theora/console_graph_route_test.go`
- `cmd/theora/console_toggle_place_test.go`
- `docs/core/design/17-24-console-layout.md`
- `docs/core/design/17-11-console.md`

touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `docs/core/design/17-24-console-layout.md`, `docs/core/design/17-11-console.md`. deps: 없음.

완료 조건:
- `console_project_route_test.mjs`(실제 `console.js` 실행)에서:
  - `#goal-filter`가 문서에 없다.
  - `#filters`의 부모가 `#content-wrap`이고 다음 형제가 `#content`이며 `<header>` 안에 없다. 자식 순서가 `#project-filter` → `#page-tools` → `#search`다(`/tasks`·`/done` 모두).
  - `/tasks?goal=B/g`로 열면 A·B 프로젝트 Task가 모두 보이고, 프로젝트 선택을 바꾼 뒤와 Task를 열어 생긴 상세 주소에 `goal`이 없다.
  - `/projects`에서 `#filters`가 숨고 `#page-tools`의 부모가 `<header>`다.
- `console_shell_test.go`의 CSS 검사: `#filters` 규칙에 `position:sticky`·`top:0`·`flex-wrap:wrap`·`min-width:0`·`max-width:100%`가 있고 `flex:1 1 900px`이 없다. `#goal-filter` 규칙이 없다. 브라우저 검사의 `header()`는 검색이 `#filters` 안에 있고 `#filters`가 위쪽 막대 아래·표 위에 있는지, 검색 폭이 `#filters`의 안쪽 폭(좌우 padding 제외)과 320px 중 작은 값인지를 본다.
- `console.js`·`views.js`·`index.html`에 `goalFilter`·`goal-filter`가 남지 않는다.
- §1의 4번 기존 테스트를 새 배치에 맞춘다. 문자열 검사만으로 배치 검증을 대신하지 않는다.
- §1의 5번 문서를 0절에 맞춘다.
- 실제 화면 렌더 확인은 구현 Task의 완료 조건이 아니다. 착륙 뒤 운영 세션이 0절 확인 방법 2로 한다.

brief — 왜: 필터가 위쪽 막대 폭을 먼저 차지해 운영 버튼이 둘째 줄로 밀리고, 쓰지 않는 Goal 선택이 자리를 먹는다. 무엇을: 필터(프로젝트·보기·검색)를 표 바로 위 sticky 한 줄로 옮기고 Goal 선택을 없앤다. 어떻게: 콘솔 정적 파일에서 `#filters`를 `#content-wrap` 첫 자식으로 옮기고 `goalFilter` 경로를 지운 뒤 실제 JS 실행 테스트로 배치를 확인한다.

## 3. 이 Goal 밖

- 프로젝트·사용량·설정 화면의 위쪽 막대 배치.
- 완료 화면 전용 필터 추가.
