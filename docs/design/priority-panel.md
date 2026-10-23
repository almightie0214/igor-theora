# Goal 우선순위를 보드 오른쪽 패널에서 프로젝트별로 편집한다 (priority-panel)

## 0. 결과

사용자 요청(2026-10-23, Goal별 보드 위 우선순위 목록 화면을 보며):

- "디자인이 너무 별로야."
- "꼭 project를 골라야만 나올 필요 없이, 해당 goal이 어떤 프로젝트인지 아니까 그냥 열면 되잖아."
- "우측이든 좌측이든 패널 하나 나와서 거기에 골 드래그해서 넣건, 동작쪽에 우선순위에 넣기 버튼을 놓던 하면 좋을 것 같은데."
- "우선순위 패널에서는 드래그로 순서 조절이 가능해야겠고, 패널 내에서 프로젝트별로 그룹 나누면 될 것 같고."

사용자가 고른 것: 오른쪽 패널을 보드 머리 버튼으로 연다. Goal은 Goal 머리 동작 버튼으로 넣는다. 패널에는 넣은 Goal만 프로젝트별로 보인다.

지금은 Goal별 보기에서 프로젝트 하나를 골랐을 때만 표 위에 `우선순위` 목록이 생긴다. 그 목록은 우선 Goal, 구분 항목, 나머지 열린 Goal 전부를 44px 행으로 늘어놓아 표를 아래로 밀어낸다. 전체 프로젝트 범위에서는 아예 편집할 수 없다.

결과로 바꿀 것:

- **표 위 목록을 없앤다.** `#goal-priority`, 구분 항목(`이 위의 Goal을 먼저 처리합니다`), 나머지 Goal 목록, 빈 구역 문구(`Goal을 여기로 끌어 놓으면…`)를 지운다. Goal 머리의 `우선 n` 칩은 그대로 둔다.
- **보드 머리 토글 `우선순위`.** 보드(`/tasks`)의 상태별·Goal별·그래프 세 보기 모두에서 보기 세그먼트 바로 뒤에 둔다. 아이콘 `rank`와 라벨 `우선순위`를 가진 작은 라벨 버튼이며 `aria-pressed`와 `aria-controls="page-detail"`을 쓴다. 누르면 패널을 열고 닫는다. 열림 여부는 `remember('priorityPanel', …)`로 localStorage에 둔다. 읽기 실패나 모르는 값은 닫힘이다. 프로젝트 범위(전체 포함)와 관계없이 쓸 수 있다.
- **오른쪽 패널.** 프로젝트 상세가 쓰는 `#page-detail`(폭 손잡이, 확대, 닫기, 좁은 화면의 뒤로, inert 규칙)을 그대로 쓴다. 이 패널이 보이는 조건은 보드 화면이고, 열림이 켜져 있고, Task 상세가 닫혀 있는 것이다. Task를 열면 지금처럼 Task 상세가 그 자리를 쓰고, Task 상세를 닫으면 우선순위 패널이 다시 보인다. 이때 포커스는 목록이 활성인 분할 배치면 지금처럼 상세를 연 행으로 가고, 내용 폭 900 미만이거나 우선순위 패널이 확대되어 목록이 inert면 우선순위 패널 제목으로 간다. 가려진 행으로 포커스를 보내지 않기 위해서다. 이 판단은 패널 표시와 inert가 정해진 뒤 목록 포커스 반환이 모두 거치는 `14-panels.js` `focusListTarget` 한곳에서 한다. 직접 닫기·뒤로(`closeTaskDetail`)와 브라우저 뒤로(`applyRoute` → `markSelected`)가 모두 이 함수로 온다. 다른 화면으로 가면 숨고, 보드로 돌아오면 기억한 열림대로 다시 보인다. 패널이 우선순위를 담는 동안 aside의 aria-label은 `우선순위`, 폭 손잡이의 aria-label은 `우선순위 패널 폭`이다(프로젝트 상세를 담을 때는 지금 값). 닫기·뒤로는 열림을 끄고 포커스를 머리 토글로 돌려준다. 휴대폰·넘침 배치에서 `fitToolbar`가 머리 도구를 `⋯` 메뉴로 접어 토글이 보이지 않으면 `#toolbar-more`로 돌려준다.
- **패널 내용.** 제목 `우선순위`(15/600)와 설명 한 줄(12 muted) `위에서부터 먼저 처리합니다. 비어 있으면 끝나지 않은 후행 사슬이 긴 Task부터 처리합니다.`를 둔다. 그 아래는 프로젝트 묶음이다.
  - 한 프로젝트를 고른 보드면 그 프로젝트 묶음 하나만 보인다. 넣은 Goal이 없으면 묶음 안에 `넣은 Goal이 없습니다 · Goal별 보기의 Goal 머리에서 넣습니다`를 보인다.
  - 전체 범위면 프로젝트 목록 순서로, 넣은 Goal이 하나 이상인 프로젝트 묶음만 보인다. 하나도 없으면 같은 빈 문구 하나만 보인다.
  - 묶음 머리는 프로젝트 이름(그룹 행 32, 표의 그룹 머리와 같은 모양)이다. 그 출처가 계약 1이 아니거나 실행 제어를 쓸 수 없으면 머리에 `실행 제어 불가`를 붙이고 그 묶음을 비활성으로 둔다. 저장 중이면 묶음에 `aria-busy="true"`와 `저장 중…`을 붙인다. 오류는 그 묶음 아래 `role="alert"`로 두고, 같은 문구를 기존 `fail` 토스트로도 알린다. Goal 머리 버튼은 패널이 닫혀 있어도 쓰고, 전체 범위에서 첫 넣기가 거부되면 그 묶음 자체가 그려지지 않으므로, 실패 알림은 패널 표시와 무관한 공통 저장 경로 한곳에서 낸다.
  - 행은 표 행 높이 36(터치 배치 44)에 1px `--line` 구분선이며, `순위 숫자(muted 모노) · 순서 이동 손잡이 · Goal 표시(<접두>-n | 제목, 한 줄 말줄임 + 전체 툴팁) · 빼기 버튼(x 아이콘, aria-label "<Goal 표시> · 우선순위에서 빼기")` 순이다. 행 aria-label은 `<Goal 표시> · 우선 n · Alt+↑/↓로 순서 이동`이다.
  - 넣은 Goal의 목록은 그 출처 snapshot의 열린 일반 Goal(done·closed·`theora-*` 제외) 중 `priority>0`을 순위 순으로 정렬한 것이다.
- **순서 바꾸기·빼기.** 같은 프로젝트 묶음 안에서 행 드래그(마우스·손잡이 터치)와 Alt+↑/↓로 순서를 바꾼다. 다른 묶음으로는 옮기지 못한다(묶음마다 별도 목록). 놓으면, 혹은 빼기를 누르면 그 프로젝트의 넣은 Goal ID 목록 전체를 `/execution/priority`로 즉시 보낸다. 요청 처리 규칙은 지금 목록의 규칙을 그대로 묶음 단위로 쓴다: 응답까지 그 묶음 비활성·`aria-busy`. 성공 응답 뒤에는 그 generation의 서버 행을 볼 때까지 접수된 순서를 유지한다. Alt 이동 뒤 같은 Goal 행에 포커스를 남긴다. 거부·전송 실패는 오류와 함께 서버 순서로 돌아간다. generation 충돌은 최신 행을 읽는다. 취소된 드래그는 쓰지 않는다. 빼기 뒤 포커스는 같은 묶음의 다음 행(없으면 이전 행, 그것도 없으면 패널 제목)으로 간다.
- **Goal 머리 버튼.** Goal별 보기의 Goal 머리 동작에서 `전체 시작` 앞에 `rank` 아이콘 버튼을 둔다. 대상은 열린 일반 Goal이고, 출처가 계약 1이어야 한다(조건은 `bulkExecution`을 그리는 조건과 같다). `aria-pressed`는 `priority>0`이다. aria-label은 `<Goal 표시> · 우선순위에 넣기` 또는 `· 우선순위에서 빼기`다. 넣기는 그 프로젝트 목록 맨 뒤에 붙이고, 빼기는 목록에서 지운 뒤 같은 요청 경로로 보낸다. 묶음이 저장 중이거나 실행 제어를 쓸 수 없으면 비활성이다. 패널을 자동으로 열지는 않는다(결과는 `우선 n` 칩과, 열려 있다면 패널에 보인다). 넣기도 실행 순서만 바꾸며 Task를 시작하지 않는다.
- 서버 `/execution/priority`, 엔진의 순위 사용, `goals.priority` 저장은 바꾸지 않는다.

확인:

1. `go test ./cmd/theora -run '^TestConsoleExecution$' -count=1` exit 0. `console_board_columns_test.mjs`의 priority board 시나리오를 새 화면으로 바꾼다. 출처 A·B 두 개를 두고 다음을 본다.
   - Goal별 보드 표 위에 `#goal-priority`가 없다.
   - 전체 범위에서 머리 토글을 누르면 `#page-detail`이 보이고 `aria-pressed="true"`다. 넣은 Goal이 있는 A·B 묶음이 프로젝트 순서로 있고 각 묶음의 행이 순위 순이다. 다시 누르면 패널이 숨는다.
   - A의 Goal 머리에서 넣기를 누르면 `/execution/priority?project=A` 본문이 기존 순서 + 그 Goal이다. 같은 머리에서 빼기를 누르면 그 Goal이 빠진 목록이다. 저장 중에는 A 묶음과 A Goal 머리의 버튼이 비활성이고, B 묶음은 조작할 수 있다.
   - A 묶음에서 마우스 드롭과 Alt+↑/↓를 하면 A 목록만 보낸다. A 행을 B 묶음 위로 끌어 놓아도 쓰지 않는다. 지금 시나리오의 SSE 전 접수 순서 유지, 거부·전송 실패 복귀, generation 충돌 최신 읽기, 취소 드래그 무쓰기 단언은 묶음 단위로 그대로 둔다.
   - 패널이 닫힌 채 전체 범위에서 Goal 머리 넣기가 거부되면 토스트에 서버 이유가 보이고 `우선 n` 칩이 생기지 않는다.
   - 패널이 열린 채 Task를 열면 Task 상세가 보이고 우선순위 패널은 숨는다. Task 상세를 닫으면 다시 보인다. 넓은 분할 배치에서는 포커스가 연 행으로, 내용 폭 900 미만에서는 우선순위 패널 제목으로 간다(닫기 버튼과 브라우저 뒤로 둘 다). 내용 폭 900 미만에서 패널을 닫으면, 머리 도구가 `⋯`로 접혔을 때 포커스가 `#toolbar-more`로 간다. 다른 화면에 갔다가 보드로 돌아와도 열림이 남는다.
   - 계약 1이 아닌 출처의 묶음은 `실행 제어 불가`이며 비활성이고, Goal 머리에 넣기 버튼이 없다.
2. 착륙 뒤 운영자: UI 재시작 뒤 보드에서 패널을 1440×900·390×844 라이트·다크로 캡처하고, 실제 Goal 하나를 넣고 빼서 `우선 n` 칩이 바뀌는지 본다. gate가 아니다.
3. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. `views.js.d/16-board.js`의 `goalBoardTable`이 표 앞에 `#goal-priority`를 붙이고, `goalPriority`는 구분 항목과 나머지 Goal을 포함한 fieldset 목록을 그린다. 패널용 묶음 view가 없다.
- 1-2. `console.js.d/30-goal-board.js`의 `paintPriority`·`priorityOrderable`은 `state.project` 하나와 `#goal-priority`에 묶여 있다. `priorityDropped`는 구분 항목 위치로 목록을 자른다. 프로젝트별 묶음·넣기·빼기 경로가 없다.
- 1-3. `#page-detail`은 `38-project-panel.js` `paintPagePanel`이 프로젝트 화면에서만 보인다. `14-panels.js` `closeTaskDetail`도 그것만 다시 그린다. 보드의 패널 열림 상태와 머리 토글(`28-board.js` `boardTools`)이 없다.
- 1-4. `44-drag.js`의 priority 드래그 정의는 `[data-priority-goal]`·`.priority-list`를 쓴다. 묶음이 여럿이 되어도 목록 경계를 지키는지 확인해야 한다. `46-drops.js`도 같은 선택자를 쓴다.
- 1-5. Goal 머리(`goalGroup`)에 넣기/빼기 버튼이 없다. `rank` 아이콘이 `04-icons.js`와 UI 표준 아이콘 표에 없다.
- 1-6. DESIGN §18.5 Goal별 보드의 우선순위 목록 단락은 프로젝트 하나·표 위 목록을 정한다. TESTS.md ConsoleExecution의 우선순위 문장도 같다. UI 표준의 헤더 왼쪽 순서와 상세 패널 항목에는 보드 토글과 우선순위 패널이 없다.

## 2. Task

**`priority-panel` — 우선순위를 오른쪽 패널의 프로젝트별 묶음으로 옮긴다**: §0 전부. 부족한 것 1-1~1-6.

- `views.js.d/16-board.js`: `goalBoardTable`에서 `#goal-priority`를 지운다. `goalPriority`를 패널 본문 view(제목·설명·프로젝트 묶음·행·빈 문구)로 바꾼다. `goalGroup`에 넣기/빼기 버튼을 더한다.
- `views.js.d/04-icons.js`: `rank` 아이콘(lucide `list-ordered`)을 더한다.
- `console.js.d/30-goal-board.js`: 표 위 목록 그리기를 지운다. 패널 그리기·묶음별 저장(`state.priorities`의 출처 키 entry를 그대로 쓴다)·넣기·빼기·Alt 이동을 맡는다. 파일 줄 상한을 넘으면 같은 디렉터리의 새 조각 `31-priority.js`로 우선순위 부분을 옮긴다.
- `console.js.d/38-project-panel.js`·`14-panels.js`: `paintPagePanel`이 보드의 우선순위 열림도 판단하고, aside·손잡이 aria-label을 내용에 맞춘다. Task 상세 닫기 뒤 다시 그린다.
- `console.js.d/28-board.js`: `boardTools`에 토글. `console.js.d/68-events.js`: 토글·넣기·빼기 클릭.
- `console.js.d/44-drag.js`: priority 드래그 정의의 `skip`에 `button`을 더해 빼기 버튼 누름이 드래그로 시작되지 않게 한다(손잡이는 `touch` 진입으로 따로 받는다). 묶음마다 `.priority-list`를 따로 두면 `moveDragPlaceholder`의 기존 목록 경계 검사가 묶음 경계를 지킨다. `46-drops.js`는 선택자가 바뀔 때만 고친다.
- `console.css.d/12-tables.css`: 옛 `.goal-priority` 규칙을 지우고 패널 묶음·행 규칙을 둔다. 새 색·치수 토큰은 만들지 않는다.
- `cmd/theora/console_board_columns_test.mjs`(필요하면 `console_dom_fixture.mjs`): §0 확인 1. 새 테스트 함수는 만들지 않는다.
- `docs/core/design/18-console.md` §18.5 Goal별 보드 우선순위 단락, §18.4 상세 닫기 뒤 포커스 반환 문장, §18.7 큐 문장, `docs/core/TESTS.md` ConsoleExecution의 우선순위 문장, `docs/core/ui-design-standard.md`의 헤더 왼쪽 순서(보드의 `우선순위` 토글), 상세 패널 항목(보드에서는 같은 자리에 우선순위 패널), §4 `상세가 목록을 덮을 때`의 포커스 반환(목록이 가려진 채 우선순위 패널이 남으면 그 제목), 아이콘 표(`rank`)를 현재 동작으로 고친다.
- 변경 허용 경로: `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/31-priority.js`, `cmd/theora/console/console.js.d/38-project-panel.js`, `cmd/theora/console/console.js.d/14-panels.js`, `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/68-events.js`, `cmd/theora/console/console.js.d/44-drag.js`, `cmd/theora/console/console.js.d/46-drops.js`, `cmd/theora/console/console.css.d/12-tables.css`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `docs/core/ui-design-standard.md`.
- touches: 위에서 조건부인 `console.js.d/31-priority.js`·`console.js.d/46-drops.js`·`console_dom_fixture.mjs`를 뺀 목록이다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleExecution$' -count=1`.
- 읽을 DESIGN 절: §18.4 상세 닫기 포커스 반환, §18.5 Goal별 보드와 우선순위 단락, §18.7 요청 큐 문장, §18.11 `/execution/priority` 행. UI 표준 §4 레이아웃의 헤더·상세 패널, §7 아이콘 표.
- 생산 변경 예상 약 120~180줄(표 위 목록 삭제분 포함 순증은 그보다 작다). deps: 없음.

## 3. 착륙 뒤 운영자 확인

- §0 확인 2. 캡처는 `.theora/evidence/priority-panel/`에 남긴다.
