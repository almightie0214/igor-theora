# Goal 우선순위 목록으로 Task 실행 순서를 정한다 (goal-priority)

_revision 5 (2026-10-23): r4 PASS의 비차단 지적 반영 — 확인 3(차)의 막는 범위를 보류 후보와 touches가 겹치는 후보로 좁히고, 자리 예약은 시작 자리 수 0 사례로 따로 적는다._

_revision 4 (2026-10-23): r3 지적 반영. (가) 보류 후보가 쓸 자리는 멈추는 Task가 내줄 자리인데 지금 빈 자리에서 또 빼서, 바로 시작할 수 있는 더 높은 후보까지 막았다 → 함수가 `startCandidates`에 넘길 자리 수를 지금 상한과 멈춤이 끝난 뒤의 예약을 함께 지키는 값으로 직접 돌려준다(r3-1). (나) 멈춤 확정 때 시작 경로의 재검사를 쓰지 않고 generation만 봤고, 끝난 Goal의 우선순위를 지우는 쓰기는 generation을 올리지 않았다 → 확정 직전에 보류 후보마다 `start`와 같은 재검사(선택·현재 상태)를 공유 함수로 하고, 순위를 바꾸는 모든 쓰기(목록 쓰기·끝난 Goal 지우기)가 generation을 올린다(r3-2)._

_revision 3 (2026-10-23): r2 지적 반영. (가) 실행 순위와 우선 Goal별 선행 묶음을 같은 것으로 봐서 공유 선행이 둘째 Goal의 양보 기준에서 빠졌다 → `PriorityGroups`가 Goal별 묶음을 만들고 순위는 묶음에서 나온다(r2-1). (나) 새 함수가 시작을 슬롯으로 잘라 비교 쌍 규칙과 갈렸다 → 슬롯은 보류·멈춤 판단에만 쓰고 시작 목록·남은 슬롯은 지금처럼 `startCandidates`가 나눈다(r2-2). (다) 멈춤 확정 때 판단에 쓴 실행 상태를 다시 보지 않았다 → 종료 표시 직전에 실행 generation을 다시 확인한다(r2-3). (라) 목록에서 빼는 일을 다음 UI 쓰기에 맡겼다 → `applyTransition`이 Goal이 끝나는 전이에서 priority를 지운다(r2-4)._

_revision 2 (2026-10-23): r1 지적과 사용자 추가 지적(최대 병렬 수) 반영. (가) 자리 양보를 시작 판단 뒤 따로 계산하던 구조가 멈춘 Task의 먼저 재시작(r1-2)·stage 경쟁(r1-3)·continued 오분류(r1-4)를 낳았다. 시작·보류·멈춤을 `stageMu` 아래 한 번의 순서 탐색으로 정하고, 보류한 후보가 자리·touches를 잡게 한다. (나) 멈출 Task의 첫 기준을 사용자 문장대로 "우선 Goal과 그 미완료 선행의 touches와 겹침"으로 넓힌다(r1-1). (다) 우선순위 쓰기를 기존 출처별 실행 큐와 실행 경계로 보낸다(r1-5·6). (라) 빠진 파일을 더한다(r1-7). (마) 병렬 수를 낮춰도 그 자체로는 멈추지 않고, 순위 있는 후보가 기다릴 때만 새 수 안에 들어갈 만큼 양보한다._

_revision 1 (2026-10-23)_

## 0. 결과

사용자 요청(2026-10-23): "평소에는 태스크병렬로 가다가, goal의 우선순위를 설정해주면 그 골의 완료를 우선해서 태스크 처리 순서를 다시 정렬하는거야." 이어서 "이미 돌고있는 태스크가 구현상태라면 멈춰도 괜찮지 않을까? 우선순위가 생겼으면 그걸 우선하는게 맞는것 같아.", "우선goal과 그 선행태스크의 touch와 겹치는 task를 가장 먼저 멈춰야겠지. 그 다음은 우선순위가 낮은 것. 그 다음은 가장 늦게 시작한 것.", "goal의 우선순위 목록을 만들어서 위에서부터 순서대로 우선순위라고 하자. 콘솔에서 마우스로 드래그해서 우선순위를 만들고 수정할 수 있어. 비우면 평소 동작이고, 넣으면 우선순위인거야."

- **기본 순서(목록이 비었을 때)**: 빈 자리에 넣을 후보는 뒤쪽 의존 사슬이 긴 Task부터 고른다. 사슬 길이는 그 Task가 끝나야 풀리는 끝나지 않은 후행 Task 사슬 중 가장 긴 것의 Task 수다. 같으면 지금 순서(Goal 최초 요청 순서 → Task seq)를 쓴다. 소요 시간 추정은 쓰지 않는다.
- **우선순위 목록**: 프로젝트마다 Goal 목록 하나이며 위에서부터 1순위다. 목록에 있는 Goal의 Task와, 그 Goal의 끝나지 않은 Task가 기다리는 끝나지 않은 선행 Task(다른 Goal 포함, 전이적으로)는 그 Goal의 순위를 받는다. 여러 우선 Goal의 선행이면 가장 높은 순위다. 순위가 있는 후보가 순위 없는 후보보다 먼저이고, 같은 순위 안은 기본 순서다.
- **끝난 Goal은 목록에서 빠진다**: Goal이 done 또는 closed가 되는 전이에서 우선순위를 지운다. 닫은 Goal을 다시 열어도 옛 순위는 돌아오지 않는다.
- **우선과 시작은 별개다**: 목록에 넣는 것은 순서만 정한다. 선택(시작)하지 않은 Task는 순위가 있어도 후보가 아니다.
- **자리 양보**: 순위가 있는 후보가 실행 대기인데 자리나 touches 때문에 시작하지 못하고, 아래 규칙으로 멈출 Task를 골라 멈추면 그 후보가 시작할 수 있을 때만 멈춘다.
  - 멈출 수 있는 Task: 실제로 자리를 잡은 일반 Task 중 구현 단계(열린 `implement` run)이고, 그 후보보다 순위가 낮은(순위 없음 포함) 것. 같은 순위·더 높은 순위, gate·review·merge 중, 비교 Task, Goal review run은 멈추지 않는다.
  - 그 후보와 touches가 겹치는 Task는 모두 멈춰야 한다. 하나라도 멈출 수 없으면 양보하지 않는다.
  - 그래도 자리가 모자라면 나머지에서 ① 그 후보에게 순위를 준 우선 Goal의 묶음(그 Goal의 끝나지 않은 Task와 그 전이 선행 전체, 다른 우선 Goal과 공유하는 선행 포함)의 touches와 겹치는 것 → ② 순위가 낮은 것 → ③ 가장 늦게 시작한 것 순으로 고른다. ①은 지금 막지 않아도 곧 그 Goal을 막을 Task를 먼저 비우기 위해서다.
  - 멈춤은 사용자 종료와 같은 경로로 paused가 되며 worktree·브랜치·대화·attempt를 남긴다. 다른 점은 실행 선택을 그대로 둔다는 것 하나다. 그래서 자리가 나면 그 Task는 같은 attempt로 다시 시작한다.
  - 양보를 받기로 한 후보는 멈추는 Task가 다 풀릴 때까지 **보류**된다. 보류 후보는 자리 하나와 자기 touches를 잡은 것으로 세므로, 먼저 풀린 Task나 더 낮은 후보가 그 자리를 다시 차지하지 않는다. 이미 멈추는 중인 Task는 풀릴 자리로 세서 같은 후보 때문에 더 멈추지 않는다.
  - **최대 병렬 수**: 수를 바꾸면 다음 판단부터 새 수로 자리를 센다(설정 저장이 엔진을 깨운다). 늘리면 늘어난 자리에 순서대로 들어가고 양보로 멈췄던 Task도 다시 시작한다. 줄이는 것만으로는 아무것도 멈추지 않으며 넘친 Task는 끝나면서 줄어든다. 순위 있는 후보가 기다릴 때만, 새 수 안에 그 후보가 들어갈 만큼 위 규칙으로 멈춘다. 엔진은 새 수를 넘겨 시작하지 않는다.
- **다시 정렬**: 순서는 저장하지 않고 자리 판단마다 지금 그래프·선택·목록에서 계산한다. 새 Goal 등록·Task 추가·목록 변경은 다음 판단부터 반영된다. 새 Goal 등록만으로는 멈추지 않는다.
- **콘솔**: Goal별 보드에서 프로젝트 하나를 고르면 표 위에 `우선순위` 목록이 있다. 열린 Goal을 담고 구분선 위가 우선순위다. 드래그 또는 Alt+↑/↓로 Goal을 구분선 위로 넣고, 순서를 바꾸고, 아래로 빼며 놓는 즉시 저장한다. 비우면 `전체 최단 순서`로 돈다고 보인다. Goal 머리에는 `우선 n` 칩이 붙는다.
- 확인:
  1. `go test ./core/graph -run '^(TestTaskReadiness|TestExecutionSelection)$' -count=1` exit 0. 사슬 길이(끝난 후행 제외, 다른 Goal 후행 포함), 우선 묶음과 순위(전이 선행·공유 선행은 두 묶음에 모두 들고 순위는 높은 쪽·끝난 Task 제외), 시작·보류·멈춤 탐색(후보와 겹치는 Task 전부·그중 멈출 수 없는 것이 있으면 양보 없음·자리 부족이면 그 후보 묶음 touches 겹침(공유 선행을 통해 1순위가 된 Task가 2순위 Goal 묶음에 든 경우 포함)→낮은 순위→늦게 시작·멈추는 중인 Task는 풀린 자리·보류 후보가 자리와 touches를 잡아 낮은 후보를 막음·멈춰도 시작할 수 없으면 없음·점유가 병렬 수를 넘었을 때 새 수 안에 들 만큼만 멈춤·순위 있는 후보가 없으면 시작 목록이 `Startable`과 같고 보류 0·시작 목록은 슬롯으로 자르지 않음) 표가 들어 있다.
  2. `go test ./core/store -run '^TestExecutionCommands$' -count=1` exit 0. 목록 쓰기가 순서를 저장하고 generation을 하나 올리며, stale generation·모르는 Goal·예약/비교 Goal·끝난 Goal·중복 Goal은 아무것도 바꾸지 않고 거부되고, 빈 목록이 모두 지우며, 재open 뒤에도 순서가 같다. 우선 Goal의 마지막 끝나지 않은 Task가 done이 되거나 Goal을 닫으면 그 Goal의 priority가 0이 되며 generation이 한 번 오르고, 닫은 Task를 retry해도 0이다. 우선순위가 없던 Goal이 끝날 때는 generation이 그대로다.
  3. `go test ./core/engine -run '^(TestTaskAdmission|TestTaskStop)$' -count=1` exit 0. (가) 목록이 비면 사슬이 긴 Task가 먼저 시작한다. (나) 우선 Goal과 그 다른 Goal 선행이 순위 없는 Task보다 먼저 시작한다. (다) 슬롯 1개에 순위 없는 Task가 구현 중이면 우선 Task가 오자 그 Task가 선택을 유지한 채 paused가 되고 우선 Task가 시작하며, 우선 Task가 끝나면 paused Task가 같은 attempt로 다시 시작한다. (라) 겹치는 Task가 gate 중이면 아무것도 멈추지 않는다. (마) touches가 겹치는 Task와 겹치지 않는 Task가 함께 구현 중이면 겹치는 쪽을 멈춘다. (바) 우선 Task의 touches가 순위 없는 두 Task와 각각 겹쳐 둘 다 멈출 때, 하나가 먼저 paused가 되어도 그 Task가 다시 시작하지 않고 둘 다 풀린 뒤 우선 Task가 시작한다. (사) 순위 없는 Task 4개가 돌던 중 병렬 수를 2로 낮추면 아무것도 멈추지 않고, 이어서 우선 Task가 오면 3개를 멈춰 우선 Task가 시작한다. (아) 우선 Task가 보류된 상태에서 남은 슬롯 하나에 비교 쌍 A/B와 다른 비교의 단독 arm C가 기다리면 지금과 같이 쌍은 건너뛰고 C가 시작한다. (자) 실행 상태를 읽은 뒤 우선 Task가 선택 해제되거나, 우선순위 목록이 바뀌거나, 그 우선 Task의 Goal이 닫히거나, 순위를 준 우선 Goal이 끝나면 그 판단에서는 아무것도 멈추지 않는다. (차) 병렬 수 2에 순위 없는 L이 구현 중이고 1순위 H1은 바로 들어가며 2순위 H2는 L과 겹치면, L을 멈추고 H2를 보류하면서 H1은 그 판단에 시작한다. 두 Task를 멈춰야 하는 보류에서 하나만 먼저 풀려도, 보류 후보와 touches가 겹치는 후보(먼저 풀린 Task 포함)는 그 자리에 들어가지 않는다. 병렬 수 2·점유 1(멈추는 중)·보류 2이면 시작 자리 수는 0이다.
  4. `go test ./cmd/theora -run '^(TestConsoleExecution|TestExecutionRequests|TestConsoleNavigation)$' -count=1` exit 0. `POST /execution/priority`가 `/execution`과 같은 출처·`?project`·generation 경계를 지켜 목록을 저장하고 다른 프로젝트 출처에도 닿는다. Goal별 보드의 목록에서 드래그·Alt+↑/↓로 바꾼 순서가 그 요청 본문의 `goals`가 되고 실패 응답이면 서버 순서로 돌아간다. 같은 출처에 Task 시작과 우선순위 변경을 잇달아 보내면 기존 실행 큐가 하나씩 최근 generation으로 보내 둘 다 접수된다.
  5. 전체 검사는 gate가 한다.

## 1. 부족한 것

근거는 파일과 함수·타입 이름으로만 댄다.

1. `core/engine/execution.go`의 `orderExecution` — 후보를 Goal 최초 요청 순서 → Task seq로만 정렬한다. `core/graph/ready.go`의 `Ready`는 Task seq → 직접 의존 수 순이다. 뒤쪽 사슬 길이도, 사용자가 정하는 Goal 순서도 없다. DESIGN §4.10은 "숫자 우선순위·별도 큐는 없다"고 적는다. → Task 1.
2. 저장소에 Goal 우선순위가 없다. `goals`에는 자동으로 붙는 `first_request_order`만 있다(`core/store/execution.go`의 `executionOrder`). `graph.Goal`에도 필드가 없다. → Task 1.
3. `core/engine/scheduler.go`의 `admit` — 후보·점유(`core/engine/run_control.go`의 `controlCandidates`; active 없는 `continued`는 점유가 아니라 후보다)를 `graph.Startable`로 고른 뒤 `startCandidates`가 시작한다. 시작한 Task는 끝날 때까지 자리와 touches를 잡는다. 멈추는 경로는 선택 해제(`core/engine/task_stop.go`의 `stopTasks`)뿐이다. 그 뒤 처리(`stoppedResult` → `UserStopped` → paused, 재시작은 `startPaused`)는 선택과 무관하므로 선택을 둔 채 같은 경로를 탈 수 있다. stage를 열 때(`core/engine/attempt.go`의 `openStage`)는 `stageMu` 아래에서 종료 표시를 확인하며, 여러 job을 한꺼번에 검사하고 표시하는 선례는 `core/engine/rebuild.go`의 `switchAttempts`다. job에는 시작 시각이 없다(`core/engine/types.go`의 `job`). 현재 단계는 `job.last`(`attemptRun.stage`·`open`)에 있다. → Task 2.
4. 콘솔에 목록을 바꿀 쓰기 경로와 화면이 없다. 실행 쓰기는 `cmd/theora/console_execution.go`의 `executionWrite`·`execute`(선택·자동시작)뿐이며, 프로젝트 요청 경계(`cmd/theora/console_project_detail.go`의 `consoleProjectWrite`)가 `/execution`만 query 제거 전에 실행 경계로 보낸다. 콘솔의 실행 요청은 `console/execution.js`가 출처별 최근 generation으로 직렬 전송한다. Goal 행(`cmd/theora/console_snapshot.go`의 `consoleTasks`)에 우선순위가 없다. 드래그는 `console.js.d/44-drag.js`의 `dragKinds`(역할·계정)만 있다. → Task 3.

## 2. 설계

**사슬 길이와 순위는 순수 계산이다.** `core/graph`에 두 함수를 둔다. 이 Goal에서 "끝나지 않은 Task"는 done이 아니고 `closed:` 사유의 blocked도 아닌 Task다(`GoalStatus`의 기준). `ChainLengths(tasks, edges)`는 끝나지 않은 Task마다 끝나지 않은 후행으로 이어지는 가장 긴 경로의 Task 수(자기 제외)를 돌려준다. 그래프는 검증된 DAG이므로 메모 DFS 한 번이다. `PriorityGroups(tasks, edges, positions)`는 Goal별 순위(1부터, 0은 없음)를 받아 순위 있는 Goal마다 **묶음**(그 Goal의 끝나지 않은 Task와 역방향 edge로 이어지는 끝나지 않은 전이 선행 전체)을 만들고, Task별 순위는 그 Task를 담은 묶음 중 가장 작은 순위다. 공유 선행은 두 Goal의 묶음에 모두 들어가며 실행 순위만 높은 쪽을 받는다. 엔진 `orderExecution`은 일반 후보를 순위(있는 것 먼저, 작은 수 먼저) → 사슬 길이(큰 것 먼저) → Goal 최초 요청 순서 → Task seq로 정렬한다. 비교 후보는 지금처럼 뒤에 둔다. `first_request_order`는 동률 기준으로 남는다.

**목록 저장.** `goals.priority INTEGER NOT NULL DEFAULT 0 CHECK (priority >= 0)`를 `goals.stopped`처럼 Open에서 보충한다(§5.1, 중복 열 허용). `graph.Goal.Priority`로 읽는다(`goalColumns`·`scanGoal`). `Store.SetGoalPriority(ctx, goals, expected)`는 선택 쓰기와 같은 writer transaction·계약 1·generation 검사를 쓴다. 이름이 모두 알려진 일반 Goal이고(예약 `theora-*`·비교 Goal 제외) 끝나지 않았으며 중복이 없을 때만, 모든 Goal의 priority를 0으로 한 뒤 목록 순서대로 1..n을 쓰고 generation을 한 번 올린다. 실패는 전부 rollback이다. 끝난 Goal은 그 전이에서 목록을 떠난다. 모든 Task 상태 쓰기가 지나는 `applyTransition`이 같은 transaction에서, 그 Goal에 끝나지 않은 Task가 남지 않고 priority가 0보다 크면 0으로 쓰고 실행 generation을 한 번 올린다. 순위를 바꾸는 쓰기는 모두 generation을 올린다는 규칙이며, 그래서 판단 도중 순위가 바뀐 것을 엔진이 generation 하나로 알아챈다. 그래서 닫은 Goal을 retry로 다시 열어도 옛 순위가 돌아오지 않는다. 엔진은 자리 판단마다 `readExecution`에서 Goal 순위를 읽어 `control`에 Task별 순위·사슬 길이를 담고 `orderExecution`이 쓴다.

**자리 양보는 시작 판단 안의 한 번의 순서 탐색이다.** 시작 뒤 따로 양보를 계산하면 판단이 둘로 갈려, 먼저 풀린 Task가 다음 판단에서 우선 후보보다 먼저 자리를 다시 잡는다. 그래서 `core/graph`의 순수 함수 하나가 후보 순서대로 시작·보류·멈춤을 함께 정한다. 입력은 정렬된 후보(ref·touches·순위·순위를 준 묶음), 실제 점유(`controlCandidates`의 occupied: ref·touches·순위·멈출 수 있음·멈추는 중·시작 시각), 병렬 수, shared paths, 묶음별 touches(`PriorityGroups` 묶음에 든 Task들의 touches)다. 탐색은 앞에서부터 자리·touches를 채운다. 들어가면 시작 목록에 넣는다. 못 들어가고 순위가 있으면, 멈추는 중인 점유를 뺀 뒤 후보와 겹치는 점유를 모두 고르고(하나라도 멈출 수 없으면 건너뜀), 그래도 병렬 수 안에 자리가 없으면 멈출 수 있는 나머지에서 묶음 touches 겹침 → 낮은 순위 → 늦게 시작 순으로 더한다. 성립하면 그 점유를 멈춤으로, 후보를 보류로 정하고, 보류 후보는 이후 탐색에서 자리 하나와 자기 touches를 잡은 것으로 센다. 멈추는 중인 점유만으로 풀리는 후보는 새로 멈추지 않고 보류다. 점유가 병렬 수를 넘었으면 필요한 수만큼 더 고르는 것이 같은 계산에서 나온다. 시작 목록은 `Startable`과 같이 touches만으로 고르되(보류 후보를 점유로 더함) 슬롯으로 자르지 않는다. 함수는 시작에 쓸 자리 수도 돌려준다: 점유 수 O, 그중 멈추는 중(이번에 고른 것 포함) S, 보류 수 H일 때 `min(병렬 수 − O, 병렬 수 − (O − S) − H)`. 앞의 값은 지금 상한(멈추는 Task는 풀릴 때까지 자리를 잡고 있다), 뒤의 값은 멈춤이 끝난 뒤 보류 후보가 그 자리를 쓸 수 있게 남기는 예약이다. 보류 후보가 쓸 자리는 멈추는 Task가 내줄 자리이므로 지금 빈 자리에서 두 번 빼지 않는다. 엔진 `admit`는 시작 목록과 이 값을 지금처럼 `startCandidates`에 넘긴다. 그래서 비교 쌍을 묶고 슬롯을 나누는 규칙은 `compareGroups`·`startCandidates` 한 곳에 그대로 있다. 보류·멈춤 판단의 슬롯 계산이 `startCandidates`와 어긋나지 않는 것은, 순위 있는 후보 앞에는 일반 후보만 있고(비교 후보는 순위가 없고 `orderExecution`에서 맨 뒤다) 일반 후보는 크기 1 묶음으로 같은 순서대로 슬롯을 받기 때문이다. 순위 있는 후보가 없으면 시작 목록은 `Startable`과 같고 보류 수는 0이라 지금과 같다. 멈출 수 있음 판정부터 종료 표시까지는 `switchAttempts`처럼 `stageMu`를 잡은 채 한다: 각 active job의 `job.last`가 열린 `implement`이고 종료 표시가 없는지 읽고, 함수를 부르고, 종료 표시 직전에 두 가지를 다시 본다. 실행 generation이 이번 판단의 `readExecution` 때와 같은지(`executionGroup`의 generation 확인과 같은 방식; 선택·자동시작·우선순위 목록·끝난 Goal 순위 지우기가 모두 올린다), 그리고 보류 후보마다 `start`가 시작 직전에 하는 재검사(저장된 선택, 저장된 상태가 ready·paused이거나 process 교체로 이어 가는 running)를 통과하는지다. 후자는 `start`에서 그 재검사를 떼어 낸 공유 함수 하나로 두 곳이 쓴다. Goal 닫기처럼 generation을 바꾸지 않는 상태 변화도 이 재검사가 잡는다. 하나라도 어긋나면 이번 판단에서는 아무것도 멈추지 않고 다음 판단이 새 상태로 다시 정한다. 통과하면 고른 job에 종료 표시와 cancel을 한다. 확인과 표시 사이에 들어온 선택 해제로 멈춘 Task는 선택이 남아 있으므로 다음 판단에서 다시 시작된다. 그동안 `openStage`가 다음 stage를 열 수 없으므로 판정과 표시 사이에 gate가 시작되지 않는다. 선택은 바꾸지 않는다. 이후 `stoppedResult`·paused 기록·자료 유지는 그대로다. active 없는 `continued`는 지금처럼 점유가 아니라 후보다. job에는 launch 때 `Clock.Now()` 시작 시각을 둔다. 멈출 때 INFO `priority pause`(멈춘 Task·양보받은 Task)를 남긴다. paused이고 선택된 Task는 이미 `ExecutionCandidates`의 후보이므로 재시작에 새 코드가 필요 없다. 보류는 저장하지 않고 판단마다 다시 계산한다. 병렬 수는 지금처럼 판단마다 설정에서 읽는다.

**콘솔.** `POST /execution/priority`는 `{project, goals, expected_generation}`을 받는다. `consoleProjectWrite`가 `/execution`과 함께 query 제거·Store 열기 전에 실행 경계로 보내므로 다른 프로젝트 출처에도 닿고, `/execution`과 같은 출처·`Sec-Fetch-Site`·본문 크기·`?project` 일치 검사와 `consoleControl` 직렬화를 쓴다. 응답은 `/execution`과 같은 모양 `{project, accepted, generation, control, error}`이며 엔진을 띄우지 않는다. 부모가 살아 있으면 `/execution`처럼 wake한다. 콘솔에서는 이 요청도 `execution.js`의 출처별 직렬 큐로 보낸다. 우선순위는 실행 generation을 함께 쓰므로 따로 큐를 두면 같은 출처의 시작·정지와 서로 409를 만든다. Goal 행에 `priority`(0은 없음)를 싣는다. Goal별 보드에서 프로젝트 하나를 골랐고 출처가 계약 1이면 표 위에 목록을 그린다. 열린 Goal 중 우선 Goal을 순서대로, 구분 항목, 나머지를 Goal seq 순으로 둔다. `dragKinds`에 이 목록을 더하고 Alt+↑/↓도 같은 이동을 한다. 놓으면 구분 항목 위 Goal ID 목록을 그 큐에 넣는다. 응답이 올 때까지 목록을 비활성·`aria-busy`로 두므로 한 출처에 우선순위 요청은 하나씩이다. 거부·전송 실패는 목록 아래 오류와 함께 서버 행 순서로 다시 그리고, generation 충돌은 최신 행으로 다시 그린다. 우선 구역이 비면 `Goal을 여기로 끌어 놓으면 먼저 처리합니다 · 비어 있으면 전체 최단 순서`를 보인다. Goal 머리 칩 `우선 n`은 모든 범위에서 보인다. 전체 프로젝트 범위에서는 목록을 그리지 않는다(목록은 프로젝트별이다).

**하지 않는 것.** CLI·Telegram 명령(요청은 콘솔 드래그다). 소요 시간 추정. 대기 시간에 따른 순위 보정(밀림이 실제로 생기면 그때). 목록에 넣을 때 자동 시작. 상태별 보드의 정렬 변경.

## 3. Task

**`chain-order` — 실행 순서를 우선 순위·뒤쪽 사슬 길이로 정한다** — §0 결과의 기본 순서·우선순위 목록·끝난 Goal·우선과 시작·다시 정렬, 확인 1~2와 3의 (가)(나), §1의 1·2, §2의 앞 두 단락.

- `graph.ChainLengths`·`graph.PriorityGroups`(새 파일 `core/graph/priority.go`), `graph.Goal.Priority`. `goals.priority` 열 Open 보충과 `schema.sql`, Goal 읽기에 priority, `Store.SetGoalPriority`, `applyTransition`의 끝난 Goal priority 지우기와 generation 증가. 엔진 `orderExecution` 정렬.
- DESIGN §4.10: 일반 후보 순서 규칙(순위 → 사슬 길이 → 최초 요청 순서 → seq)과 순위 전파, 우선과 선택이 별개라는 것, 이유(목록이 비면 전체를 빨리 끝내고, 사용자가 고른 Goal은 선행까지 먼저 풀어야 실제로 먼저 끝난다). "숫자 우선순위·별도 큐는 없다" 문장을 이 규칙으로 바꾼다. §5 goals schema와 §5.1 보충 표. 수치·날짜는 쓰지 않는다.
- 변경 허용 경로: `core/graph/priority.go`, `core/graph/model.go`, `core/graph/contracts_test.go`, `core/store/goal_priority.go`, `core/store/tasks.go`, `core/store/seq.go`, `core/store/store.go`, `core/store/schema.sql`, `core/store/contract_execution_commands_test.go`, `core/engine/execution.go`, `core/engine/run_control.go`, `core/engine/contract_scheduling_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/graph -run '^(TestTaskReadiness|TestExecutionSelection)$' -count=1`, `go test ./core/store -run '^TestExecutionCommands$' -count=1`, `go test ./core/engine -run '^TestTaskAdmission$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §4.2 ready 단락, §4.5, §4.10 계약 1, §5와 §5.1.
- 크기 약 170줄.

**`priority-pause` — 우선 Task가 막히면 구현 중인 낮은 순위 Task를 멈춘다** — §0 자리 양보(최대 병렬 수 포함), 확인 1의 시작·보류·멈춤 표·3의 (다)~(자), §1의 3, §2의 셋째 단락. `chain-order` 뒤.

- `core/graph/priority.go`에 시작·보류·멈춤을 한 번에 정하는 순수 함수(순위 있는 후보가 없으면 `Startable`과 같은 결과). `admit`가 `stageMu` 아래에서 멈출 수 있음 판정 → 함수 호출 → 실행 generation 재확인 → 고른 job 종료 표시·cancel(선택 유지)을 하고, 시작 목록과 함수가 돌려준 시작 자리 수를 `startCandidates`로. `readExecution`이 판단의 generation을 `control`에 담는다. `start`의 선택·상태 재검사를 공유 함수로 떼어 확정 직전 재검사에 쓴다. 함수가 돌려준 시작 자리 수를 `startCandidates`에 넘긴다. job 시작 시각. INFO `priority pause`.
- DESIGN §4.5·§4.10: 자리 양보 조건·보류·고르는 순서·멈출 수 있는 단계와 이유(구현 단계는 대화·worktree를 남겨 같은 attempt로 이어지므로 잃는 것이 provider 캐시뿐이고, gate·review·merge는 다시 돌리는 비용이 크거나 끊으면 안 된다; 보류는 먼저 풀린 Task가 자리를 다시 잡지 않게 한다), 선택 유지 paused가 자리가 나면 다시 시작한다는 것. §15.5의 "낮춰도 도는 Task를 멈추지 않는다"에 순위 있는 후보가 기다릴 때의 양보를 더한다.
- 변경 허용 경로: `core/graph/priority.go`, `core/graph/ready.go`, `core/graph/contracts_test.go`, `core/engine/scheduler.go`, `core/engine/execution.go`, `core/engine/run_control.go`, `core/engine/types.go`, `core/engine/task_stop.go`, `core/engine/contract_task_stop_test.go`, `core/engine/contract_scheduling_test.go`, `core/engine/contracts_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/graph -run '^TestTaskReadiness$' -count=1`, `go test ./core/engine -run '^(TestTaskAdmission|TestTaskStop)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §4.5, §4.7, §4.10 계약 1의 사용자 종료 단락, §15.5.
- 크기 약 180줄.

**`priority-console` — 콘솔 Goal별 보드에서 우선순위 목록을 드래그로 고친다** — §0 콘솔, 확인 4, §1의 4, §2의 넷째 단락. `chain-order` 뒤.

- 새 파일 `cmd/theora/console_priority.go`(`POST /execution/priority`, 응답은 `/execution`과 같은 모양), `consoleProjectWrite`의 실행 경계 분기와 `console_write.go` 경로 등록, `consoleTasks` Goal 행 `priority`. `execution.js` 출처별 직렬 큐에 우선순위 요청. Goal별 보드 목록·칩·드래그 kind·Alt+↑/↓.
- DESIGN §18.5 Goal별 항목에 목록 규칙, §18.7 요청 큐가 우선순위 요청도 받는다는 것, §18.11 쓰기 경로 표. 이유(목록은 프로젝트별 실행 순서이므로 한 프로젝트를 고른 보드에서만 고친다; 실행 generation을 함께 쓰므로 한 큐로 보낸다).
- 변경 허용 경로: `cmd/theora/console_priority.go`, `cmd/theora/console_project_detail.go`, `cmd/theora/console_write.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console/execution.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/44-drag.js`, `cmd/theora/console/console.js.d/46-drops.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/console.css.d/12-tables.css`, `cmd/theora/contracts_test.go`, `cmd/theora/run_control_contract_test.go`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_route_execution_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleExecution|TestExecutionRequests|TestConsoleNavigation)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §18.5, §18.7 계약 1, §18.11 쓰기, §18.9의 계정 순서(드래그·Alt+↑/↓) 단락.
- 크기 약 230줄.
