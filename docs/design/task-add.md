# 등록된 Goal에 goal update로 Task를 더한다 (task-add)

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**사용자 요청 (2026-10-14).** "기존 goal에 태스크 추가하는 기능도 없었던것 같은데" → 진행 결정.

**관측.** `goal update`는 등록된 Task 수와 파일의 Task 수가 다르면 `task_set_changed`로 거부한다 (`core/store/goal_update.go:129`). Task가 생기는 길은 `store.AddGoal`(새 Goal)뿐이다. 그래서 진행 중 Goal에 빠진 일이 드러나면 후속 Goal + cross-goal deps(§17.47)로 돌리거나, Maestro가 `add_goal` 뒤 `close_goal`로 Goal을 갈아 끼운다. 그러면 Goal review가 원래 Goal의 일부만 보게 된다.

**결과.**
- `theora goal update`와 Maestro `update_goal`이 열린 Goal에 Task를 더한다. 파일에 있는 등록되지 않은 id가 새 Task이며 `goal add`와 같은 형식 규칙·상태(deps가 없으면 `ready`, 있으면 `pending`)로 들어가고 번호(`T-<n>`)를 받는다. 다음 tick부터 deps가 풀리면 시작된다.
- Goal에 아직 끝나지 않은 `goal-review`가 있으면 새 Task가 그 앞에 들어간다: 엔진이 `<새 Task> → goal-review` 의존을 더하고 goal-review의 touches·allowed를 모든 Task로 다시 계산한다. Task가 하나라 goal-review가 없던 Goal이 둘 이상이 되면 `goal add`처럼 goal-review를 덧붙인다.
- Goal review run이 한 번이라도 시작된 Goal에는 더할 수 없다 (design 고정과 같은 이유, task-to-main §4-2). Task 삭제·기존 Task로 들어가는 deps 변경은 지금처럼 거부한다.

**확인 방법.** 테스트(2절), gate exit 0. 착륙 뒤 열린 Goal 하나에 `goal update`로 Task를 더해 `status`에 새 `T-<n>`이 보이고 goal-review의 deps에 들어갔는지 본다.

## 1. 부족한 것

1-1. `goalUpdateTasks`(`goal_update.go:124`)가 Task 수가 다르면 거부하고, 파일의 모든 Task가 등록되어 있다고 가정한다(`task_id_changed`).
1-2. `goalUpdateEdges`(`goal_update.go:180`)가 등록된 edge 집합과 다른 모든 edge를 `deps_changed`로 거부한다.
1-3. Task를 넣는 코드(seq 부여, `checkNewTask`, cross-goal dep 존재 검사 `checkGoalDependencies`)는 `AddGoal`(`core/store/tasks.go:17`) 안에만 있다.
1-4. goal-review의 경로 계산은 `graph.WithGoalReview`(`core/graph/goal_review.go:10`) 안에 묶여 있어 다시 계산할 수 없다.
1-5. cross-goal 사이클 검사가 없다: `graph.Validate`는 같은 Goal의 edge만 본다 (`core/graph/dag.go:36`). 새 Goal은 아무도 의존하지 않아 지금까지는 사이클이 생길 수 없었지만, 기존 Goal에 Task를 더하면 생길 수 있다 (B/x가 A/goal-review에 의존하고 A의 새 Task가 B/x에 의존하면 A/goal-review → 새 Task → B/x → A/goal-review).
1-6. 문서와 계약이 금지를 적고 있다: `docs/core/design/10-cli.md:18,51`, `docs/core/design/16-phase2-first.md:157`(§16.7-3), `roles/maestro/agent.md:20`, `docs/core/OPERATOR-BRIEF.md:31`.

## 2. goal update가 Task를 더한다 (`task-append`, production)

1. **새 Task 판별.** `goalUpdateTasks`는 수 비교를 지우고, 등록된 Task가 파일에 모두 있는지 본다 (없으면 `task_deleted`, 경로 `$.tasks`). 파일에서 등록되지 않은 id는 새 Task로 모은다 (`task_id_changed` 거부를 지운다). 기존 Task의 변경 판정은 그대로다.
2. **거부.** 새 Task가 있을 때: Goal에 `stage='goal_review'` run이 있으면 `review_started`(`checkReviewDesign`과 같은 조회, `core/store/goal_review.go:64`). 새 Task 둘 이상은 서로 의존해도 된다.
3. **edge.** `goalUpdateEdges`는 등록된 edge가 파일에 모두 있는지(없으면 `deps_changed`)와, 파일의 새 edge가 모두 **새 Task로 들어가는 것**인지 본다 (기존 Task로 들어가는 새 edge는 `deps_changed`). goal-review로 들어가는 edge는 5에서 엔진이 더하므로 파일에 있어도 되고 없어도 된다. 5의 edge까지 더한 **최종 Goal 그래프**(등록 Task + 새 Task + goal-review, 같은 Goal edge 전부)를 `graph.Validate`로 다시 검사한다: 새 Task가 `deps:["goal-review"]`를 적으면 파일만으로는 DAG지만 자동 edge `<새 Task> → goal-review`와 합쳐 `cycle`이 된다. 새 Task의 cross-goal deps는 `checkGoalDependencies`로 존재를 검사한다.
4. **cross-goal 사이클.** 새 Task의 cross-goal dep 원천마다, store의 `task_edges`를 거꾸로(원천의 deps 쪽으로, cross-goal edge 포함) 따라가 이 Goal의 `goal-review`에 닿으면 `cycle`로 거부한다. 이것으로 충분하다: 이 Goal의 기존 Task 중 새 Task에 의존하게 되는 것은 goal-review뿐이고(3의 규칙), 새 Task는 아직 아무도 의존하지 않는다. 같은 Goal 안의 새 Task deps는 `ParseGoalSpec`의 `Validate`가 본다. 원천이 이 Goal의 끝난 Task에 의존하는 경우(B/x → A/old)는 사이클이 아니므로 허용한다.
5. **goal-review.** `graph`에 `GoalReviewPaths(tasks []Task) (touches, allowed []string)`를 꺼내 `WithGoalReview`가 쓴다 (동작 그대로). update에서 새 Task가 있으면:
   - 등록된 goal-review가 있고 done이 아니면: 새 Task마다 edge `<새 Task> → goal-review`를 더하고(이미 있으면 건너뜀), goal-review의 touches·allowed를 goal-review를 뺀 모든 Task의 **최종 값**(파일 값에, 키를 생략해 저장값을 유지한 `allowed`를 채운 것 — `goalUpdateTasks`가 채운 값을 돌려준다)으로 `GoalReviewPaths` 계산한 값으로 쓴다. 파일에 적힌 goal-review의 touches·allowed는 이때 무시한다.
   - goal-review가 없으면: 모든 Task(기존 + 새)에 `WithGoalReview`를 적용해 둘 이상이면 goal-review와 그 edge를 새 Task로 같이 넣는다. 파일에 id `goal-review`인 새 Task가 있으면 `goal add`처럼 그것을 쓴다.
6. **삽입.** `AddGoal`의 Task 한 개 INSERT(검사·인코딩·seq)와 edge INSERT를 `insertTask`·`insertEdge`로 꺼내 `AddGoal`과 update가 같이 쓴다. update는 새 Task를 파일 순서대로 넣는다 (번호도 그 순서). 새 Task는 run이 없으므로 `update_goal` action 기록은 없다. 출력 개수(`Updated n items`)에 새 Task 수를 더한다.
7. **문서.** `10-cli.md:18`을 "title·spec·allowed·touches를 고치고 Task를 더한다"; `10-cli.md:51`에 3·4·5의 규칙 한 문단; `16-phase2-first.md:157`의 금지 목록에서 Task 추가를 빼고 "추가는 goal review 시작 전까지, 새 Task는 goal-review 앞에 들어간다"; `OPERATOR-BRIEF.md:31`의 "(Task 집합·deps 변경 금지)"를 "(Task 삭제·기존 Task의 deps 변경 금지. 새 Task는 goal review 시작 전까지 더할 수 있고, 그러면 goal-review의 deps·touches·allowed가 다시 계산된다)"로; `roles/maestro/agent.md:20`의 "cannot add or remove Tasks"를 "can add Tasks before the Goal review starts but cannot remove Tasks"로, `roles/maestro/agent.md:33` Decline의 분할 문장을 "If the Task is too large, first update_goal: add the split-off Tasks with explicit tests and real deps and narrow the original Task's spec, then `retry` the original so its next attempt uses the narrowed spec. Only when the Goal review has started, add_goal the replacements and close_goal the original as before."로 바꾼다. `docs/core/design/17-05-maestro.md:47`의 "큰 Task의 분할(`add_goal` 뒤 `close_goal`)"을 "큰 Task의 분할(`update_goal`로 같은 Goal에 Task를 더하고 원래 Task를 `retry`로 좁힌다; review가 시작된 Goal이면 `add_goal`)"로.

**완료 조건.** `TestGoalUpdateAddsTask`(기존 Task에 의존하는 새 Task → pending, 다음 seq, goal-review deps에 새 Task, goal-review touches·allowed가 새 Task를 포함; 기존 Task의 `allowed` 키를 생략하면 저장값이 계산에 쓰여 goal-review allowed가 비지 않는다; `graph.Ready`가 새 Task를 deps가 풀린 뒤에만 낸다), `TestGoalUpdateAddsGoalReview`(Task 하나인 Goal에 하나를 더함 → goal-review가 생기고 두 Task에 의존), `TestGoalUpdateRejectsTaskAddition`(goal_review run 뒤 추가 → `review_started`; 새 Task가 `deps:["goal-review"]` → `cycle`; 등록된 Task를 빼면 `task_deleted`; 새 edge가 기존 Task로 들어가면 `deps_changed`; 없는 cross-goal dep → `missing_dependency`; B/x가 A/goal-review에 의존하는데 A의 새 Task가 B/x에 의존 → `cycle`; B/x가 A의 다른 Task에만 의존하면 허용; 각각 DB 그대로), `TestGoalUpdateRejectsStructureChanges`의 `addition` case를 지우고(`TestGoalUpdateAddsTask`가 대신한다) `deletion` case는 `task_deleted`로, `TestWithGoalReview` 기존 단언 그대로 통과. `cmd/theora/tasks_test.go:96`의 addition case는 끝난 Goal이라 `goal_completed`로 그대로 거부된다(바꾸지 않는다). 역할 계약 테스트 통과. 변경 허용 경로: `core/store/`, `core/graph/`, `cmd/theora/tasks_test.go`, `docs/core/design/`, `docs/core/OPERATOR-BRIEF.md`, `roles/maestro/agent.md`, `core/agent/packet_test.go`, `core/agent/maestro_test.go`. touches: `core/store/goal_update.go`, `core/store/goal_update_test.go`, `core/store/tasks.go`, `core/graph/goal_review.go`, `docs/core/design/10-cli.md`, `docs/core/design/16-phase2-first.md`, `docs/core/design/17-05-maestro.md`, `docs/core/OPERATOR-BRIEF.md`, `roles/maestro/agent.md`. deps: `touches-update/touches-edit` (같은 `goal_update.go`·문서를 고친다).

## 3. 하지 않는 것

- Task 삭제, 기존 Task의 deps 변경.
- goal review가 시작된 Goal에 추가 (새 Goal을 만든다).
- `goal update` 직후의 GitHub issue 사본 갱신 (엔진이 병합·리뷰 통과 때 최신 Task 목록으로 갱신한다, `core/engine/goal_issue.go:48`; 로컬 Goal 카드가 정본).
- 콘솔에서 Task 추가 UI.
