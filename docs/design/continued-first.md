# 이어 갈 Task를 먼저 돌리고 대기로 보인다 (continued-first)

엔진 재시작이나 교체 뒤 이어 가야 하는 Task는 같은 Goal 우선순위 안에서 새 Task보다 먼저 시작합니다. 열린 run 없이 기다리는 동안 보드에서는 '대기'로 보이고, 파일 대기 힌트는 `G-356 T-933`처럼 번호로 표기됩니다.

## 0. 결과

**처음 요청:** "파일 대기중인게 초록색이네?" 보드 실행 중 묶음에서 G-355 T-931 행이 `파일 대기: cross-chat-goal-edit/goal-show` 힌트를 단 채 청록 배경으로 칠해져 있었다(첨부 화면).

**앞선 대화에서 관찰한 것** (`theora status`·`theora log`, 2026-10-23):
- 16:47 무렵 자동 재빌드로 엔진이 교체됐다. 이때 T-931의 implement-r2(run 10742)가 `interrupted`로 닫혔다.
- T-931은 `running`을 유지한 채 `continued`에 들어갔다.
- 같은 파일을 고치는 G-356 T-933(뒤에 goal-review가 있어 사슬이 더 김)과 G-360 T-941이 먼저 시작했다.
- 그래서 T-931은 run 없이 20~30분을 기다렸다.

**사람이 정한 것:**
1. 엔진 순서: 같은 Goal 우선순위 안에서는 이어 갈 Task를 먼저 시작한다. 더 높은 우선순위 Goal의 Task만 앞지를 수 있다.
2. run 없이 기다리는 running Task는 보드에서 대기 묶음으로 옮긴다. 단계 사이 짧은 틈에 행이 잠깐 대기로 옮겨질 수 있다는 점은 받아들인다.
3. 파일 대기 힌트는 `G-356 T-933`처럼 번호로 바꾼다.
4. 엔진 교체로 run이 끊기는 것 자체는 두고, 교체 뒤 바로 이어 붙인다.

**결과(관찰 가능한 상태):**
- **엔진 순서:** 계약 1에서 process continued Task(`running`이고 `continued`에 있지만 active job이 없는 Task)가 있으면, 같은 Goal 우선순위(순위 없음끼리 포함)의 새 후보보다 먼저 자리와 touches를 받는다. 이때 새 후보의 사슬 길이나 요청 순서는 따지지 않는다. 더 높은 순위의 새 후보는 여전히 먼저 받는다.
- **보드 표시:** 계약 1 보드에서 `status=running`인데 `execution.active`가 거짓이고 일시정지 확인 중(`stopping`)도 아닌 행을 대기로 보인다. 화면 상태가 pending이 되어 대기 묶음·대기 배지·점에 들어가고 청록 배경이 없다. 실제로 run이 열린 행만 실행 중 묶음에 남고 청록 배경을 쓴다.
- **파일 대기 힌트:** 실행 선택 자료가 있는 행의 파일 대기 힌트도 선행 힌트와 같은 참조 변환을 쓴다. 같은 Goal이면 `T-n`, 다른 Goal이면 `<접두>-n T-n`, 찾을 수 없으면 ID 그대로다.

**검사:**
- **리뷰 전 필수(implementer, attempt worktree):** `go test ./core/engine -run TestTaskAdmission -count=1`이 exit 0이어야 한다. `caseExecutionAdmission` 표의 다음 두 줄을 확인한다.
  - 같은 순위·같은 touches에서 process continued가 사슬이 더 긴 새 후보보다 먼저 시작한다.
  - 더 높은 순위의 새 후보는 continued보다 먼저 시작한다.
  - 설계자가 2026-10-23 현재 main에서 같은 명령을 실행했고 exit 0이었다.
- **리뷰 전 필수(implementer, attempt worktree):** `go test ./cmd/theora -run TestConsoleExecution -count=1`이 exit 0이어야 한다. `console_board_columns_test.mjs`에서 다음을 확인한다.
  - run 없는 running 행은 `data-status="pending"`이고 대기 묶음에 있다.
  - active 행은 실행 중 묶음에 남는다.
  - stopping 행과 실행 선택 자료가 없는 running 행은 running으로 남는다.
  - 파일 대기 힌트는 번호로 표기된다.
  - 설계자가 2026-10-23 현재 main에서 같은 명령을 실행했고 exit 0이었다.
  - 이 두 명령은 엔진이 기록하는 candidate gate의 affected 테스트에 포함된다.
- **착륙 뒤 운영 관찰(운영자 코리스, 운영 콘솔):** REVIEW-PROTOCOL §8에 따라 보드 상태별 보기를 직접 확인한다.
  - run 없이 기다리는 running Task는 대기 묶음에 있고 배경색이 없어야 한다.
  - 실제로 도는 Task만 청록이어야 한다.
  - 파일 대기 힌트가 `G-n T-n`으로 보여야 한다.
  - 증거는 대화에 남긴 화면 캡처다.
- **착륙 뒤 운영 관찰(운영자 코리스, 운영 엔진):** 다음 자동 교체 뒤 `theora log`를 본다. 이어 갈 Task가 같은 순위의 다른 새 Task보다 먼저 다시 시작했는지 확인한다. 증거는 그 로그 줄이다.

## 1. 부족한 것

1-1. 엔진 정렬에 이어 가기 키가 없다.
- `core/engine/run_control.go:160-174`은 active 없는 continued를 후보 목록 앞에 넣는다.
- 그런데 계약 1이면 `:175-177`에서 `orderExecution`으로 다시 정렬한다.
- `core/engine/execution.go:71-84`의 비교는 순위 → 사슬 길이(`chains`) → Goal 최초 요청 순서 → Task seq뿐이다. 그래서 continued가 앞에 있던 순서가 사라진다.
- `execution.go:49-51`의 `readExecution`은 이미 같은 조건(`Running && continued && active 없음`)으로 continued를 식별한다. 다만 그 사실을 `control`에 남기지 않는다.
- `control` 구조체는 `core/engine/run_control.go:11-24`에 선언되어 있고(`priority`·`chains`·`order`·`seq`·`live` 등), 이 여부를 담을 필드가 없다. 값을 채우는 곳은 `execution.go:21`(`control{...}` 생성)과 `:44-51`이다.
- (관찰) `core/graph/priority.go:93-118`의 `PriorityAdmission`은 입력 후보 순서대로 시작·보류를 정한다. 따라서 정렬만 바꾸면 admission 판단에 반영된다.

1-2. DESIGN이 지금 규칙을 정본으로 적고 있다.
- `docs/core/design/04-execution.md:159`: "선택된 paused나 process continued를 새 후보보다 무조건 앞세우지 않는다."
- `:328`: 일반 후보 순서를 순위 → 사슬 길이 → 최초 요청 순서 → Task seq로만 적는다.
- (관찰) 계약 0은 `:358`에서 이미 "허용된 continued를 신규 후보보다 앞에 둔다"이다.

1-3. 기존 엔진 테스트가 반대 동작을 단언한다.
- `core/engine/contract_execution_test.go:14`의 "paused and continued do not jump earlier requests"를 본다.
- 그 안의 `testExecutionWaiting`(`:73-124`)은 continued 분기(`paused=false`)에서 g1/old continued가 먼저 요청된 g5/new를 앞지르지 않는다고 단언한다(`:107-109`).
- 두 Task 모두 순위가 없으므로 같은 순위다. 새 규칙에서는 이 continued 분기가 실패해야 맞다.

1-4. 보드 화면 상태가 run 유무를 보지 않는다.
- `cmd/theora/console/views.js.d/14-base.js:16`의 `taskStatus`는 `execution.active`면 running, 아니고 ready면 pending, 나머지는 원래 status를 돌려준다.
- 따라서 `status=running`이면 run이 없어도 running이다.
- 서버의 `active`는 열린 run이 있고 running일 때만 참이다(`cmd/theora/console_execution_view.go:34`). stopping은 running이고 선택이 해제된 경우다(`:37`).
- 청록 배경은 `tr[data-task][data-status=running]`에 칠해진다(`console/console.css.d/02-base.css:32`).
- 상태별 묶음도 `taskStatus`로 나뉜다(`console/console.js.d/28-board.js:100`). 묶음 머리 정지·시작 대상도 같다(`console/console.js.d/04-execution.js:84-92,103`).

1-5. DESIGN §18.5가 지금 화면 상태 규칙을 적고 있다.
- `docs/core/design/18-console.md:99`: 대기는 pending·ready를 합친다고 적는다.
- `:118`: "화면 상태는 execution.active면 running, 아니고 ready면 pending, 나머지는 원래 status다"라고 적는다.
- `:120`: running인 Task만 `--running-bg`를 쓴다고 적는다.

1-6. 실행 선택 자료의 파일 대기 힌트는 ID를 그대로 보인다.
- `views.js.d/16-board.js:68`은 `t.waits.join(', ')`이다.
- 실행 선택 자료가 없는 분기 `:76`은 `refs(t.waits)`로 번호 변환을 한다. 변환 함수는 `:61`, `refLabel`은 `:55-58`이다.
- DESIGN `18-console.md:118`은 "실행 선택 자료의 파일 대기 힌트는 `waits` 값을 그대로 나열한다"이다.
- 기존 테스트 `cmd/theora/console_board_columns_test.mjs:167,170,199`가 원래 ID 표기를 단언한다.

## 2. 엔진 순서

1. `control` 구조체(`run_control.go:11-24`)에 process continued 여부를 담는 판단용 필드 하나(예: `continued map[taskKey]bool`)를 선언한다.
   - 이 필드는 메모리 안의 판단 자료이며 저장하지 않는다. 판단마다 `readExecution`이 `continued`·`active`에서 다시 계산한다. store 필드·표·schema·설정은 만들지 않는다.
   - `run_control.go`에서는 이 선언만 바꾼다. `controlCandidates`·`allows` 등 이 파일의 동작은 고치지 않는다.
2. `readExecution`(`execution.go`)은 `control` 생성(`:21`)에서 이 맵을 만들고, `execution.go:49`와 같은 조건(`task.Status == Running && e.continued[key] != nil && e.active[key] == nil`)일 때 그 키를 표시한다.
3. `orderExecution`의 일반 후보 비교 순서는 Goal 우선순위 → **process continued 먼저** → 사슬 길이 → Goal 최초 요청 순서 → Task seq로 바꾼다.
   - 우선순위 비교는 지금처럼 순위 있는 후보를 작은 순위 순으로 먼저 두고, 순위 없음끼리는 같은 순위로 본다.
   - 비교 Task(`Isolated`)는 지금처럼 일반 후보 뒤에 둔다.
4. `controlCandidates`(`run_control.go:156-179`)와 `executionReady`(`execution.go:88-100`)는 같은 `orderExecution`을 쓰므로 동작을 고치지 않는다.
5. 시작·보류·자리 양보는 바뀐 순서로 기존 `PriorityAdmission`이 정한다. 자리 양보 규칙(§4.5: 같은 순위 점유는 멈추지 않음)은 그대로다. 이어 갈 Task가 실행 중인 같은 순위 Task를 멈추게 하지는 않는다. 아직 시작하지 않은 새 후보보다 먼저 자리와 touches를 받을 뿐이다.
6. paused(사용자 종료·자리 양보로 멈춘 Task)는 이 키에 들지 않는다. 지금처럼 새 후보와 같은 순서로 경쟁한다. 사용자가 멈춘 Task는 사용자가 다시 시작하는 것이 실행 의도이기 때문이다. 자리 양보로 멈춘 Task는 이미 더 높은 순위에 밀린 것이다.
7. DESIGN 고치기:
   - §4.5 `04-execution.md:159`: process continued는 같은 순위 안에서 새 후보보다 앞에 둔다. 선택된 paused는 앞세우지 않는다고 고쳐 쓴다.
   - §4.10 `:328`: 순서 목록에 continued 키를 넣는다.
   - 이유도 한 문장으로 적는다. 반쯤 고친 worktree를 다른 Task가 먼저 고치면 head sync와 충돌 round 비용이 생긴다는 점이다.

## 3. 보드 표시

1. `taskStatus`(`14-base.js:16`)는 다음 순서로 판정한다.
   - `execution.active`면 running.
   - 아니고 `execution`이 있고 `status=running`이며 `execution.stopping`이 아니면 pending.
   - 아니고 ready면 pending.
   - 나머지는 원래 status.
2. 경계는 이렇다.
   - 실행 선택 자료가 없는 행(계약 0 등)은 run 유무를 알 수 없으므로 원래 status를 그대로 쓴다.
   - stopping 행은 엔진이 worker 종료 확인 전까지 슬롯·touches를 유지하므로(§4.10) 실행 중 묶음에 남긴다. 힌트는 지금처럼 `일시정지 중 · 중단·정리 확인 대기`다.
3. 배지·점·묶음·그래프 카드·상세·행 aria-label·`data-status`는 이미 `taskStatus`를 쓰므로 자동으로 따라간다. 청록 배경도 CSS(`02-base.css:32`)를 고치지 않고 `data-status`로 따라간다.
4. 힌트와 실행 동작 판정은 계속 원래 status를 쓴다.
   - 그래서 대기로 보이는 continued 행의 힌트는 기존 분기(`16-board.js:68-71`)를 따른다. 파일 겹침이 있으면 `파일 대기: …`, 없으면 `실행 대기`다.
   - 행의 일시정지 버튼(선택됨)도 그대로다.
5. 묶음 머리 버튼은 화면 상태를 따른다. 대기 묶음의 `시작` 대상에 이미 선택된 continued 행이 포함된다. 이 요청은 기존 선택을 다시 기록할 뿐이다(§4.10 중복 시작은 기존 순서 유지). 실행 중 묶음의 `정지` 대상에서는 빠지며, 그 행은 행 버튼으로 멈춘다. `04-execution.js`는 고치지 않는다.
6. 단계 사이 짧은 틈(열린 run이 닫히고 다음 run이 열리기 전)에는 행이 잠깐 대기로 옮겨질 수 있다. 사람이 고르면서 받아들인 대가다.
7. DESIGN §18.5 고치기:
   - `18-console.md:118`: 화면 상태 규칙을 위 1로 고쳐 쓴다.
   - `:99`: 대기 묶음이 run 없는 running도 합친다고 적는다.
   - `:120`: 청록 배경이 실제 열린 run이 있는 Task에만 칠해진다는 뜻이 드러나게 고친다.
8. 화면 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md)을, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다. 새 색·배치·문구는 만들지 않는다.

## 4. 파일 대기 힌트

1. `taskHint`의 실행 선택 분기(`16-board.js:68`)는 `t.waits.join(', ')` 대신 같은 함수 안의 `refs(t.waits)`를 쓴다. `:76`과 같은 표기가 된다.
2. 이 변환은 `tasks` 목록에서 같은 프로젝트의 `goal/task`를 찾는다. 같은 Goal이면 `T-n`, 다른 Goal이면 `<접두>-n T-n`, 못 찾으면 ID 그대로다(`:55-61`).
3. DESIGN `18-console.md:118`의 "그대로 나열한다"는 같은 참조 변환을 쓴다고 고친다.

## 5. 검사 소유

- 엔진 순서는 Task `continued-order`의 표 두 줄이 맡는다. `caseExecutionAdmission`의 기존 continued 분기를 새 규칙에 맞게 바꾸는 일도 같은 Task가 한다.
- 화면 상태와 힌트는 Task `continued-wait-row`의 `console_board_columns_test.mjs`가 맡는다.
- 색은 DESIGN §3.3에 따라 단언하지 않는다. 색은 `data-status`와 묶음 소속으로 대신 확인하고, 실제 색은 착륙 뒤 화면 검수로 본다.

## 6. 하지 않는 것

1. 엔진 교체로 run이 끊기는 것 자체는 막지 않는다. 교체를 Task가 없을 때까지 미루기, 사람이 교체 누르기, run이 교체를 견디게 하기가 여기에 해당한다. 필요하면 §15를 고치는 별도 Goal로 한다.
2. 선택된 paused(사용자 종료·자리 양보)의 순서는 바꾸지 않는다.
3. 이어 갈 Task를 위해 실행 중인 같은 순위 Task를 멈추는 자리 양보는 만들지 않는다.
4. 계약 0의 순서는 바꾸지 않는다(이미 continued 먼저).
5. 헤더 상태 요약 숫자는 바꾸지 않는다. 서버 counts의 running·pending+ready를 그대로 쓰므로, run 없는 running 행은 헤더의 실행 중 수에도 대기 수에도 들지 않는다.
6. 그래프 lane·Goal 머리의 `파일 대기 <접두>-n` 칩 표기는 바꾸지 않는다. 이미 번호 표기다.
7. 대기 묶음 `시작`에서 이미 선택된 행을 빼는 일, 묶음 머리 버튼 규칙 변경은 하지 않는다.

## 7. Task

1. **`continued-order` — 이어 갈 Task를 같은 순위 안에서 먼저 시작한다** (약 105줄) — §2, §5. 부족한 것: 1-1, 1-2, 1-3.
   - 완료 조건 테스트: `go test ./core/engine -run TestTaskAdmission -count=1`. `caseExecutionAdmission`에 표 줄 두 개를 더한다.
     - (a) "process continued precedes same-rank longer chain": 순위 없는 g1/old를 process continued로 두고(touches `same.txt`), 먼저 선택된 다른 Goal의 새 후보가 같은 `same.txt`를 고치며 후행이 있어 사슬이 더 길게 한다. `MaxParallelTasks=2`에서 한 번 tick한다. old가 시작하고(같은 attempt) 새 후보는 active가 아니어야 한다.
     - (b) "higher-rank new task precedes process continued": 같은 구성에서 새 후보의 Goal에만 우선순위를 준다. 새 후보가 시작하고 old는 active가 아니어야 한다.
     - 기존 `testExecutionWaiting`의 continued 분기(`contract_execution_test.go:107-109`)는 새 규칙과 반대이므로, continued 분기를 떼어 내고 상위 줄 이름을 paused만 가리키게 바꾼다. paused 분기의 단언("paused가 먼저 요청된 새 후보를 앞지르지 않음")은 유지한다. 이 삭제·개명은 이 Task가 요구한다.
     - 정렬 키를 빼면 (a)가 실패하고, 키를 순위보다 앞에 두면 (b)가 실패해야 한다.
   - 변경 허용 경로: `core/engine/execution.go`, `core/engine/run_control.go`, `core/engine/contract_execution_test.go`, `docs/core/design/04-execution.md`.
   - touches: `core/engine/execution.go`, `core/engine/run_control.go`, `docs/core/design/04-execution.md`.
   - deps: 없음.

   brief — 왜: 재시작·교체 뒤 반쯤 고친 Task가 사슬이 긴 새 Task에 밀려 오래 기다리고, 그동안 다른 Task가 같은 파일을 먼저 고쳐 head sync·충돌 비용이 생긴다. 무엇을: 같은 Goal 우선순위 안에서 process continued가 새 후보보다 먼저 자리·touches를 받는다. 어떻게: `run_control.go`의 `control` 구조체에 비영속 판단용 필드 하나를 선언하고(이 파일의 다른 동작은 그대로), `readExecution`이 이미 쓰는 continued 판정으로 그 필드를 채우며, `orderExecution` 비교에서 순위 바로 다음 키로 쓴다. 시작·보류는 기존 `PriorityAdmission`이 입력 순서대로 정한다. DESIGN §4.5·§4.10 문장을 같은 Task에서 고쳐 쓴다.

2. **`continued-wait-row` — run 없는 running Task를 대기로 보인다** (약 70줄) — §3, §4, §5. 부족한 것: 1-4, 1-5, 1-6.
   - 완료 조건 테스트: `go test ./cmd/theora -run TestConsoleExecution -count=1`(`console_board_columns_test.mjs`).
     - (a) `V.taskStatus`가 `{status:'running',execution:{selected:true,active:false}}`에 `pending`을 돌려준다.
     - (b) `{status:'running',execution:{active:true}}`에는 `running`을 돌려준다.
     - (c) `{status:'running',execution:{stopping:true,active:false}}`에는 `running`을 돌려준다.
     - (d) 실행 선택 자료 없는 `{status:'running'}`에는 `running`을 돌려준다.
     - (e) 상태별 보기에서 run 없는 running 행이 대기 묶음(`#group-pending` 쪽)에 `data-status="pending"`으로 그려지고, active 행은 실행 중 묶음에 `data-status="running"`으로 남는다.
     - (f) 실행 선택 자료가 있는 행의 파일 대기 힌트가 다른 Goal이면 `파일 대기: <접두>-n T-n`, 같은 Goal이면 `T-n`으로 보인다. 기존 표 줄 `:167,:170`과 `:199`의 원래 ID 단언은 이 표기로 바꾼다.
     - 색·px는 단언하지 않는다.
   - 변경 허용 경로: `cmd/theora/console/views.js.d/14-base.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console_board_columns_test.mjs`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/console/views.js.d/14-base.js`, `cmd/theora/console/views.js.d/16-board.js`, `docs/core/design/18-console.md`.
   - deps: 없음.

   brief — 왜: 화면 상태가 lifecycle status만 보고 run 유무를 보지 않아, 파일 대기 중인 Task가 실행 중 묶음에 청록으로 칠해진다. 실행 선택 쪽 파일 대기 힌트만 ID를 그대로 보인다. 무엇을: 열린 run이 있는 Task만 실행 중으로, run 없는 running(일시정지 확인 중 제외)은 대기로 보이고, 파일 대기 힌트를 번호로 표기한다. 어떻게: 한 곳의 `taskStatus` 판정만 고친다. 그러면 배지·점·묶음·그래프·상세·`data-status`·CSS 배경이 따라간다. 힌트는 같은 함수 안의 기존 `refs` 변환을 재사용한다. DESIGN §18.5 문장을 같은 Task에서 고쳐 쓴다.
