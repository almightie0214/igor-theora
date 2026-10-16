# 완료 화면을 Goal별 접힘 표와 머리 정렬로 바꾼다 (done-goal-fold)

완료 화면의 `완료순`/`Goal별` 전환을 없애고, Goal 한 줄씩 접힌 표 하나로 보인다. Goal 줄을 열면 그 Goal의 완료 Task가 보이며 여러 Goal을 함께 열 수 있다. 표 머리를 눌러 정렬한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** "완료페이지의 goal 별 테이블의 정렬이 제 멋대로네. 테이블 헤더로 정렬기능 넣어주고, 기본은 goal 별로 닫혀있는 상태. 열면 태스크 보이게끔 해줘. 복수 goal도 열 수 있고. 그렇게 정렬이 가능해지면 '완료순'보다는 'goal/task'별로 보는게 나을거야. 그렇게 수정하자."

**관측 (main 7d1be24c).** `/api/project-done`의 `sort=goal`은 `project + "/" + goal` 문자열 오름차순으로 묶는다(`console_project_data.go` `consoleProjectDoneLess`). 프로젝트 ID와 Goal ID(`console-regroup`, `rebuild-diverged` 같은 이름)의 사전순이라 화면에 보이는 `G-<n>` 순서와 무관하다. 이것이 "제 멋대로"의 원인이다. 그룹 안은 최근 완료순이다. 페이지는 Task 50행 단위라 한 Goal이 두 페이지에 걸친다. 표 머리(`table.js` `tableFrame`)에는 열 너비 조절 손잡이만 있고 정렬이 없다. 보기 전환은 `#page-tools`의 `[data-done-view]` 버튼과 URL `view=done|goals`, `state.doneView`가 맡는다(`console.js:7,15,124,485-490,651,1608-1609`). 보드 Goal별(`goalBoard`, `views.js` `goalGroup`)에는 `data-goal-group` 접기 버튼과 `state.goalFolds`가 이미 있다. 완료 Task 행에는 `goal_seq`·`goal_title`·`closed`·`seq`·`attempt`·`merged_commit`·`updated_at`이 있다(`console_snapshot.go:398`).

**선행.** 이 Goal은 G-189 `console-regroup`이 끝난 뒤(`goal-review` 뒤) 구현한다. 그 Goal에 더해질 `board-columns` Task가 완료 표 열을 `Goal`·`Task`·`Attempt`·`Commit`·`완료`로 바꾸고(`Goal` 칸 = `G-<n>` + Goal 제목, `Task` 칸 = `T-<n>` + Task 제목, 프로젝트명 글자 없음), 표를 영역 폭에 맞춘다. 이 설계는 그 열을 전제로 한다.

**바뀐 뒤.**
- **보기 하나.** 완료 화면에는 보기 버튼이 없다. `[data-done-view]`, `state.doneView`, 완료 목록·완료에서 연 상세 주소의 `view` 조회값을 지운다. 주소를 만드는 `boardAddress`(`console.js:18-23`, 지금 `/done`과 `from=done` 상세에 `view=done`을 넣는다)·`listPath`·`taskAddress`·`applyRoute`(`console.js:124`) 모두에서 지우며, 상세의 `source` 조회값은 그대로 둔다. 예전 `/done?view=goals` 주소로 열면 `view`는 무시한다. 도구 줄은 프로젝트 선택 → 검색이다.
- **Goal 줄.** 완료 Task가 하나 이상인 Goal마다 한 줄이다(closed Goal 포함). 칸: `Goal` = 접기 표시(`▸`/`▾`) + `G-<n>` + Goal 제목(closed면 `closed` 배지), `Task` = `완료 <k>개`(검색 중이면 일치한 수), `Attempt` = 그 Task들의 attempt 합, `Commit` = —, `완료` = 그 Task들의 가장 늦은 완료 시각. 줄 전체가 접기 버튼이다(`data-done-goal="<project>/<goal>"`, `aria-expanded`, Enter·Space·클릭). Goal 줄을 눌러도 상세는 열리지 않는다.
- **접힘.** 처음에는 모든 Goal이 접혀 있다. 열면 바로 아래에 그 Goal의 완료 Task 줄이 보이고 다른 Goal은 그대로다. 여러 Goal을 함께 열 수 있다. 연 Goal 목록(`state.doneOpen`, `<project>/<goal>` 집합)은 정렬·페이지·검색·프로젝트 선택 변경·주기 새로고침·상세 열고 닫기 뒤에도 유지된다. URL·localStorage에는 저장하지 않으므로 새로고침하면 다시 모두 접힌다. 완료에서 연 Task 상세 주소로 직접 들어오면 목록 문맥(project·q·sort·dir·page)은 그대로 두고 그 Task의 출처 포함 Goal 키(`<source>/<goal>`)를 `state.doneOpen`에 한 번 더한다. 그 Goal이 현재 페이지에 있으면 펼쳐 보이고, 없으면(페이지·필터 밖) 다른 Goal을 가져오거나 끼워 넣지 않는다. 사용자가 선택 Task의 Goal을 접어도 상세는 열린 채이며 주기 새로고침이 다시 펼치지 않는다.
- **포커스.** Goal 줄 접기·펼치기, 정렬 버튼, 주기 새로고침으로 표를 다시 그린 뒤 포커스는 같은 Goal 키의 줄 또는 같은 열의 정렬 버튼으로 돌아간다(보드의 `boardFocus`·`focusBoard` 방식, `console.js:520-530`). Space는 페이지를 스크롤하지 않는다. 그래서 키보드로 연달아 접고 펼 수 있다.
- **Task 줄.** 지금 완료 행과 같다(`data-task`, 클릭·Enter로 상세). `Goal` 칸은 비우고 들여쓰기만 한다.
- **머리 정렬.** `Goal`·`Task`·`Attempt`·`완료` 머리가 정렬 버튼이다. `Commit`은 정렬하지 않는다. 정렬 키는 Goal 줄 순서와 열린 Goal 안 Task 줄 순서에 같은 열·방향으로 적용한다.

  | 열 | Goal 줄 키 | Task 줄 키 | 처음 누를 때 방향 |
  |---|---|---|---|
  | `Goal` | `goal_seq` 숫자 | `seq` 숫자 | 오름차순 |
  | `Task` | Goal 제목 | Task 제목 | 오름차순 |
  | `Attempt` | attempt 합 | attempt | 내림차순 |
  | `완료` | 가장 늦은 완료 시각 | 완료 시각 | 내림차순 |

  같은 머리를 다시 누르면 방향이 바뀐다. 기본은 `완료` 내림차순(최근 완료된 Goal이 위)이다. 제목 비교는 `strings.ToLower` 뒤 바이트 비교, 시각은 원본 시각 비교다. 동률은 프로젝트 ID → `goal_seq` → `seq` 오름차순으로 안정화한다(방향과 무관). 현재 정렬 열의 `th`에 `aria-sort="ascending|descending"`, 나머지 정렬 가능 열은 `aria-sort="none"`이며 버튼 글자 옆에 `▲`/`▼`를 보인다. 열 너비 손잡이는 버튼 밖에 남고, 손잡이를 끌거나 눌러도 정렬되지 않는다.
- **URL.** 완료 목록과 완료에서 연 상세 주소는 `project`·`q`·`sort`·`dir`·`page`를 갖는다. 기본값(`sort=completed`, `dir=desc`, `page=1`)이어도 지금처럼 그대로 적어도 된다. 정렬·검색·프로젝트 변경은 페이지 1로 간다. 상세 직접 URL·새로고침·뒤/앞으로·닫기 뒤 목록 문맥(project·q·sort·dir·page)을 복원한다.
- **페이지.** Goal 줄 50개씩 나눈다. 한 Goal의 Task는 한 페이지에 모두 있다. 아래 표시는 `1–50 / 120 Goal`과 `이전`·`다음`이다.
- **API.** `GET /api/project-done?project=&q=&sort=completed&dir=desc&page=1`. `sort`는 `goal|task|attempt|completed`(없으면 completed), `dir`은 `asc|desc`(없으면 위 표의 처음 방향). 그 밖의 값(예전 `sort=done` 포함)과 중복 인자는 400이다. `sort=goal`은 새 뜻(Goal 번호)으로 남는다. 응답은 `{projects,execution,partial,registry_error,counts,groups,total,page}`이며 top-level `rows`는 없다. `groups`는 그 페이지의 Goal 줄 `{project,project_name,goal,goal_seq,goal_title,closed,count,attempts,completed_at,rows}`이고 `rows`는 그 Goal의 (검색 일치) 완료 Task 전부를 같은 키로 정렬한 것이다. `total`은 Goal 줄 수다. 프로젝트·검색 필터는 지금처럼 정렬·페이지 전에 전체 완료 집합에 적용한다.
- 바뀌지 않는 것: 완료 Task 집합(closed Goal 포함), 시각 표시 형식과 —·0 규칙, 상세 패널과 그 머리, 열 너비 저장 키, 보드 화면, 주기 새로고침.

**확인 방법.**
1. 테스트: 2절의 완료 조건.
2. 착륙 뒤 운영 확인(운영 세션, UI 교체 뒤): 헤드리스 Edge로 완료 화면을 1440×900·390×844에서 열어 모두 접힌 첫 화면, Goal 두 개를 연 화면, `Goal` 머리로 정렬해 `G-<n>`이 숫자 순서인 화면을 캡처해 운영자에게 보낸다.

## 1. 부족한 것

1. 서버 정렬이 Goal ID 문자열 순서이고 정렬 열·방향을 받지 않는다. 페이지가 Task 행 단위이고 Goal 줄의 집계(수·attempt 합·최근 완료)가 없다.
2. 완료 표에 접힌 Goal 줄과 연 Goal 집합이 없다.
3. 표 머리에 정렬 버튼·`aria-sort`가 없다.
4. 완료순/Goal별 보기 버튼과 `view` 조회값이 남는다.
5. 기존 테스트가 행 단위 페이지·`sort=done|goal`·보기 버튼·완료 행 모양을 본다: `console_project_data_test.go`(`TestConsoleProjectDonePage`·`checkProjectDoneGroups`·`projectDoneResult`), `console_project_route_test.mjs`(`donePage` fixture `:81`, 고정 project-done 응답 `:107`, `doneTable` 직접 호출 `:370-378`, `done-views`, `/done?...view=goals` 문맥 복원), `console_board_test.go:25,104`(완료 렌더의 Goal 칸·`tableFrame` 호출 모양), `console_polish_test.go:46,58`(frame 호출·ID 칸 표기, board-columns 뒤 모양으로 다시 확인), `console_table_test.mjs:267`(`[data-done-view="goals"]`), `console_shell_test.go:521-527`(`[data-done-view]` 배치).
6. 현행 설계 문서가 두 보기와 행 단위 페이지를 정한다: `docs/core/design/17-11-console.md:77`(완료 문단)·`:206`(API 표), `docs/core/design/17-24-console-layout.md:36`(완료).

## 2. Task

### done-fold — 완료 화면을 Goal 접힘 표와 머리 정렬로 바꾼다

읽을 것: 본 설계 §0~1, DESIGN §17.11의 완료 문단과 API 표(`docs/core/design/17-11-console.md` 완료·`/api/project-done` 줄), §17.24의 완료 항목(`docs/core/design/17-24-console-layout.md` 완료 줄), G-189 `console-regroup` 설계의 0절 4(표 폭과 열, `docs/design/console-regroup.md`).

새 dependency·DB 필드 없이 고친다. 생산 변경 예상 약 200~250줄(서버 정렬·묶음 약 60, 표·접기·정렬·포커스·주소 약 150, 보기 버튼 삭제). 일반 정렬 틀을 만들지 않고 기존 `tableFrame`·`bindSizing`·렌더 경로를 쓴다. 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/console_project_data.go`
- `cmd/theora/console/console.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console/table.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_project_data_test.go`
- `cmd/theora/console_done_test.go`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_table_test.mjs`
- `cmd/theora/console_shell_test.go`
- `cmd/theora/console_nav_test.go`
- `cmd/theora/console_board_columns_test.mjs`
- `cmd/theora/console_board_test.go`
- `cmd/theora/console_polish_test.go`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`

touches: `cmd/theora/console_project_data.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/table.js`, `docs/core/design/17-11-console.md`. deps: `console-regroup/goal-review`(완료 표 열과 표 폭 규칙을 G-189가 바꾼다. 등록 시점에 `board-columns`가 아직 없어서 Goal 전체 리뷰에 건다. `board-columns`가 더해지면 goal-review의 선행이 다시 계산되어 이 Task는 그 뒤에 온다).

완료 조건:
- `TestConsoleProjectDonePage`(실제 `/api/project-done`, 두 프로젝트 store)에서:
  - Goal 줄이 50개를 넘으면 첫 페이지 `groups` 50개, 둘째 페이지 나머지, `total`이 Goal 줄 수다. 한 Goal의 Task가 두 페이지에 나뉘지 않는다. top-level `rows`가 없다.
  - `sort=goal&dir=asc`에서 `goal_seq` 2, 9, 10인 Goal이 2, 9, 10 순서다(ID 사전순이 아니다). `dir=desc`는 반대다. 각 Goal의 `rows`는 `seq` 숫자 순서다.
  - `sort=task`·`attempt`·`completed`의 두 방향 각각 Goal 줄과 `rows` 순서가 위 표대로다. `count`·`attempts`·`completed_at`이 집계와 같다. 동률은 방향과 무관하게 프로젝트 ID → `goal_seq` → `seq`이며 레지스트리·삽입 순서를 바꿔도 같다.
  - 인자 없음 = `sort=completed&dir=desc`. `sort=done`·`sort=goal&dir=up`·`dir` 중복은 400이다.
  - closed Goal의 완료 Task가 `closed:true` Goal 줄로 나온다. 검색은 일치 Task만 `rows`에 넣고 `count`가 일치 수다. 프로젝트 필터가 동작한다.
- `console_project_route_test.mjs`의 `done-views`(실제 `console.js` 실행, fixture `donePage`도 새 API 형식):
  - `/done` 첫 화면에 Goal 줄만 있고 `tr[data-task]`가 없다. 모든 `[data-done-goal]`이 `aria-expanded="false"`다. `[data-done-view]`가 없다.
  - Goal 줄 두 개를 차례로 누르면 두 Goal의 Task 줄이 모두 보이고 각 Task 줄은 자기 Goal 줄 바로 뒤에 있다. 하나를 다시 누르면 그 Goal만 접힌다. Enter·Space도 같다. Goal 줄을 눌러도 상세가 열리지 않는다.
  - `Goal` 머리 버튼을 누르면 URL이 `sort=goal&dir=asc`, `page=1`이 되고 해당 `th`가 `aria-sort="ascending"`이다. 한 번 더 누르면 `dir=desc`·`descending`이다. 다른 열을 누르면 그 열의 처음 방향이다. 열 너비 손잡이를 키보드로 조절해도 URL·정렬이 바뀌지 않는다.
  - 정렬·페이지 이동·검색·주기 새로고침 뒤에도 연 Goal이 열려 있다.
  - 열 너비 손잡이를 포인터로 끌어 정렬 버튼·Goal 줄 위에서 놓아도 정렬·접기가 일어나지 않고, 그 뒤 새 클릭은 동작한다(`console_table_test.mjs`의 실제 브라우저 sizing 검사, `table.js:92-96`의 클릭 억제). 크기 조절 중 받은 새로고침 응답을 끝난 뒤 그릴 때(`console.js:1582-1585`의 `doneHTML` 재생성)도 연 Goal과 정렬 표시가 남는다.
  - 정렬을 빠르게 두 번 바꿔 앞 요청의 응답이 늦게 와도 화면은 뒤 정렬이다(기존 `serial` 검사).
  - Goal 줄에서 Enter를 두 번 누르면 펼쳤다 접히고 포커스는 그 줄에 남는다. 정렬 버튼도 같다.
  - `/done?view=goals&sort=attempt&dir=asc&page=2&q=keep&project=A`에서 연 상세를 새로고침·닫기 하면 목록 URL이 `project=A`·`q=keep`·`sort=attempt`·`dir=asc`·`page=2`이고 `view`가 없다. 완료에서 연 Task 상세 주소로 직접 들어오면 그 Task의 Goal 줄이 `aria-expanded="true"`다. 그 Goal을 접어도 상세는 열린 채이고 다음 새로고침에서 다시 펼쳐지지 않는다. 목록 이동·뒤/앞으로 뒤 주소에도 `view`가 없고 상세 `source`는 남는다.
- `console.js`·`views.js`에 `doneView`·`data-done-view`가 남지 않는다.
- §1-5의 기존 테스트를 새 표에 맞춘다. 문자열 검사만으로 DOM 순서·정렬 검증을 대신하지 않는다.
- §1-6의 문서를 0절에 맞춘다.
- 실제 화면 렌더 확인은 구현 Task의 완료 조건이 아니다. 착륙 뒤 운영 세션이 0절 확인 방법 2로 한다.

brief — 왜: 완료 Goal별 묶음이 Goal ID 문자열 순서라 `G-<n>` 순서와 어긋나고, 완료순/Goal별 두 보기와 Task 단위 페이지가 Goal 단위로 보기 어렵게 한다. 무엇을: 완료 화면을 Goal 한 줄씩 접힌 표 하나로 바꾸고, 여러 Goal을 열어 Task를 보며, 표 머리로 정렬한다. 어떻게: `/api/project-done`이 정렬 열·방향을 받아 Goal 줄 단위로 묶고 페이지를 나누며, 콘솔은 연 Goal 집합과 머리 정렬 버튼으로 그린다.

## 3. 이 Goal 밖

- 보드(상태별·Goal별·그래프)의 정렬과 접힘.
- 연 Goal 목록의 새로고침 뒤 유지.
- `Commit` 열 정렬.
