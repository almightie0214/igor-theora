# Goal 리뷰 수정 round가 실제로 바뀐 파일만 잠근다 (goal-review-lock)

_revision 3 (2026-10-23): r2 지적 반영 — 거르기와 저장이 다른 시점이라 리뷰 중 `goal update`로 allowed가 줄면 touches가 allowed 밖이 될 수 있었다. store 메서드가 한 쓰기 transaction에서 현재 allowed를 읽어 거르고 저장한다._

_revision 2 (2026-10-23): r1 지적 반영 — 50개 초과 축약을 없애고(축약하면 allowed 밖 접두가 생길 수 있다) 실제 변경 파일이 50개를 넘으면 합집합을 유지한다. 확인을 리뷰 중 비잠금·fix 중 같은 파일만 대기·재시작 유지로 바꾼다. touches 밖 수정 동작을 적는다._

## 0. 결과

사용자 요청(2026-10-23): 콘솔 기능별 분할 뒤 병렬도를 재다가, `goal-review`가 done Task의 옛 경로(`cmd/theora/console/console.js`)까지 합친 touches로 잠가 콘솔 묶음 전체를 막는다는 것을 확인했다. "goal review는 diff로 가져가는게 확실하겠네."

- `goal-review`의 리뷰가 `changes_requested`로 끝나 fix round로 들어가면, 그 Task의 touches는 이 Goal Task들의 성공 merge 범위에서 실제로 바뀐 파일 목록(리뷰 packet의 `# Files now`와 같은 목록)이 된다. allowed는 지금처럼 합집합이다.
- 그래서 fix round는 이 Goal이 실제로 고친 파일만 잠그고, 등록 때 넓게 적었거나 그 뒤 경로가 바뀐 선언으로 다른 Task를 막지 않는다.
- 리뷰 단계(attempt 0 `goal_review` run)는 지금처럼 잠그지 않는다. pass는 지금처럼 바로 done이다.
- 실제 변경 파일 중 review allowed 밖인 것은 touches에 넣지 않는다(touches ⊆ allowed 규칙). 남는 파일이 없거나 50개를 넘으면 기존 합집합 touches를 그대로 둔다(파일을 상위 접두로 축약하면 allowed 밖이 될 수 있어 축약하지 않는다).
- fix가 실제 변경 파일 밖이면서 allowed 안인 파일을 고치는 것은 지금처럼 허용된다(allowed는 권한, touches는 스케줄 선언). 그 파일은 잠기지 않으므로 다른 Task와 같은 줄이 겹치면 병합 때 이 Task의 충돌 round가 푼다. allowed 밖 변경은 지금처럼 §3.5 딸린 변경과 §3.2 질문(Maestro 판단)을 따른다.
- 확인:
  1. `go test ./core/engine -run '^TestGoalReview$' -count=1` exit 0. 두 Task Goal에서 done Task가 넓은 touches(`a/`)를 적었지만 `a/x.go`만 바꿨을 때: (가) 리뷰 run이 도는 동안 `a/x.go`를 touches로 가진 다른 Goal의 Task가 admission된다(리뷰 단계 비잠금). (나) 리뷰가 지적으로 끝나면 `goal-review` touches가 `["a/x.go"]`가 되고, fix round가 도는 동안 `a/x.go`를 가진 Task는 대기하고 `a/y.go`만 가진 Task는 admission된다. (다) 엔진을 같은 저장소로 다시 만든 뒤에도 좁힌 touches와 (나)의 admission이 같다. (라) 리뷰 run 중 `goal update`로 goal-review allowed를 `[a/, b/]`에서 `[a/]`로 줄인 뒤 리뷰가 `a/x.go`·`b/x.go` 변경에 지적으로 끝나면 저장 touches는 `["a/x.go"]`이고 저장 allowed 안이다.
  2. `go test ./core/graph -run '^TestGoalReviewTask$' -count=1` exit 0. 변경 파일 목록에서 touches를 만드는 함수가 allowed 밖 파일을 빼고 결과가 저장 allowed에 포함되며, 결과가 비거나 50개를 넘으면 빈 목록을 돌려주는 경우(정확한 파일 allowed 60개·변경 60개 반례 포함)가 들어 있다.
  3. 전체 검사는 gate가 한다.

## 1. 부족한 것

근거는 파일과 함수·타입 이름으로만 댄다.

1. `core/graph/goal_review.go`의 `WithGoalReview`·`GoalReviewPaths` — `goal-review`의 touches를 다른 Task touches의 합집합으로 등록 때 정한다. done Task의 touches는 `goal update`로 바꿀 수 없어(`core/store/goal_update.go`의 `changedGoalTasks`, `done_task_changed`) 경로가 바뀌거나 넓게 적힌 선언이 fix round까지 남는다. 문자열 접두 비교(`TouchesOverlap`)라 옛 파일 경로가 새 묶음 디렉터리 전체를 덮는다. → Task 1.
2. `core/engine/goal_review.go`의 `goalReviewPacket` — 이미 Task별 `taskMergeRange`와 `Git.ChangedFiles`로 실제 변경 파일을 모아 `# Files now`로 보이지만, 그 목록을 packet 문자열에만 쓰고 돌려주지 않는다. `runGoalReview`·`finishGoalReview`는 결과를 run result에만 남기고 Task touches를 건드리지 않는다. → Task 1.
3. `core/engine/scheduler.go`의 `admit`와 `core/graph/ready.go`의 `Startable`·`TouchesBlock` — 점유는 `Store.RunningTasks`의 저장 touches로 판정한다. 리뷰 단계는 Task를 running으로 두지 않아 잠그지 않고, fix round attempt만 저장 touches로 잠근다. 그래서 저장 touches를 바꾸는 것만으로 충분하다. → Task 1(변경 없음, 근거).
4. `core/store/goal_update.go`의 `extendGoalReview` — 합집합 재계산은 새 Task를 더할 때만 돌고, Goal review run이 생긴 뒤 새 Task 추가는 `review_started`로 거부된다. 그래서 fix 진입 때 쓴 touches를 뒤의 `goal update`가 되돌리지 않는다. → 변경 없음, 근거.
5. DESIGN §4.9가 "touches·allowed는 합집합이다"만 적는다. → Task 1.

## 2. 설계

**변경 파일 목록을 넘긴다.** `goalReviewPacket`이 packet·ranges와 함께 `sortedPaths(files)`를 돌려준다. `runGoalReview`는 그 목록을 `finishGoalReview`에 넘긴다. git 호출은 늘지 않는다(이미 packet을 만들 때 계산한다).

**fix 진입 때 touches를 쓴다.** `finishGoalReview`가 `changes_requested` 결과를 저장할 때, 먼저 store의 새 메서드에 변경 파일 목록을 넘긴 뒤 `FinishRun`을 한다. 그 메서드는 한 쓰기 transaction에서 `goal-review` Task의 **현재** status·allowed를 읽고, done이 아니면 `graph.ReviewTouches(files, allowed)`를 계산해 비어 있지 않을 때만 touches를 쓴다(리뷰 중 `goal update`가 allowed를 바꿀 수 있으므로 시작 때의 allowed로 거르지 않는다). touches 쓰기가 성공하고 `FinishRun`이 실패하면 리뷰가 다시 열려 같은 값을 다시 쓴다. 반대 순서의 부분 실패는 없다. 쓰기는 `goal-review` Task이고 status가 done이 아닐 때만 하며 다른 열은 바꾸지 않는다.

**touches 만들기.** `graph.ReviewTouches(files, allowed)`는 allowed가 있으면 `CoversPath(allowed, f)`인 파일만 남기고 정렬·중복 제거한다. 남은 것이 없거나 50개(`WithGoalReview`의 touches 상한)를 넘으면 빈 목록이고, 호출자는 그때 저장 touches를 바꾸지 않는다. 축약은 하지 않는다: 파일을 상위 접두로 줄이면 정확한 파일로 적힌 allowed 밖이 될 수 있다. 파일 그대로이므로 결과는 늘 allowed 안이다.

**하지 않는 것.** 등록 때 합집합(`WithGoalReview`) 변경. 리뷰 단계 잠금 추가. allowed 축소. done Task touches 갱신. pass 경로 변경. 일반 Task의 touches를 diff로 바꾸는 일(일반 Task는 시작 전에 잠가야 하므로 선언이 필요하다).

## 3. Task

**`review-diff-touches` — Goal 리뷰가 지적으로 끝나면 fix round touches를 실제 변경 파일로 바꾼다** — §0 결과·확인 1~2, §1의 1·2·5, §2.

- `goalReviewPacket` 반환에 변경 파일 목록, `runGoalReview`→`finishGoalReview` 전달, `changes_requested`일 때 touches 쓰기. `graph.ReviewTouches`(allowed 안 파일만, 비거나 50개 초과면 빈 목록). store에 `goal-review` touches 쓰기 메서드: 한 쓰기 transaction에서 현재 status·allowed를 읽고 `ReviewTouches`로 걸러, done이 아니고 결과가 비지 않을 때만 touches를 쓴다.
- DESIGN §4.9: 등록 때는 합집합이고, 리뷰가 지적으로 끝나 fix round로 들어갈 때 touches를 이 Goal Task 병합 범위의 실제 변경 파일(allowed 안, 비거나 50개를 넘으면 합집합 유지)로 바꾼다는 규칙과 이유(등록 때 선언은 넓거나 이후 경로가 바뀔 수 있고 done Task 선언은 고칠 수 없어, fix round가 Goal과 무관한 파일까지 잠근다). 수치·날짜는 쓰지 않는다.
- 변경 허용 경로: `core/engine/goal_review.go`, `core/engine/contracts_test.go`, `core/graph/goal_review.go`, `core/graph/contracts_test.go`, `core/store/goal_review.go`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/engine -run '^TestGoalReview$' -count=1`, `go test ./core/graph -run '^TestGoalReviewTask$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §4.9 Goal 사이 의존과 Goal review, §4.3 attempt 절차, §4 touches 판정 단락(`limits.shared_paths` 포함).
- 크기 약 50~80줄.
