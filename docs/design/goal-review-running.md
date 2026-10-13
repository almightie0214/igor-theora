# Goal 리뷰가 도는 동안 그 Task를 실행 중으로 보인다 (goal-review-running)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적.** 사용자 요청 2026-10-13: Goal 리뷰가 도는 동안 콘솔이 그 `goal-review` Task를 `ready · 다음 선택 예정`으로 보여 아무것도 돌지 않는 것처럼 보인다. 리뷰 run이 도는 동안에는 보드와 상세에서 실행 중(`running · goal_review`)으로 보여야 한다.

**관측.**

- G-126 T-320: Task 행은 `ready`·attempt 0인데 run 4003(`stage=goal_review`)이 `running`이었다. 보드에는 Ready 묶음에 `다음 선택 예정`으로 보였다.
- 엔진은 Goal 리뷰를 Task 상태를 바꾸지 않고 돌린다: `checkGoalReviews`(`core/engine/goal_review.go:27`)는 ready인 `goal-review` Task를 admission 목록에서 빼고 `startGoalReview`(`goal_review.go:88`)가 `StartGoalReviewRun`으로 run만 연다. Task 행은 리뷰가 pass로 끝나 `CompleteReviewedTask`가 done으로 바꿀 때까지 `ready`다. 이 동작은 맞다 (attempt를 쓰지 않는다).
- 콘솔은 Task 행에 진행 중 run을 붙일 때 Task 상태가 `running`인 것만 본다: `consoleTasks`(`cmd/theora/console_snapshot.go:349`) `if run, ok := active[...]; ok && t.Status == graph.Running`. `active`는 `LatestTaskRuns`(`core/store/console.go:31`)가 주며 `goal_review` run을 이미 포함한다. 그래서 진행 중 goal_review run이 있어도 행은 `status: ready`, `stage: ""`이고 `taskHint`(`cmd/theora/console/views.js:157`)가 `다음 선택 예정`을 낸다.
- 보드 묶음, 상단 개수(`consoleBoardRows`, `console_snapshot.go:82`), 상세 배지(`detailFacts`), 그래프 색은 모두 이 행의 `status`를 쓴다. 상세 API(`consoleTask`, `cmd/theora/console_api.go:214`)도 같은 `consoleTasks` 행을 쓴다.

**결정.**
1. 엔진·DB의 Task 상태는 바꾸지 않는다. 콘솔이 만드는 Task 행에서만, 진행 중 `goal_review` run이 있는 `ready` Task를 `status: running`, `stage: goal_review`, `round: <run round>`로 보인다. 고치는 곳은 `consoleTasks`의 run 붙이기 한 곳이고 보드·개수·상세·그래프가 따라간다.
2. 대상은 `goal_review` run뿐이다. 다른 stage(예: done Task의 `curate`)는 지금처럼 Task가 `running`일 때만 붙는다.
3. 이 Task의 상세에서 `지시`(tell) 버튼은 보이지 않는다. Goal 리뷰 run은 tell을 읽지 않는다.

## 1. 콘솔 행에 Goal 리뷰 run을 붙인다 (`goal-review-running`)

1. `consoleTasks`(`cmd/theora/console_snapshot.go:349`)의 run 붙이기(349–354행, `mergedTreeGate` 포함)를 같은 파일의 작은 함수(예: `consoleRunStage(row, t, run, ok)`)로 옮기고 `consoleTasks`는 그 함수를 부른다. `consoleTasks`의 순환 복잡도가 이미 상한 15다 (`internal/structurecheck/metrics.go:21`, gate가 검사한다). 함수의 규칙: `active`에 그 Task의 run이 있고, Task가 `running`이거나 (Task가 `ready`이고 run의 stage가 `goal_review`)이면 `stage`·`round`를 붙인다. 뒤의 경우에는 행의 `status`를 `graph.Running`으로 둔다. `mergedTreeGate` 처리는 그대로다.
2. `taskFacts`(`cmd/theora/console/console.js:779`)는 `tell`을 `task.status==='running' && task.stage!=='goal_review'`일 때만 보인다.
3. `taskHint`(`views.js:154`)는 바꾸지 않는다. `running` 행은 이미 `${t.stage} · r${t.round}`를 낸다 (→ `goal_review · r<n>`).
4. `detailFacts`(`views.js:163`)는 `task.status==='running'`이고 `task.stage`가 있으면 배지 뒤에 `<span class="chip mono">${stage} · r${round}</span>`을 더한다 (지금 상세는 상태·attempt만 보여 stage를 알 수 없다). 다른 running Task의 상세에도 같은 칩이 붙는다.
5. 테스트 `TestConsoleGoalReviewRunning` (`cmd/theora/console_snapshot_test.go`): 두 Task와 `goal-review` Task가 있는 Goal에서 앞의 두 Task를 done으로, `goal-review`를 ready로 두고 `StartGoalReviewRun`으로 run을 연다.
   - `consoleSnapshot`: 그 행이 `status` `running`, `stage` `goal_review`이고 `Counts["running"]` 1, `Counts["ready"]` 0이다.
   - `consoleTask`: 상세 행도 `running`·`goal_review`다.
   - run을 `FinishRun`으로 끝내면 다시 `ready`, `stage` `""`다.
   - done Task에 진행 중 `curate` run이 있어도 그 행은 `done`이다.
   - embed한 console.js의 `taskFacts`에 `task.stage!=='goal_review'`가 있고, embed한 views.js의 `detailFacts`가 `task.stage`와 `task.round`를 그린다 (문자열 단언).

**완료 조건.** gate exit 0. `TestConsoleGoalReviewRunning` 통과. done 뒤 운영 세션이 다음 Goal 리뷰 때 브라우저로 보드·상세의 표시를 확인한다. 변경 허용 경로: `cmd/theora/console_snapshot.go`, `cmd/theora/console_snapshot_test.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, 바뀐 JS 문자열을 고정한 기존 테스트 `cmd/theora/console_board_test.go`, `cmd/theora/console_polish_test.go`, `cmd/theora/console_run_control_test.go`. touches: `cmd/theora/console_snapshot.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`. deps: 없음.

## 2. 하지 않는 것

- 엔진이 Goal 리뷰 동안 Task를 `running`으로 바꾸기. 엔진 상태 전이와 attempt 셈이 바뀐다.
- CLI `theora status`·Telegram 표시. 이 요청은 콘솔 보드·상세다.
- 로그 스크롤 초기화와 사이드바 한도 패널 초기화. G-109 console-nav-fast에서 고쳤고, 2026-10-13 브라우저로 재현되지 않음을 확인했다.

## 3. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `goal-review-running` | 콘솔 | 약 17 | — |

- `goal-review-running` brief — 왜: Goal 리뷰가 도는 동안 엔진은 `goal-review` Task를 `ready`로 두고 콘솔은 `running` Task에만 run stage를 붙여, 리뷰 중인 Task가 `다음 선택 예정`으로 보인다. 무엇을: 진행 중 `goal_review` run이 있는 ready Task를 콘솔 행에서 `running · goal_review`로 보이고 지시 버튼은 숨기며 상세에도 stage를 보인다. 어떻게: `consoleTasks`의 run 붙이기를 작은 함수로 옮기고 조건을 넓힘, `taskFacts`의 tell 조건, `detailFacts`의 stage 칩, snapshot 테스트 하나.
