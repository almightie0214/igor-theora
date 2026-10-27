# 우선순위 버튼이 열린 Task 상세를 닫고 패널을 연다 (priority-over-detail)

보드에서 Task 상세가 열린 채 `우선순위`를 누르면 상세가 닫히고 우선순위 패널이 그 자리에 보이며, 버튼의 눌림 표시는 패널이 실제로 보일 때만 켜진다.

## 0. 결과

- 원래 요청: "로그패널이 항상 위에있는게 아니라, 우선순위가 열리면 로그패널이 닫히고 하는 식으로 움직여주는게 좋겠어." 첨부 화면에서는 `우선순위` 버튼이 눌린 상태인데 오른쪽 자리는 Task 상세(로그 탭)가 차지하고 있다.
- 사람의 결정: 우선순위가 열린 상태에서 Task를 열면 지금처럼 패널을 잠시 가리고, 상세를 닫으면 우선순위가 돌아온다(선택 `return`). 오른쪽 자리는 마지막에 연 쪽이 쓴다.
- 결과(관측 가능한 상태, 보드 화면, 넓은 배치와 내용 폭 900 미만 모두):
  1. Task 상세가 열린 채 `우선순위`를 누르면 Task 상세가 닫히고 우선순위 패널이 보인다. 주소는 닫기 버튼과 같이 목록 주소로 바뀌고, localStorage `priorityPanel`은 `on`, 포커스는 `#priority-title`이다.
  2. 우선순위가 켜진 채 Task를 열면 상세가 자리를 쓰고 우선순위 패널은 숨는다. 이때 버튼의 `aria-pressed`는 `false`이고 `priorityPanel`은 `on`으로 남는다.
  3. 상세를 닫기·뒤로·브라우저 뒤로로 닫으면 우선순위 패널이 돌아오고 버튼은 `aria-pressed=true`다(포커스 규칙은 지금 §18.4 그대로).
  4. Task 상세가 없을 때 버튼은 지금처럼 열기·닫기 토글이다.
- 검사:
  - 착륙 전 자동: `cmd/theora/console_board_columns_test.mjs`의 우선순위 패널 블록이 위 1~3을 순서대로 단언한다(§4).
  - 착륙 뒤 관측: 운영자가 실제 콘솔 창에서 [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 넓은 창과 좁은 창에서 Task 상세 열기 → `우선순위` 누름 → Task 다시 열기 → 닫기를 해 보고 버튼 눌림 표시와 오른쪽 자리를 캡처로 남긴다.

## 1. 빈 곳

1. 우선순위 토글은 Task 상세 여부와 관계없이 켜짐 값만 뒤집는다 (`cmd/theora/console/console.js.d/30-goal-board.js:79-80`). 상세가 열린 채 누르면 보이지도 않던 패널을 "끄는" 동작이 된다.
2. 패널이 보이는 조건은 `!state.selected`가 앞서므로 상세가 열려 있으면 켜짐 값과 무관하게 숨는다 (`console.js.d/38-project-panel.js:4`). 상세를 여는 경로는 이 판정을 거치지 않고 `#page-detail`을 직접 숨긴다 (`console.js.d/50-detail.js:4`). 보이는 판정이 두 곳이다.
3. 버튼의 눌림 표시는 보이는지와 무관하게 저장된 켜짐 값을 그대로 쓴다 (`console.js.d/28-board.js:171`). 그래서 첨부 화면처럼 눌린 버튼과 Task 상세가 함께 보인다.
4. 현재 규칙 문장도 "열림이 켜져 있고 Task 상세가 닫혀 있을 때 보인다"만 적고 상세가 열린 채 토글을 누르는 경우를 정하지 않는다 (`docs/core/design/18-console.md:128`, `docs/core/ui-design-standard.md:243`, 테스트 계약 `docs/core/TESTS.md:345`).
5. 재사용할 동작: 상세 닫기는 `closeTaskDetail`→`clearTaskDetail`이 주소를 목록으로 바꾸고 패널을 다시 그린다 (`console.js.d/14-panels.js:4-15`). 기존 테스트는 상세 열기·닫기·뒤로 뒤 패널 복귀와 포커스를 이미 단언한다 (`cmd/theora/console_board_columns_test.mjs:487-495`).

## 2. 동작

- 원인: 오른쪽 자리를 누가 쓰는지가 한 규칙으로 정해지지 않았다. 보이는지 판정이 두 곳(빈 곳 2)에 있고, 버튼 표시(빈 곳 3)와 토글(빈 곳 1)은 그 판정 대신 저장값을 본다.
- 한 판정: 보드 화면에서 우선순위 패널이 보이는 조건은 `priorityPanel` 켜짐이고 Task 상세가 닫힘이다. 이 판정 하나를 `#page-detail`의 숨김, 버튼의 `aria-pressed`, 상세를 열 때의 숨김이 모두 쓴다. 상세 열기(`revealDetail`)도 이 판정을 거쳐 패널을 숨기고 버튼 표시를 갱신한다.
- 토글: Task 상세가 열려 있으면 `우선순위` 누름은 닫기 버튼과 같은 `closeTaskDetail` 경로로 상세를 닫는다(초안 저장·주소 교체·선택 해제 포함). 그다음 `priorityPanel`을 `on`으로 저장하고 패널을 그리며 포커스를 `#priority-title`에 둔다. 상세가 닫혀 있으면 지금 토글 그대로다.
- 도구가 `⋯` 메뉴에 접혀 있어도 같은 동작이며 메뉴는 지금처럼 닫힌다.
- 새 문구·번역 키·서버 요청·저장 키는 없다.

## 3. 제외

1. 우선순위 패널과 Task 상세를 나란히 함께 보이는 배치.
2. 작업 이력·프로젝트 화면의 상세 동작. 우선순위 토글은 보드에만 있다.
3. 폭·색 등 모양 변경. 버튼 모양은 그대로다.
4. 다음 요청은 사용자의 지시대로 다음 대화에서 따로 다룬다.

## 4. Task

1. **`priority-takes-panel` — 우선순위 누름이 열린 상세를 닫게 한다** (~80) — DESIGN §3(3.1~3.3), §18.4, §18.5, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. 빈 곳: 1-5. 완료 조건 테스트: `cmd/theora/console_board_columns_test.mjs`의 우선순위 패널 블록에 다음을 추가한다. (a) 우선순위 켜짐에서 Task 행을 열면 `#page-detail` 숨김·버튼 `aria-pressed=false`·`priorityPanel=on`이다. (b) 그 상태에서 `[data-priority-panel]`을 누르면 `#detail` 숨김·`#page-detail` 보임·`aria-pressed=true`·`priorityPanel=on`·주소의 Task 경로 해제·포커스 `#priority-title`이다. (c) 우선순위 꺼짐에서 Task 상세가 열린 채 누를 때도 (b)와 같다. (d) 상세가 닫혀 있을 때 누르면 지금처럼 닫힌다. 넓은 폭(1200)과 좁은 폭(800) 모두에서 확인한다. 기존 닫기·뒤로 포커스 단언(487-495행)은 그대로 통과한다. 허용 경로: `cmd/theora/console/console.js.d/`, `cmd/theora/console_board_columns_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/38-project-panel.js`, `cmd/theora/console/console.js.d/50-detail.js`, `cmd/theora/console/console.js.d/28-board.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — why: 오른쪽 자리를 상세가 차지하는데 우선순위 버튼이 눌린 채로 보이고, 누르면 패널을 여는 대신 끈다. what: 우선순위 누름이 열린 상세를 닫고 패널을 열며, 버튼 표시는 패널이 실제로 보일 때만 켜진다. Task를 열면 패널이 잠시 가려졌다가 닫을 때 돌아온다. how: 패널이 보이는 판정 하나를 `paintPagePanel`·`revealDetail`·`boardTools`가 함께 쓰게 하고, 토글은 기존 `closeTaskDetail` 경로로 상세를 닫은 뒤 켜짐을 저장한다. DESIGN §18.5의 우선순위 토글 문단, UI 기준 해당 문장, TESTS.md ConsoleExecution 항목을 같은 Task에서 현재 동작으로 고쳐 쓴다.
