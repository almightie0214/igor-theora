# 열린 Task 다시 누르기를 상세 닫기로 한다 (task-detail-reclick)

Task 보드 표·그래프 노드·작업 이력 표에서 이미 상세가 열린 Task를 다시 누르거나 Enter하면 ✕와 같이 상세가 닫히고, 다른 Task를 누르면 지금처럼 그 Task로 바뀐다.

## 0. 결과

- 요청: Task 보드에서 Task를 눌러 우측 패널이 열린 뒤 같은 Task를 한 번 더 누르면 패널이 닫히게 한다.
- 사용자 결정
  - 범위는 Task 보드 표의 행(상태별·Goal별), 그래프 노드, 작업 이력 표의 행 세 곳이다.
  - 마우스 클릭과 Enter 모두 같은 규칙을 따른다.
  - 알림 항목, 상세 안 Task 링크·Goal 체크리스트, 비교 표의 Task 버튼은 지금처럼 열기만 한다.
- 결과 상태: 세 곳 중 한 곳에서 상세가 열린 Task를 다시 누르거나 Enter하면 상세가 닫힌다(`state.selected`가 비고 `#detail`이 숨는다). 행·노드의 선택 표시가 사라지고 주소는 `/task/…`에서 목록 주소(검색·보기·페이지 query 포함)로 돌아간다. 다른 Task를 누르면 상세가 그 Task로 바뀐다. 상세가 닫힌 상태에서 누르면 지금처럼 열린다.
- 확인 방법
  - 리뷰 전 필수 (구현자, attempt worktree, 엔진 candidate gate의 `go run ./cmd/gatetest {affected}`가 `cmd/theora`를 돌린 결과가 증거): `TestConsoleNavigation`(`console_project_route_test.mjs`)과 `TestConsoleGraph`(`console_graph_interaction_test.mjs`)가 다음을 단언한다.
    - 보드 표 행: 다시 클릭하면 닫힘. Enter로 열고 다시 Enter하면 닫힘. 다른 행으로 바꾸기.
    - 그래프 노드: 같은 노드를 다시 클릭하거나 Enter하면 닫힘.
    - 작업 이력 행: 다시 클릭하면 닫히고 목록 주소의 query가 남음.
    - 상세 Goal 탭의 같은 Task 링크를 누르면 열린 채 남음.
  - 착륙 뒤 운영 관찰 (운영자, 실제 콘솔, REVIEW-PROTOCOL §8): 보드 상태별·Goal별·그래프와 작업 이력에서 클릭·Enter로 열고 같은 대상을 다시 눌러 닫히는지, 다른 Task로 바뀌는지, 닫은 뒤 주소·선택 표시가 돌아오는지 확인한다. `.theora/evidence/task-detail-reclick/`에 확인한 항목과 확인하지 못한 항목을 남긴다.

## 1. 부족한 것

1. 클릭 처리는 `[data-task]`를 만나면 항상 연다: `cmd/theora/console/console.js:2675`의 `openTask(task.dataset.task)`. 같은 Task를 다시 눌러도 닫는 분기가 없다.
2. 같은 Task를 다시 열면 로그·개요·Goal 영역을 비우고 처음부터 다시 읽는다(`console.js:1789-1794`). 사용자는 닫힘 대신 깜빡임을 본다.
3. Enter 처리도 항상 연다: 그래프 노드 `console.js:2704-2705`, 표 행 `console.js:2709`.
4. 그래프 노드를 다시 누르면 `selectGraphNode`가 강조만 풀고(`console.js:1145-1148`) 상세는 열린 채 남아 강조와 상세가 어긋난다. 기존 테스트가 이 동작을 단언한다: `cmd/theora/console_graph_interaction_test.mjs:36`(다시 클릭 뒤 `state.selected`가 `A/g/a`), `:38`(Enter 뒤 `A/g/b`).
5. DESIGN §18.4는 상세 닫기를 `닫기` 버튼으로만 적고(`docs/core/design/18-console.md:63`, `:65`), §18.5 그래프는 같은 노드로 선택만 푼다고 적는다(`18-console.md:98`).
6. 행 클릭 테스트는 한 번 여는 경우만 본다: 보드 `console_project_route_test.mjs:275-276`, 작업 이력 `:306`·`:316`.

재사용할 기존 동작(관찰):
- `clearTaskDetail`(`console.js:452-459`)은 저장 중 초안 보존, 선택 해제, `#detail` 숨김, `markSelected`, 목록 주소 복귀, polling 정리를 한다.
- ✕ 버튼은 `clearTaskDetail(); paintPagePanel();`이다(`console.js:460`).
- 선택 키는 `openTask`가 `taskParts(key).join('/')`로 정규화해 `state.selected`에 둔다(`console.js:26`, `:1793-1794`).
- 세 대상의 표시 위치
  - 보드 표 행 `tr[data-task]`: `cmd/theora/console/views.js:487`
  - 그래프 노드 `.graph-node[data-task]`: `views.js:538`
  - 작업 이력 행 `tr[data-task]`: `views.js:635`
- 열기만 하는 대상
  - 알림 `button.inbox-item`: `console.js:806`
  - 상세 링크 `button[data-task]`: `views.js:367`
  - Goal 체크리스트 `li`/`button[data-task]`: `views.js:670`
  - 비교 표 `button[data-task]`: `views.js:820`, `:829`
- 콘솔 JS 동작은 Node 브라우저 runner로 검사한다(`cmd/theora/console_browser_test.go:8-15`, `browser_contract_test.go:15-23`, `contracts_test.go:133-134`·`:162-165`).

## 2. 동작

1. `console.js`에 함수 하나(이름 예: `toggleTaskDetail(target)`)를 둔다. 인자는 `tr[data-task]` 또는 `.graph-node[data-task]` 요소다.
   - `#detail`이 보이고 `taskParts(target.dataset.task).join('/') === state.selected`이면 `state.graphPick=null`로 두고 ✕와 같은 닫기(`clearTaskDetail(); paintPagePanel();`)를 한다.
   - 아니면 지금 동작을 그대로 한다: 노드면 `selectGraphNode(target)`, 그다음 `openTask(target.dataset.task)`.
2. 클릭 처리(`console.js:2675`)는 찾은 `[data-task]`가 `tr[data-task]`나 `.graph-node`일 때만 이 함수를 부른다. 그 밖의 `[data-task]`(버튼·체크리스트 `li`)는 지금처럼 `openTask`만 부른다.
3. Enter 처리 두 곳(`console.js:2705`의 Enter, `:2709`)도 이 함수를 부른다. 그래프 노드의 Space는 지금처럼 선택 강조만 바꾼다.
4. 닫을 때 `graphPick`을 비워 강조와 상세가 어긋나지 않게 한다. `markSelected`가 `paintGraphSelection`을 부르므로(`console.js:653-656`) 노드의 `aria-pressed`와 선택 표시가 함께 풀린다.
5. 주소는 `clearTaskDetail`의 `address(home,'replace')`를 그대로 쓴다. 따라서 작업 이력의 page·q·project 같은 목록 query가 남는다(✕와 같다).

## 3. 문서

- DESIGN §18.4(`18-console.md:63` 항목): 다시 누르기 규칙을 현재 동작으로 적는다. 보드 표·그래프 노드·작업 이력 표에서 열린 Task를 다시 누르거나 Enter하면 닫기와 같이 닫는다. 알림·상세 안 링크·비교 표는 열기만 한다.
- DESIGN §18.5 그래프(`18-console.md:98`): 같은 노드를 다시 누르면 선택을 풀고, 그 Task 상세가 열려 있으면 상세도 닫는다고 고친다.
- 화면 모양은 바뀌지 않는다. 선택 표시와 상세 패널은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §4 상세 패널·§5.1 표·목록 행을, 선택 행·포커스 유지는 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다.

## 4. 하지 않는 것

1. 알림 항목, 상세 안 Task 링크, Goal 체크리스트, 비교 표 버튼에는 다시 누르기 닫기를 넣지 않는다(사용자 결정).
2. ✕로 닫은 뒤 그래프 강조(`graphPick`)가 남아 있다가 같은 노드를 누르면 강조가 풀린 채 열리는 기존 어긋남은 이 Goal에서 고치지 않는다.
3. 프로젝트 목록 행(`tr[data-project]`)의 보조 패널에는 같은 규칙을 넣지 않는다.
4. 새 `.mjs` 파일이나 Node runner를 더하지 않는다(DESIGN §3, `03-budgets.md:57`). 기존 두 파일에 단언을 더한다.

## 5. Task

1. **`reclick-close` — 열린 Task 다시 누르기를 상세 닫기로 한다** (약 50줄) — §0, §2, §3. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6.
   - 완료 조건 테스트
     - `TestConsoleNavigation`의 `console_project_route_test.mjs`
       - 보드 표 행을 클릭해 연 뒤 같은 행을 다시 클릭하면 닫힌다: `#detail` hidden, `state.selected===''`, 행에 `selected` class 없음, 주소가 `/task/`가 아님.
       - 같은 행에 Enter로 열고 다시 Enter하면 닫힌다.
       - 열린 상태에서 다른 행을 클릭하면 `state.selected`가 그 Task가 되고 상세가 열린 채다.
       - 작업 이력 `/done?…&page=2&q=keep` 행을 클릭해 연 뒤 다시 클릭하면 닫히고 pathname `/done`, page·q가 남는다.
       - 상세 Goal 탭의 열린 Task와 같은 `[data-task]` 버튼을 누르면 상세가 열린 채 `state.selected`가 그대로다.
     - `TestConsoleGraph`의 `console_graph_interaction_test.mjs`
       - 36행을 바꾼다: 같은 노드를 다시 클릭하면 `state.selected===''`, `#detail` hidden, 선택 노드가 없다.
       - 38행을 바꾼다: 열린 노드에 Enter하면 닫히고, 다시 Enter하면 그 Task가 열린다.
       - Space는 상세를 바꾸지 않는다.
     - 기존 단언은 다시 누르기로 결과가 바뀌는 곳만 고친다.
   - 변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_graph_interaction_test.mjs`, `docs/core/design/18-console.md`
   - touches: `cmd/theora/console/console.js`, `docs/core/design/18-console.md`
   - deps: 없음

   brief — 왜: 지금은 열린 Task를 다시 눌러도 패널이 닫히지 않고 같은 상세를 처음부터 다시 읽는다. 닫으려면 ✕까지 가야 한다. 무엇을: 보드 표·그래프 노드·작업 이력 행에서 열린 Task를 다시 누르거나 Enter하면 ✕와 같이 닫힌다. 어떻게: 클릭·Enter 처리 세 곳이 한 함수를 거친다. 이 함수는 정규화한 키를 `state.selected`와 비교하고, 같으면 `graphPick`을 비운 뒤 기존 `clearTaskDetail`·`paintPagePanel`을 부른다. 다르면 지금의 `selectGraphNode`·`openTask`를 부른다.
