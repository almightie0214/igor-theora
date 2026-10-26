# 동작 열·스크롤바 여백·컨텍스트 막대를 줄인다 (console-trim)

막힌 Task는 다시 시작 버튼 하나로 다시 돌고, 그 덕에 Task 보드의 동작 열은 버튼 하나 폭만 쓰며, 목록 본문의 스크롤바 쪽 여백은 4px이고, 대화 입력부 설정 줄은 추론을 모델 버튼에 합쳐 늘 한 줄이며 컨텍스트 비율이 막대 오른쪽 끝에 맞는다.

## 0. 결과

**처음 요청.** "1. 동작 컬럼이 너무 넓은것 같아. 2. 스크롤바 옆의 여백이 너무 큰것같아." (보드 캡처) 이어서 "컨텍스트 바가 혼자 다른 줄에 있어." (대화 입력부 캡처)

**사람이 정한 것.**
- 동작 열은 버튼이 가장 많은 줄에 맞춰 줄인다.
- 막힌 Task의 `재시도`는 따로 두지 않고 시작 버튼으로 합친다. "막혀 있을 때 다시 시작하는 것과 그냥 시작하는 것은 다를 게 없다. 둘을 다르게 본다면 설계가 너무 복잡한 것이다."
- 스크롤바 옆 여백(표 오른쪽 끝부터 스크롤바까지)은 오른쪽만 4px로 한다. 왼쪽은 16px 그대로다.
- 컨텍스트 막대는 지금 크기(내용 폭, 최소 140·최대 240)로 가운데에 둔다. `컨텍스트`는 왼쪽, 값과 비율은 오른쪽에 붙여 비율이 막대 오른쪽 끝에 맞게 한다.
- 대화 칸이 좁을 때도 설정 줄은 늘 한 줄이다(기존 대화 포함). 줄을 줄이려고 추론 슬라이더를 모델 버튼에 합친다. 버튼에는 `모델 · 강도`를 보이고, 슬라이더는 모델 목록 맨 위로 옮긴다.

**설계자가 덧붙인 것(사람 확인 대상).**
- 막힌 행·상세의 버튼은 실행 요청의 동작 `restart`를 보낸다. 이 동작만 막힘을 푼다.
  - 저장소가 같은 transaction에서 대상이 지금 막혀 있는지 본다. 막혀 있으면 풀고 실행 표시를 하며, 막혀 있지 않으면 시작과 같다.
  - 일반 `start`는 Task·Goal·프로젝트 범위, 묶음 일괄 시작, CLI 어디에서 오든 지금처럼 상태를 바꾸지 않는다. 그래서 확인창을 연 뒤나 일괄 전송을 기다리는 동안 대상이 막혀도, 일괄 시작은 막힘을 풀지 않는다. 사람이 막힌 것을 보고 누른 버튼만 질문·작업을 버린다.
  - 화면에서 `restart`는 `start`와 같은 "켜는" 의도다. 요청을 기다리는 동안 전체 토글과 묶음 머리는 그 Task를 켜짐으로 센다.
- 막힌 행의 버튼 이름은 `다시 시작`이다. 설명은 `막힘을 풀고 이 Task를 처음부터 다시 시작합니다. 남은 질문·작업은 버립니다.`이다. 지금 재시도와 같이 시도 횟수는 0부터 다시 센다.
- 동작 열 폭은 저장하지 않는다. 지금은 열 경계를 한 번 확정하면 동작 열 128px도 저장되어, 기본값을 줄여도 화면이 바뀌지 않는다(§1-4).
- 동작 열 바닥은 정밀 포인터·터치 모두 68px 하나로 둔다(터치 대상 44 + 칸 좌우 12×2). 정밀 포인터에서 필요한 48보다 20px 넓지만, 배치별 분기를 두지 않는다.
- 휴대폰의 모델·추론 접힘과 휴대폰 본문 여백은 지금 그대로다.

**결과(관찰할 상태).**
1. 막힌 Task 행과 Task 상세에는 실행 버튼 하나만 있다. 선택 여부와 관계없이 ▶(play)이고, 실행 제어를 쓸 수 있으면 활성이며, 이름은 `다시 시작`이다. 요청 중에는 지금의 실행 버튼처럼 회전 아이콘·`aria-busy`와 `… · 다시 시작 요청 중…` 이름을 쓴다. done·closed·예약 Goal Task에는 지금처럼 버튼이 없다.
2. 이 버튼은 `/execution`에 그 행의 출처로 `scope:task`·`action:restart`·대상 `goal/task`를 보낸다. 엔진 저장소는 한 transaction에서 대상을 처리한다.
   - 대상이 closed가 아닌 blocked이면 막힘을 푼다. attempt는 0이고, 의존이 남으면 pending, 아니면 ready이며, `operator_action` retry를 기록한다. 그런 다음 지금의 Task 시작과 같은 선택을 저장한다.
   - 대상이 막혀 있지 않으면 선택만 저장한다.
   - `restart`는 Task 범위에만 받는다. generation이 맞지 않거나 쓰기가 실패하면 막힘도 선택도 바뀌지 않는다.
3. `start`(Task·Goal·프로젝트 범위, 묶음 일괄, CLI)는 막힌 Task의 상태·attempt를 바꾸지 않는다.
4. `restart` 요청을 기다리는 동안 Goal·프로젝트 전체 토글과 상태별 묶음 머리는 그 Task를 켜짐으로 센다. 그래서 다른 Task가 모두 켜져 있으면 전체 토글은 `전체 일시정지`로 남는다. 응답 전에 SSE가 그 행을 대기·실행 중 묶음으로 옮겨도 묶음 동작이 뒤집히지 않는다.
5. 상태별·Goal별 Task 보드의 동작 열은 처음 열 때 68px(머리 폭이 더 넓으면 그 폭)로 시작한다. 이전에 저장된 동작 열 폭이 있어도 새로 열면 이 폭이다. 실행 아이콘이 정밀 포인터·터치 모두 잘리지 않는다.
6. 정밀 포인터 배치에서 목록 본문(`#content`)의 오른쪽 여백은 화면 폭과 관계없이 4px다. 위·왼쪽·아래 여백과 터치 배치의 여백, 설정·대화 화면의 0 여백은 그대로다.
7. 689px 이상에서 대화 설정 줄은 프로젝트 버튼(새 대화)·컨텍스트 막대·모델 도구(Fast·모델 버튼)를 늘 한 줄에 둔다. 새 대화·기존 대화 모두 어떤 요소도 다음 줄로 내려가지 않는다. 막대는 140–240px 폭으로 그 사이 가운데에 있다. 최소 폭으로도 들어가지 않으면 그 줄 안에서 가로로 스크롤한다.
8. 모델 버튼은 `<모델> · <강도>`를 보이고, 강도가 비면 모델만 보인다. 접근 이름은 `모델 <provider/model> · 추론 <강도>`, title은 지금처럼 `provider / model`이다.
   - 버튼으로 연 모델 목록 맨 위에 `추론` 슬라이더와 현재 값이 있고, 그 아래 검색·목록이 온다.
   - 강도를 바꾸면 지금처럼 즉시 저장하고 버튼 글자가 바뀌며 목록은 열린 채다. 모델을 고르면 지금처럼 닫힌다.
   - 휴대폰을 포함해 설정 줄에는 추론 슬라이더가 없다.
9. 컨텍스트 글자 줄에서 라벨은 막대 왼쪽 끝에서 시작하고, 값과 비율은 막대 오른쪽 끝에서 끝난다. 비율이 없으면 값이 오른쪽 끝에 맞는다. 휴대폰에서도 같으며 막대 폭은 지금처럼 남은 폭이다.

**확인 방법.**
- 리뷰 전 필수(구현자, attempt worktree, 엔진이 기록하는 후보 gate): 각 Task의 checks 명령. 전체 검사는 gate가 한다.
  - `start-unblocks`: `TestExecutionCommands`로 결과 2·3의 저장 상태를 본다.
  - `board-trim`: `TestConsoleTables`·`TestConsoleExecution`·`TestConsoleNavigation`으로 다음을 본다. 결과 1·2의 요청과 HTTP 경계, 결과 4의 요청 중 의도 판정, 결과 5의 저장 규칙이다.
  - `compose-row`: `TestConsoleScreen`·`TestConsoleChat`으로 결과 8의 저장·표시·포커스·열림 동작을 본다.
- 리뷰(diff)와 착륙 뒤 검수: 재시도 버튼과 콘솔 재시도 전송이 지워졌는지 본다. 슬라이더가 목록 맨 위에 있고 설정 줄에 없는지 본다. 폭·여백·줄 배치(결과 5의 px, 6·7·9)도 여기서 본다. DESIGN §3.3에 따라 이것들은 자동 단언하지 않는다.
- 착륙 뒤 관찰(운영자, [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)):
  - UI를 새 판본으로 바꾼 뒤 headless Chromium/Edge로 캡처한다. 1440×900, 1280×800(초안 패널 열림), 1024×768(초안 패널 열림), 760×800, 390×844를 라이트·다크로 찍는다.
  - 보드: 실행 중·대기·막힘 행이 있는 상태별·Goal별 보드를 본다.
    - 동작 열 폭과 아이콘이 잘리지 않는지 본다.
    - 막힌 행에 `다시 시작` ▶ 하나만 있는지 본다.
    - 세로 스크롤바가 있을 때 표 오른쪽 끝과 스크롤바 사이가 4px인지 본다.
  - 대화: 새 대화와 기존 대화를 본다.
    - 설정 줄이 한 줄인지 본다.
    - 모델 버튼에 `모델 · 강도`가 보이고, 슬라이더가 목록 맨 위에 있는지 본다.
    - 측정 없음(`— / 1M`)·측정 있음(`116.6k / 1M 12%`)에서 비율·값이 막대 오른쪽 끝에 맞는지 본다.
  - [UI 디자인 표준 §9](../core/ui-design-standard.md)와 [UI/UX 원칙 '검수할 때'](../core/uiux-principles.md)의 영향 항목을 확인한 것과 못 한 것(실제 터치 등)으로 나눈다. 결과는 `.theora/evidence/console-trim/`에 남기고 캡처를 사용자에게 보낸다.

## 1. 빈틈

1. 시작은 선택만 저장하고 상태를 바꾸지 않는다(`core/store/execution.go:27`, DESIGN §4.10 `04-execution.md:389`).
   - 재시도는 막힘을 풀고 attempt를 0으로 돌리지만 선택을 더하지 않는다(`core/graph/transition.go:83-87`, `core/store/actions.go:76-112`, `04-execution.md:401`). 두 동작은 일부러 나뉘어 있다(`04-execution.md:45`).
   - 그래서 선택 안 된 막힌 Task를 다시 돌리려면 재시도와 시작을 두 번 눌러야 한다. 콘솔이 요청을 두 번 보내면 하나만 성공할 수 있으므로, 한 transaction에서 처리해야 한다.
   - 실행 요청의 동작은 start/stop뿐이다(`execution.go:40-42`, `04-execution.md:380`, 콘솔 경계 `cmd/theora/console_execution.go:48-54`, DESIGN §18.11 `18-console.md:408`).
   - Task 범위 시작은 대상과 미완료 선행을 고르며 closed Task는 제외한다(`core/graph/execution.go:12-54`).
2. 묶음 일괄 시작도 Task마다 `scope:task start`를 보낸다.
   - 대상은 확인창을 열 때 고정된다(`console.js.d/04-execution.js:129-139`).
   - 전송 직전 검사는 done·closed·제어 불가·정지 중·요청 중만 거른다(`04-execution.js:178-180`, `execution.js:87-93`).
   - 막힘 전이는 command generation을 바꾸지 않는다(`core/store/tasks.go:253-261`).
   - 그래서 `scope:task start`가 막힘을 풀게 하면, 확인 뒤 막힌 대상도 풀린다. 막힘 풀기는 일반 start와 다른 동작이어야 한다.
3. 막힌 행과 상세의 버튼, 실행 요청 흐름은 이렇다.
   - 막힌 행은 실행 버튼을 선택됐을 때만 보이고, 선택이 없으면 비활성이다. 그 옆에 `재시도` 글자 버튼을 둔다(`cmd/theora/console/views.js.d/16-board.js:24-27`, `:36`). 상세도 같다(`16-board.js:88-91`).
   - 재시도 전송은 `console.js.d/50-detail.js:168-172`가 맡는다.
   - 실행 버튼은 `data-execution-action`을 그대로 보낸다(`04-execution.js:186-194`, `execution.js:46`). 보낸 동작은 응답과 행 generation 확인까지 `execution_pending`으로 남는다(`execution.js:8-14`, `:65-71`).
   - 이 값을 start/stop 둘로만 읽는 곳이 둘이다.
     - 행 버튼의 대기 중 이름·아이콘(`16-board.js:33-39`).
     - 공통 의도 판정 `groupOn`(`04-execution.js:82`). 요청 중이면 `start`만 켜짐으로 센다. Goal·프로젝트 전체 토글(`bulkTarget`, `04-execution.js:17-18`)과 상태별 묶음 동작·대상(`groupActionOf`·`groupPlan`, `:83`·`:112-113`)이 이 판정을 쓴다.
   - 전체 토글 자기 요청의 대기 값은 그 토글 키에만 붙는다(`16-board.js:46-48`). 그래서 행의 `restart`와 섞이지 않는다.
   - DESIGN §18.6(`18-console.md:211`)과 §18.7(`18-console.md:221`)은 재시도를 별도 동작으로 적는다.
4. 동작 열 폭이 실제 버튼보다 넓고, 줄여도 저장값이 남는다.
   - 동작 열의 기본·최소 폭은 128이다(`cmd/theora/console/table.js:5`). 합친 뒤 행 동작은 실행 버튼 하나다.
   - 정밀 포인터의 실행 아이콘은 24(`console.css.d/12-tables.css:65`), 터치는 44(`12-tables.css:77`), 칸 좌우 여백은 12다(UI 표준 §3.7 `ui-design-standard.md:161`). 바닥은 최소 폭과 머리 폭 중 큰 값이다(`table.js:69`).
   - 상태별·Goal별 보드의 저장 열에 `actions`가 있다(`table.js:9-10`). 확정하면 모든 열 폭이 기록되고(DESIGN §18.4 `18-console.md:111`), 저장값은 최소 폭 이상이면 읽힌다(`table.js:60-62`). 그래서 기본값을 줄여도 저장된 128이 남는다.
   - §18.4는 이미 저장 열이 아닌 열을 페이지 메모리에만 둔다(`18-console.md:111`).
5. 목록 본문의 오른쪽 여백은 16(`console.css.d/06-header.css:61`), 900px 미만은 사방 12다(`console.css.d/30-models.css:48`).
   - 세로 스크롤은 바깥 `#content-wrap`에 생기므로(`06-header.css:60`) 이 여백이 표와 스크롤바 사이에 남는다.
   - 설정·대화 화면은 여백이 0이다(`38-design.css:1`).
6. 설정 줄은 줄바꿈을 허용한다(`console.css.d/38-design.css:132`).
   - 800px 미만에서는 막대가 마지막 줄 전체를 쓴다(`38-design.css:194`, DESIGN §20.9 `20-design-chat.md:229`·`:262`, UI 표준 `ui-design-standard.md:320-321`). 이 규칙의 필요한 이유는 어디에도 적혀 있지 않다(`docs/design/context-bar.md:96`에서 정함).
   - 기존 대화에는 프로젝트 버튼이 없다(`design.js.d/14-draw.js:73-74`). 그래서 막대와 모델 도구 중 하나가 내려가면 다른 하나가 혼자 남는다.
   - 첨부 캡처에서 막대가 혼자 내려간 정확한 원인은 화면으로 재 보지 않았다. 줄바꿈 자체를 없애면 원인과 관계없이 그런 배치는 생기지 않는다.
7. 모델 도구는 Fast·모델 버튼·추론 묶음이다(`design.js.d/00-templates.js:28-30`). 추론 묶음은 `추론` 글자, 120px 고정 슬라이더(`18-settings-menus.css:75`), 현재 값이다.
   - CSS에서 계산하면(재 본 값은 아님) 모델 도구는 약 330px이다. 막대 140과 프로젝트 버튼을 더하면 새 대화는 약 580px가 필요하다.
   - 1000–1100px 창에서 초안 패널을 열면 대화 칸은 약 400px다(`38-design.css:9`).
   - 모델 목록 popover(`00-templates.js:43`)는 검색·목록만 담는다. 버튼 글자는 모델 id뿐이다(`design.js.d/24-models.js:132`).
   - 슬라이더 동작은 `24-models.js:84-88`·`:138-148`이다. 모델 고르기는 목록을 닫는다(`24-models.js:47`). 포커스가 설정 줄 밖으로 나갈 때만 닫힌다(`24-models.js:69`).
   - 지금 테스트는 설정 줄 안 모델 도구의 자식 배치를 고정한다(`cmd/theora/console_rows_test.mjs:629-630`).
8. 컨텍스트 글자 줄은 라벨·값·비율을 4px 간격으로 왼쪽부터 놓는다(`38-design.css:134`). 막대가 글자보다 넓으면(측정 없음, 휴대폰의 남은 폭 `38-design.css:275`) 비율이 막대 끝에 닿지 않는다.

## 2. 다시 시작 동작 (저장소)

- 실행 요청의 동작에 `restart`를 더한다. `restart`는 `scope:task`에만 받고, 다른 범위는 변경 없이 거부한다. 범위·선행 closure·선택·최초 순서·generation 쓰기는 `start`와 같다(`executionSelectionTx`·`writeExecutionSelection`, `execution.go:68-111`).
- `restart`이면 같은 transaction의 같은 snapshot에서 대상 Task를 본다.
  - closed가 아닌 blocked이면 지금의 `Retry`와 같은 전이를 적용한다. 전이는 `graph.Next`의 `Retry`로, 의존이 남으면 pending, 아니면 ready이며 attempt는 0이다. 기록은 `operator_action{by:"human",action:"retry"}`다.
  - 이를 위해 `Store.Retry`의 본문을 transaction을 받는 함수로 나누고 `Retry`와 선택 쓰기가 함께 쓴다.
  - 대상이 막혀 있지 않으면 전이 없이 `start`와 같다.
  - 새 전이 규칙·상태·필드는 만들지 않는다.
- 대상만 바꾼다. 같이 선택되는 선행 Task와 `start`·`stop`은 지금처럼 상태를 바꾸지 않는다. 판정을 저장소 transaction 안에서 하므로, 화면이 언제 그려졌든 `start`로 온 요청은 막힘을 풀 수 없다.
- generation 불일치·쓰기 실패는 지금처럼 전부 rollback한다.
- `CheckExecution`(읽기 전용)은 `restart`도 검증만 하고 상태를 바꾸지 않는다.
- closed 대상은 지금처럼 범위에서 빠져 `ErrExecutionTargetEnded`다.

## 3. 막힌 행·상세의 버튼, 실행 경계, 의도 판정, 동작 열 (콘솔)

- **실행 경계.** `consoleExecutionDecode`(`console_execution.go:48-54`)는 `restart`를 `scope:task`일 때만 받는다. 다른 범위의 `restart`는 지금의 잘못된 동작과 같이 400이다. 나머지 흐름(`execute`, wake)은 그대로다.
- **행 버튼.**
  - `taskExecution`(`16-board.js:29-41`)에서 blocked Task는 선택 여부와 관계없이 `restart` 동작이다. 선택만으로 비활성으로 두지 않는다(`:36`의 `task.status==='blocked' && !x.selected` 조건을 뺀다).
  - 아이콘은 play, 이름은 `다시 시작`, 설명은 §0의 문구다.
  - 요청 대기 중(`execution_pending`이 `restart`)에도 같은 이름과 회전 아이콘을 쓴다.
  - 정지 중·실행 제어 불가 규칙은 그대로다.
- **의도 판정.**
  - 공통 의도 판정 `groupOn`(`04-execution.js:82`) 한 곳에서, 요청 중인 동작이 `stop`이 아니면(`start`·`restart`) 켜짐으로 센다.
  - Goal·프로젝트 전체 토글(`bulkTarget`)과 상태별 묶음 동작·대상(`groupActionOf`·`groupPlan`)은 이 판정을 그대로 쓴다. 그래서 따로 고치지 않는다.
  - 묶음·전체 전송이 보내는 동작은 지금처럼 `start`·`stop`이다.
- **재시도 흐름 정리.**
  - `rowActions`·`detailActions`(`16-board.js:24-28`, `:88-91`)는 실행 버튼만 그린다.
  - 재시도 버튼과 `50-detail.js:168-172`의 콘솔 재시도 전송을 지운다. 서버 `/task/retry`와 CLI `task retry`는 그대로다(§6).
- **일괄·전체 시작.** 묶음 일괄 시작과 Goal·프로젝트 전체 시작은 지금처럼 `start`를 보낸다. 바꾸지 않으므로 막힘을 풀지 않는다(§2).
- **번역.** 새 글자는 `core/lang/{en,ja,zh-Hans,zh-Hant}/board.json`의 기존 번역 표에 더하고, 쓰지 않게 된 `재시도` 항목은 지운다.
- **동작 열.**
  - `columns.actions`(`table.js:5`)의 기본·최소 폭을 68로 둔다.
  - 상태별·Goal별 보드의 `saved`에서 `actions`를 뺀다(`table.js:9-10`). 그러면 동작 열은 §18.4의 비저장 열 규칙(페이지 메모리, 새로 열면 바닥과 잰 내용 폭에서 시작)을 따른다.
  - 이미 저장된 값은 `readWidths`가 `saved`만 읽으므로(`table.js:60`) 무시된다.
  - MCP·계정·프로젝트 표의 동작 열 정의는 바꾸지 않는다.

## 4. 본문 여백

- 정밀 포인터 배치에서 `#content`의 오른쪽 여백을 4px로 둔다. 900px 미만의 사방 12 규칙(`30-models.css:48`)보다 뒤에 두어 그 폭에서도 4px가 되게 한다.
- 터치 배치는 지금의 16·12다. 설정·대화 화면의 `padding:0`은 더 구체적인 선택자라 그대로다.
- 스크롤바가 없는 짧은 목록에서도 4px다. 스크롤바 유무로 여백을 바꾸지 않는다.

## 5. 대화 설정 줄

- **추론을 모델 버튼에 합친다.**
  - `.design-reasoning` 묶음(`#design-reasoning`, 눈금, `#design-effort-note`, id 유지)을 `#design-model-menu` 맨 위, 검색칸 앞으로 옮긴다. `#design-effort`(hidden)와 Fast는 설정 줄의 모델 도구에 남는다.
  - `paintModels`(`24-models.js:132`)는 버튼 글자를 `<모델> · <강도>`(강도가 비면 모델만), 접근 이름을 `모델 <provider/model> · 추론 <강도>`로 그린다.
  - 슬라이더 저장 경로(`24-models.js:84-88`)와 강도 그리기(`:138-148`)는 그대로다. 강도 변경은 목록을 닫지 않는다.
  - 메뉴를 열면 지금처럼 검색칸에 포커스가 가고, 슬라이더는 Shift+Tab으로 닿는다. 포커스가 설정 줄 밖으로 나갈 때만 닫는 규칙(`:69`)은 그대로다.
  - 단계 슬라이더 모양(UI 표준 §5.9)은 바꾸지 않는다. 새 글자는 `core/lang/{en,ja,zh-Hans,zh-Hant}/chat.json`에 더한다.
  - 설정 줄의 옛 자식 배치를 고정하는 기존 단언(`console_rows_test.mjs:629-630`)은 지운다. 새 배치를 고정하는 단언은 더하지 않는다.
- **늘 한 줄.**
  - 689px 이상에서 `.design-compose-tools`를 줄바꿈하지 않게 한다. 프로젝트 버튼·막대·모델 버튼은 지금의 최소 폭(80·140·80)까지 줄고, 이름은 버튼 안에서 말줄임한다. 그래도 모자라면 그 줄이 자기 안에서 가로로 스크롤한다(휴대폰의 같은 줄 규칙과 같은 방식).
  - `38-design.css:194`의 막대 줄 전체 규칙(`flex-basis:100%`·`max-width:none`·`order:1`)과 `.design-model-tools{margin-left:auto}`를 지운다. 같은 미디어 규칙의 다른 값은 둔다.
  - 휴대폰 규칙(`38-design.css:272-279`)과 1000px 미만의 모델·추론 접힘(§20.9 `20-design-chat.md:233`)은 그대로다. 접힌 이름은 지금처럼 `모델 · <모델>`이다.
- **컨텍스트 정렬.** `.context-line`에서 값 앞에 자동 왼쪽 여백을 두어 값·비율 묶음을 오른쪽 끝에 붙인다. 간격 4px, 줄바꿈 없음, tabular-nums, 빈 비율 숨김, 휴대폰의 줄 안 가로 스크롤은 그대로다.

## 6. 하지 않는 것

1. 서버 `/task/retry`(DESIGN §18.2)와 CLI `theora task retry`, Maestro의 `retry`. 콘솔은 더 이상 보내지 않지만 다른 경로가 쓴다.
2. CLI의 `restart` 동작. CLI 시작은 지금처럼 `start`다.
3. Goal·프로젝트 전체 시작, 묶음 일괄 시작, 선행 closure의 막힘 풀기.
4. 묶음 머리의 `정지`·`시작` 글자 버튼, MCP·계정·프로젝트 표의 동작 열 폭.
5. 휴대폰 모델·추론 접힘과 컨텍스트 막대 폭 규칙, 터치 배치의 본문 여백.
6. `scrollbar-gutter` 같은 새 배치 규칙.
7. 첨부 캡처의 막대 단독 줄바꿈 원인 규명. 줄바꿈을 없애므로 따로 고치지 않는다.

## 7. Task

1. **`start-unblocks` — 막힌 Task를 다시 시작하는 실행 동작을 더한다** (~100) — DESIGN §3(특히 §3.2·§3.3), §4.2, §4.10, §5(store 쓰기 규칙). 빈틈: 1–2.
   - 완료 조건 테스트: `TestExecutionCommands`에 scenario를 더한다.
     - 실패 상한으로 막힌 Task(attempt 3, 선택 없음)에 `scope:task restart`를 보낸다. 그러면 status ready·attempt 0·선택됨이고, 그 Task 최근 run에 `operator_action` retry(by human)가 남는다. 의존이 done이 아니면 pending이다.
     - 막히지 않은 ready Task에 `restart`를 보내면 attempt·status는 그대로이고 선택만 된다.
     - 같은 막힌 Task에 `scope:task start`, `scope:goal start`를 보내도 blocked·attempt 3 그대로이고 선택만 된다. 막힌 선행을 함께 켜는 `restart`도 그 선행은 blocked 그대로다.
     - `scope:goal`·`scope:project`의 `restart`는 거부되고 아무것도 바뀌지 않는다.
     - stale generation과 generation 쓰기 trigger 실패의 `restart`에서는 status·attempt·선택이 모두 그대로다.
     - closed 대상의 `restart`는 `ErrExecutionTargetEnded`다.
   - checks: `["go","test","./core/store","-run","^TestExecutionCommands$","-count=1"]`. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/store/execution.go`, `core/store/actions.go`, `core/store/contract_execution_commands_test.go`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`.
   - touches: `core/store/execution.go`, `core/store/actions.go`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`.
   - deps: 없음.
   - DESIGN 고칠 곳(그 자리에서 다시 쓴다):
     - §4.2의 전이 표(`04-execution.md:35-36`)와 `:45`에 `restart`가 막힌 대상에 Retry를 같이 적용한다고 적는다.
     - §4.10의 `:380`(동작 목록)·`:389`·`:401`도 같이 적고, `start`·`stop`은 상태를 바꾸지 않는다고 적는다.
     - TESTS.md ExecutionCommands(`TESTS.md:247`)에 위 내용을 더한다.
   - brief — 왜: 막힌 Task를 다시 돌리려면 재시도와 시작을 따로 눌러야 하고, 두 요청이 갈라질 수 있다. 그렇다고 일반 시작이 막힘을 풀면 일괄 시작이 확인 뒤 막힌 Task까지 푼다. 무엇을: Task 범위의 `restart`만 같은 transaction에서 막힘을 풀고 선택을 저장한다. 어떻게: 기존 `Retry` 전이를 transaction을 받는 함수로 나눠 실행 선택 쓰기 안에서 부른다.

2. **`board-trim` — 막힌 행을 다시 시작 버튼 하나로 하고 동작 열과 본문 여백을 줄인다** (~180) — DESIGN §3(특히 §3.3), §13(콘솔 쓰기 경계), §14, §18.4, §18.5, §18.6, §18.7, §18.11. UI 디자인 표준 §3.7·§4·§5.1·§5.4·§9, UI/UX 원칙. 빈틈: 2–5.
   - 완료 조건 테스트:
     - `TestConsoleTables`: 다음을 본다.
       - 저장값에 `actions:128`이 있는 보드는 동작 열 사용자 폭 없이 열린다(`readWidths('board')`에 없음).
       - 보드 표를 확정해도 다음 열기에 동작 열 폭이 남지 않는다. 다른 저장 열은 지금처럼 남는다.
       - 기존 일반 표 계약 줄이 보드 정의를 빌려 쓰면, 저장 열에 해당 열이 있는 고정 fixture 정의로 옮겨 같은 단언을 유지한다.
     - `TestConsoleExecution`:
       - `executionBrowser`(`console_board_columns_test.mjs`, 지금의 행 재시도 단언 `:513-516` 자리)에서 다음을 본다.
         - 선택 없는 막힌 행, 선택된 막힌 행, `V.detailActions`의 실행 버튼을 누르면 `/execution`에 그 행 출처로 `scope:task`·`action:restart`·대상 `goal/task`가 간다.
         - 응답까지 버튼이 `aria-busy`이고 이름이 `다시 시작 요청 중…`이다.
         - 실행 중·대기 행의 시작/일시정지 요청은 지금과 같다.
       - 같은 파일에서 요청 중 의도 판정을 본다.
         - 한 Goal의 일반 미완료 Task가 모두 선택되고 그중 하나가 막혀 있다. 그 행의 `restart` 응답을 붙잡아 둔 동안 Goal·프로젝트 전체 토글은 `data-execution-action="stop"`(`전체 일시정지`)으로 남는다.
         - 응답 전에 SSE로 그 행을 대기(또는 실행 중) 묶음으로 옮겨도 그 묶음 머리 동작이 선택 상태대로 `정지`다.
         - 붙잡은 응답을 풀고 나면 같은 판정이 SSE 행 상태로 이어진다.
       - `caseConsoleExecutionScope`(`console_execution_contract_test.go:28-48`의 표)에 두 경우를 더한다.
         - 막힌 대상의 `scope:task restart`는 200·accepted이고, 그 출처 DB에서 대상이 막힘이 풀린 채 선택된다.
         - `scope:goal restart`는 400이고 DB가 바뀌지 않는다.
     - `TestConsoleNavigation`(`console_route_foreign_test.mjs:26-29`·`:34`·`:48-49`의 재시도 단언 자리): 다른 출처의 막힌 행·상세의 실행 버튼을 누르면 `/execution?project=B`에 `action:restart`가 간다. 그 자리의 기존 재시도 단언과 `:7`의 retry 반복은 지운다. answer·tell·grant 출처 단언은 그대로다.
     - 지워진 재시도 흐름의 부재와 폭·여백은 자동 단언하지 않는다(§3.3). diff 리뷰와 착륙 뒤 검수로 본다.
   - checks: `["go","test","./cmd/theora","-run","^(TestConsoleTables|TestConsoleExecution|TestConsoleNavigation)$","-count=1"]`. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `cmd/theora/console_execution.go`, `cmd/theora/console/table.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console/console.js.d/50-detail.js`, `cmd/theora/console/console.css.d/06-header.css`, `cmd/theora/console/console.css.d/30-models.css`, `cmd/theora/console/console.css.d/12-tables.css`, `core/lang/en/board.json`, `core/lang/ja/board.json`, `core/lang/zh-Hans/board.json`, `core/lang/zh-Hant/board.json`, `cmd/theora/console_execution_contract_test.go`, `cmd/theora/console_table_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_route_foreign_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console_execution.go`, `cmd/theora/console/table.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console/console.js.d/50-detail.js`, `cmd/theora/console/console.css.d/06-header.css`, `cmd/theora/console/console.css.d/30-models.css`, `core/lang/en/board.json`, `core/lang/ja/board.json`, `core/lang/zh-Hans/board.json`, `core/lang/zh-Hant/board.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - deps: `start-unblocks`.
   - DESIGN 고칠 곳(그 자리에서 다시 쓴다):
     - §18.4 열 폭(`18-console.md:111`)의 비저장 열에 보드 동작 열을 더한다.
     - §18.5(`18-console.md:135`)에 동작 열 바닥 68과 비저장을 적는다.
     - §18.6(`18-console.md:211`)과 §18.7(`18-console.md:221`)의 재시도 문장을 막힌 Task의 `다시 시작`(`restart`)으로 바꾼다.
       - 일괄·전체 시작은 `start`라 막힘을 풀지 않는다고 적는다.
       - 요청 중 의도 판정은 `stop`이 아닌 요청(`start`·`restart`)을 켜짐으로 센다고 적는다.
     - §18.11 `/execution` 행(`18-console.md:408`)에 `restart`는 task 범위만 받는다고 적는다.
     - UI 표준 §3.7에 본문 여백(정밀 포인터 오른쪽 4) 줄을 더한다.
     - TESTS.md ConsoleTables(`:338`)·ConsoleExecution(`:340`)·ConsoleNavigation(`:333`)에 위 내용을 더한다.
   - brief — 왜: 막힌 행에 재시도·시작 두 버튼이 있어 동작 열이 넓고, 저장된 128이 남으며, 스크롤바 옆 여백이 크다. 무엇을: 막힌 행·상세는 `restart`를 보내는 `다시 시작` ▶ 하나로 하고, 요청 중 의도 판정은 `restart`를 켜짐으로 센다. 동작 열은 68에서 저장 없이 시작하고, 정밀 포인터 본문 오른쪽 여백은 4px로 한다. 어떻게: 기존 실행 버튼·`/execution` 요청 경계, 공통 의도 판정 `groupOn`, 공통 표 틀의 비저장 열 규칙을 쓴다.

3. **`compose-row` — 대화 설정 줄을 한 줄로 두고 추론을 모델 버튼에 합친다** (~150) — DESIGN §3(특히 §3.3), §14, §20.9. UI 디자인 표준 §3.7·§5.7·§5.9·§9, UI/UX 원칙(원칙 8 포함). 빈틈: 6–8.
   - 완료 조건 테스트:
     - `TestConsoleScreen`(`console_rows_test.mjs`의 슬라이더 단언 `:198-209`·`:326-327` 자리): 다음을 본다.
       - 모델 버튼으로 목록을 연 뒤 `#design-reasoning` 값을 바꾸면 `/design/model`에 그 강도가 저장된다.
       - 모델 버튼 글자와 접근 이름이 새 강도를 보이고, 목록은 열린 채다.
       - 강도가 빈 모델에서는 버튼이 모델 id만 보인다.
       - 기존 저장 payload·눈금 단언은 그대로다.
     - `TestConsoleChat`(`console_chat_test.mjs`의 모델 목록 키보드 단언 자리): 다음을 본다.
       - 버튼에서 ArrowDown으로 열면 검색칸에 포커스가 간다.
       - 포커스를 슬라이더로 옮겨 강도를 바꿔도 목록이 열린 채이고 저장이 한 번 간다.
       - 검색칸의 Esc와 모델 고르기는 목록을 닫고 버튼으로 포커스를 돌려준다.
     - 메뉴 안 배치·설정 줄 구성·폭·정렬은 자동 단언하지 않는다(§3.3). diff 리뷰와 착륙 뒤 검수로 본다.
   - checks: `["go","test","./cmd/theora","-run","^(TestConsoleScreen|TestConsoleChat)$","-count=1"]`. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/18-settings-menus.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - deps: 없음.
   - DESIGN 고칠 곳(그 자리에서 다시 쓴다):
     - §20.9의 설정 줄 문장(`20-design-chat.md:229`)을 고친다. 오른쪽은 Fast·`모델 · 강도` 버튼이고, 689 이상은 늘 한 줄이며, 모자라면 줄 안에서 가로로 스크롤한다. 689–800 막대 줄 전체 규칙은 지운다.
     - §20.9의 모델 선택 문장(`:237`)에 슬라이더가 모델 목록 맨 위에 있다고 적는다.
     - §20.9의 컨텍스트 문장(`:262`)에서 800 미만 규칙을 지우고 라벨 왼쪽·값/비율 오른쪽 정렬을 적는다.
     - UI 표준 §5.7(`ui-design-standard.md:320-321`)을 같은 내용으로 고친다. §5.9(`:335-339`)에는 대화에서는 모델 목록 맨 위에 둔다고 더한다.
     - TESTS.md ConsoleScreen(`:330`)·ConsoleChat(`:350`)에 위 내용을 더한다.
   - brief — 왜: 추론 슬라이더가 설정 줄 폭을 차지해 좁은 대화 칸에서 줄이 갈라지고, 막대가 혼자 줄을 차지하며, 비율이 막대 끝에 닿지 않는다. 무엇을: 강도는 모델 버튼 글자와 목록 맨 위 슬라이더로 옮긴다. 설정 줄은 689 이상에서 늘 한 줄로 두고, 컨텍스트 값·비율은 오른쪽 끝에 맞춘다. 어떻게: 기존 모델 popover·슬라이더 코드와 id를 그대로 옮기고 기존 CSS 규칙을 고친다.
