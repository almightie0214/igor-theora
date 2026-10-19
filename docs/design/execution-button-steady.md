# Task 실행 버튼을 요청 뒤 깜빡임 없이 새 상태로 바꾼다 (execution-button-steady)

## 0. 결과

사용자 요청(2026-10-20): Task 시작 버튼을 누르면 한 번 문구가 나오면서 버튼 위치가 바뀌었다가 돌아오고, 그 뒤 0.5~1초 후에 버튼이 일시정지로 바뀐다. 이 흔들림과 되돌아감을 없앤다.

- Task 시작·일시정지 버튼(표의 아이콘 버튼과 상세의 라벨 버튼)을 누르면 버튼은 그 자리·크기 그대로 비활성·요청 중 표시가 되고, 화면 데이터가 그 요청을 반영한 상태가 될 때 곧바로 새 상태(시작 → 일시정지, 일시정지 → 시작 또는 `일시정지 중…`)로 바뀐다. 중간에 클릭 전 상태로 돌아가지 않는다.
- 요청 중 표시는 버튼 안에서만 한다. 버튼 옆에 문구를 붙이지 않아 버튼과 같은 줄의 다른 요소가 밀리지 않는다(uiux 원칙 "표시가 컨트롤을 밀지 않는다"). 표의 아이콘 버튼은 같은 28px 상자 안에서 아이콘이 `spinner`로 바뀌고, 라벨 버튼은 보이는 text가 클릭 전 라벨 그대로다. 요청 중이라는 사실은 `aria-busy`와 접근 가능한 이름(`… · 시작 요청 중…`)이 말한다.
- 요청이 오류로 끝나면 지금처럼 바로 요청 중 표시를 풀고 오류를 보인다.
- 프로젝트·Goal 묶음 버튼(전체 시작·전체 일시정지·자동시작)도 같은 요청 대기 규칙을 쓴다(같은 `execution.js` 경로).
- 요청 중인지는 버튼을 그리는 그 행(표 행·상세 Task·Goal 탭 Task·묶음 대상)의 데이터로 정한다. 성공 응답 뒤에도 그 행의 generation이 응답 generation보다 작으면 요청 중이고, 같거나 크면 그 행의 새 상태로 그린다. 그래서 상세나 Goal 탭이 먼저 새 상태를 받아도 아직 낡은 표 행은 요청 중으로 남고 클릭 전 상태로 되돌아가지 않는다.
- 확인: 실제 `execution.js`·`views.js`를 실행하는 콘솔 테스트에서 (1) 성공 응답 뒤 행 generation이 응답 generation보다 작으면 그 행은 요청 중이고, 같거나 큰 행은 요청 중이 아니다, (2) 같은 대상에 대해 generation이 다른 두 행을 decorate하면 각각 자기 generation으로 판정된다, (3) 오류 응답은 즉시 풀린다, (4) 요청 중 Task 버튼 옆에 문구 요소가 없고 표 아이콘 버튼은 `spinner` 아이콘이다를 단언한다.

### 관측 (2026-10-20, main 9866e47d 코드)

클릭부터 일시정지 표시까지 세 번 그린다.

1. 클릭: `console.js` `taskCommand` → `execution.js` `command`가 `pending`에 대상 키를 넣고 `paint()`. `views.js` `taskExecution`이 버튼을 비활성으로 그리며 라벨을 `시작 요청 중…`으로 바꾸고(라벨 버튼), 버튼 옆에 `<small>요청 처리 중</small>`을 붙인다. `.task-execution`이 inline-flex라 이 문구가 폭을 늘려 버튼 위치가 바뀐다.
2. POST `/execution` 응답: `console_execution.go` `execute`는 접수(`accepted`)와 `generation`·`control`만 돌려준다(DESIGN §18 계약 1: 응답으로 행 상태를 덮지 않는다). `execution.js` `send`의 `finally`가 응답 즉시 `pending`을 지우고 `paint()`. 이때 행 데이터는 아직 `execution.selected=false`라 버튼이 다시 `시작`으로 그려지고 문구가 사라져 위치가 돌아온다.
3. 저장 commit → `change_hub` → `screenSource.rebuild`(프로젝트 snapshot 재조회) → SSE `rows` → `console.js` `screenRows`가 `selected=true` 행을 받아 그제야 `일시정지`로 그린다. 2와 3 사이가 사용자가 본 0.5~1초다.

Task 행의 `execution`에는 그 행을 만든 시점의 출처 control generation이 `execution.generation`으로 들어 있다(`console_execution_view.go` `consoleExecutionRow`). 묶음 대상은 `execution_control.generation`을 가진다. 화면마다(표·상세·Goal 탭) 이 값이 따로 갱신되므로(Goal 읽기 `loadGoal`은 `state.goal`만 바꾸고 표 행은 SSE rows가 바꾼다), 출처 단위의 관측 하나로 대기를 풀면 먼저 갱신된 화면이 아직 낡은 다른 화면의 버튼까지 풀어 되돌아감이 남는다.

`console_project_route_test.mjs`의 실행 명령 블록은 지금 "응답 직후 `execution_busy=false`"를 단언한다(`'stop waits for actual shutdown'` 메시지의 단언). 이 Goal에서 그 단언이 바뀐다.

## 1. 부족한 것

1. 요청 대기가 서버 응답 시점에 풀려, 화면 데이터가 따라오기 전까지 버튼이 클릭 전 상태로 되돌아간다.
2. 요청 중 문구가 버튼 옆에 붙어 버튼 위치가 흔들린다.

## 2. Task

### button-steady — 요청 대기를 행 generation 도달까지 유지하고 요청 중 표시를 버튼 안에 둔다

읽을 것: 본 설계 §0~2, DESIGN §18의 "계약 1: Task 실행 선택"(`docs/core/design/18-console.md`), `docs/core/uiux-principles.md` 125행 부근(표시가 컨트롤을 밀지 않는다).

- `execution.js`: 성공 응답이면 그 대상의 요청 대기를 지우지 않고 응답 generation을 붙여 둔다. 오류(HTTP 오류·`error`·`state_error`·출처 불일치·generation 없음)면 지금처럼 바로 지운다. 응답 시점 `paint()`는 지금처럼 한다.
- `decorate(t)`와 `command(t)`는 받은 행의 generation(`t.execution?.generation`, 없으면 `t.execution_control?.generation`)이 그 대상의 응답 generation 이상이면 요청 중이 아니라고 본다. 응답 전(응답 generation 없음)에는 지금처럼 요청 중이다. 이 판정은 행마다 하며 다른 화면의 판정이 대기 항목을 지우지 않는다(대기 항목은 같은 대상의 다음 명령이 덮어쓴다).
- 같은 대상의 클릭 차단·다른 대상·같은 출처의 큐 전송·`generations`(다음 요청의 `expected_generation`) 규칙은 그대로다. `accept`·`observe`·`console.js`의 관측 경로는 바꾸지 않는다.
- `views.js` `taskExecution`: 요청 중(`execution_busy`이고 `stopping` 아님)에는 옆 문구(`요청 처리 중`)를 그리지 않는다. 아이콘 버튼은 `icons.spinner`, 라벨 버튼은 클릭 전 라벨(`시작`/`일시정지`)을 보인다. 접근 가능한 이름의 라벨 부분은 `시작 요청 중…`/`일시정지 요청 중…`이다. `x.stopping`과 실행 제어 불가의 문구는 지금 그대로다.
- `views.js` `bulkExecution`도 요청 중 보이는 text를 바꾸지 않는다(아이콘 버튼은 `spinner`, 라벨 버튼은 원래 text, 접근 가능한 이름에 요청 중).
- 시간 상한·재조회·polling을 더하지 않는다. 새 행이 오지 않는 동안 그 버튼은 요청 중으로 남는다(SSE rows·재연결 base·상세 읽기가 새 행을 준다).

생산 변경 예상: JS 약 10~25줄. 새 API·저장·설정·CSS 색은 없다.

테스트 (기존 계약 테스트 안에서 고치고 더한다):
- `cmd/theora/console_project_route_test.mjs` 실행 명령 블록: 응답 직후 `execution_busy=false` 단언을 "응답 generation보다 낮은 generation의 행은 busy, 같거나 높은 행은 busy 아님"으로 바꾸고, 같은 대상의 낮은·높은 generation 행을 번갈아 decorate해도 각자 판정됨, 오류 응답 즉시 해제를 단언한다. 블록의 이후 명령이 같은 대상을 다시 누르는 곳은 그 시점 행 generation을 맞춰 준다. 기존 "응답이 행을 덮지 않는다(`applied.length===0`)" 단언은 그대로다.
- 같은 파일의 화면 검사: 표 행에서 Task 시작 클릭 뒤 응답 전과 응답 후 SSE rows 전에 버튼이 같은 `data-execution-action`(클릭 전 값)·비활성·`aria-busy`이고 `.task-execution` 안에 `small`이 없으며 아이콘이 `spinner`이다. 응답 generation 이상의 `selected=true` 행이 오면 `data-execution-action="stop"`이 된다.
- 전체 검사는 gate가 한다.

DESIGN:
- §18 "계약 1: Task 실행 선택" 첫 항목: "동일 대상 요청 중에는 이유와 함께 비활성화" → 동일 대상 요청 중에는 버튼 자리·크기를 유지한 채 비활성·진행 표시(아이콘은 회전 아이콘, 라벨은 그대로)로 두고 옆 문구를 붙이지 않는다. 지원하지 않는 출처·정지 중은 이유를 보인다.
- 같은 절 `/execution` 응답 항목: 성공 응답 뒤에도 버튼은 그것을 그리는 행의 generation이 응답 generation에 닿을 때까지 요청 중이다. 오류 응답은 바로 푼다. 응답으로 행 상태를 덮지 않는 규칙은 그대로다.

변경 허용 경로:
- `cmd/theora/console/execution.js`
- `cmd/theora/console/console.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_project_route_test.mjs`
- `docs/core/design/18-console.md`
- `docs/core/TESTS.md`
- `core/policy/tests_test.go`

touches: `cmd/theora/console/execution.js`, `cmd/theora/console/views.js`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`. deps: 없음.

완료 조건:
- 실제 `execution.js`·`views.js`를 실행하는 테스트가 §0 확인 (1)~(4)를 통과한다.
- 성공 응답과 응답 generation 이상의 행 사이에 Task 버튼이 클릭 전 상태로 활성화되어 그려지지 않는다.

brief — 왜: 시작을 누르면 옆 문구로 버튼이 밀렸다가 돌아오고, 서버 응답 즉시 요청 대기가 풀려 SSE가 새 상태를 줄 때까지 0.5~1초 동안 버튼이 `시작`으로 되돌아간다. 무엇을: 버튼을 그리는 행의 generation이 응답 generation에 닿을 때까지 요청 중으로 두고, 요청 중 표시는 버튼 안(회전 아이콘·aria)에만 둔다. 어떻게: `execution.js`가 성공 응답의 generation을 대상별로 붙여 두고 `decorate`·`command`가 받은 행의 generation과 비교하며, `taskExecution`·`bulkExecution`의 요청 중 문구·라벨 교체를 없앤다.

## 3. 착륙 뒤 운영자 확인

- 콘솔 Task 표와 상세에서 시작·일시정지를 눌러 버튼이 제자리에서 회전 아이콘(또는 같은 라벨의 비활성)으로 있다가 곧바로 새 상태가 되는지, 중간에 `시작`으로 되돌아가지 않는지 본다.
