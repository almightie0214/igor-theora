---
description: Goal·Task 모델, 상태 전이 규칙, 실패 분류와 재시도·분할 선택, ready·touches 계산을 담은 core/graph의 현재 구조
---

# Task 생명주기

`core/graph`는 Goal·Task·edge 모델과 상태 전이를 가진 순수 패키지다(SQLite·Git·시간을 모른다). 전이를 계산하는 곳은 여기 한 곳이고, 적용하는 곳은 `core/store`의 `ApplyTransition` 한 곳이다([[저장소-Store]]). 이 한 쌍이 "한 lifecycle, 한 writer"라는 구조 불변을 만든다(`docs/code-structure-policy.md` §4.1).

## 상태

`core/graph/model.go`의 `Status`는 `pending`(선행 미완) · `ready` · `running` · `paused` · `done` · `blocked`다.

- `paused`는 `PauseReason`이 `user_stop`(사용자 stop) 또는 `answer_wait`(사람 답 대기 만료)다.
- `done`은 `MergedCommit`을 가진다. `blocked`는 `closed: ` 접두 사유뿐이다. 즉 엔진이 Task를 막는 길은 사용자 close 하나다.
- Goal 상태는 저장하지 않는다. `GoalStatus(tasks)`가 Task에서 `done`·`closed`·`blocked`·`open`을 계산한다.

## 전이: `graph.Next`

`Next(task, event)`는 `EventKind`(`dependencies_done`, `dependencies_added`, `attempt_started`, `attempt_failed`, `attempt_split`, `attempt_continued`, `attempt_merged`, `review_passed`, `reopen`, `close`, `user_stopped`, `execution_started`, `answer_wait_expired`)에 대해 `Transition`을 돌려주거나 `ErrTransitionNotAllowed`·`EventError`를 돌려준다. 호출자가 슬롯과 병합 참조를 확인하고, 이 패키지는 외부 효과가 없다.

- `pending→ready`는 선행이 모두 done일 때, `ready→running`은 attempt 시작이다. attempt는 처음 시작에 0에서 1이 된다.
- `ready→pending`(`dependencies_added`)은 새 선행이 걸려 선행이 남았을 때만 되고 모두 done이면 거부한다. 실행 중이던 attempt가 선행을 담지 못해 `attempt_continued`로 다음 attempt에 넘어간 Task도 이 전이로 pending이 된다. 규칙은 [[실행-중-선행-추가]]에 있다.
- `running→ready`(`attempt_failed`, `attempt_continued`)와 `running→pending`(`attempt_split`), `running→done`(`attempt_merged`)이 있다. 병합 commit이 비면 거부한다.
- `ReviewPassed`는 Goal 검토 Task(`Task.GoalReview`)나 비교(compare) Task에서만 유효하다. 리뷰만 통과해 done이 되는 경로다.
- 사용자 stop은 running(또는 background Goal 검토 Task, 이미 답 대기 중인 paused)에서만 `paused`로 보낸다. 실행 선택 자체는 상태를 바꾸지 않는다. `execution_started`는 선행이 모두 끝난 paused Task를 attempt가 있으면 running으로, attempt 없는 background Goal 검토 Task면 ready로 되돌릴 때만 쓴다.
- `close`는 pending·ready·blocked·paused에서만 되고 사유가 필수다. `reopen`은 `closed:` 사유의 blocked만 연다(선행이 끝났으면 ready, 아니면 pending).

## 실패의 분류

`ConsumesAttempt(failure)`가 attempt를 소모하는 실패를 정한다: `no_submit`, `empty_candidate`, `gate_failed`, `review_rejected`, `merge_conflict`, `merged_gate_failed`, `merge_raced`, `context_overflow`, `compaction_failed`, `no_progress`, `tool_denied`, `internal_error`. 소모하지 않는 실패는 `interrupted`, `provider_unavailable`, `provider_rejected`, `conflict_unresolved`이며 `running→ready`로 attempt를 쓰지 않고 돌아간다.

소모하는 실패(소진 실패)는 일반 `attempt_failed` 이벤트로 보낼 수 없다(`exhausted_failure`). 대신 `ChooseFailure(failure, step, compare)`가 정한 하나의 규칙을 따른다: 첫 소진(`step` 0)에는 같은 모델·새 대화·새 worktree로 **재시도**(`ChoiceRetry`), 두 번째 소진(`step` 1)에는 다음 모델·새 대화·새 worktree로 **재시도**(`ChoiceRetry`), 세 번째 소진(`step` 2 이상)에는 작은 선행 Task로 **분할**(`ChoiceSplit`, 원 Task는 pending). 비교 Task는 분할하지 않고 재시도만 한다. 이 규칙을 적용하는 엔진 쪽은 `core/engine/attempt_return.go`의 `returnAttempt`다. 재시도는 `retryAttempt`가 실패한 모델의 위치와 단계·유지 여부(`Step`·`Keep`)를 store에 적용하고(다음 모델은 run을 열 때마다 그때 설정 사슬에서 고른다 → [[다음-attempt-모델-선택]]), 분할은 분할 Task를 쓰는 자식 run의 결정을 받아 `core/engine/attempt_split.go`의 `applyAttemptSplit`이 store의 `ApplyAttemptSplit`으로 반영한다. 분할은 원 Task 사양에 마지막 분할의 통합 의무 한 층만 남긴다(앞 분할의 층은 대체한다 → [[분할-통합-의무]]). 분할은 attempt 번호를 바꾸지 않지만 분할 뒤 재개 구간은 새 실행 구간이라 앞 구간의 재시도 판정을 물려받지 않는다(첫 모델 → 같은 모델 재시도 → 다음 모델 재시도 → 분할을 처음부터 다시 따른다 → [[다음-attempt-모델-선택]]). 소진 실패는 fix round 횟수가 아니라 같은 문제가 되풀이될 때(같은 blocking 리뷰 지적, 같은 gate 실패 항목, 겹치는 충돌 표식) 만들어진다 → [[맴돌기-판정]]. 왜 blocked가 아닌가: 막힘은 사람이 판단할 일이므로 엔진은 스스로 포기하지 않고 재시도와 분할로 작게 만들어 계속 진행한다.

## 준비·선택·우선순위

- `Ready(tasks, edges)`는 선행이 모두 done인 pending/ready Task를 seq 순으로 모은다.
- `Startable(ready, running, shared)`는 이미 실행 중이거나 먼저 고른 Task와 배제 경로가 겹치는 Task를 뺀다. 배제 경로는 `ExclusionTouches`로 카드 `touches`에 `ask_reviewer paths`로 얻은 점유(`Task.Claims`)를 더한 것이며, `touches`가 비면 점유가 있어도 비어 있는 전역 잠금이다. `limits.shared_paths`는 겹침에서 제외되지만, 한쪽이 경로를 비워 두면 전체와 겹치는 것으로 본다(`TouchesBlock`). 슬롯 한도는 호출자(엔진) 몫이다. 비교 Task(`Isolated`)는 겹침으로 막거나 막히지 않는다. 점유의 저장·시작 경쟁·종료는 [[경로-점유와-동시-실행-배제]]에 있다.
- `ExecutionScope`/`ExecutionCandidates`(`core/graph/execution.go`)는 start·stop 범위(project·goal·task·tasks)를 Task로 펼치고 필요한 미완료 선행을 포함한다. 선택 상태의 저장은 `core/store/execution.go`가 generation 비교로 한다.
- `PriorityGroups`·`ChainLengths`(`core/graph/priority.go`)는 Goal 우선순위와 후행 사슬 길이로 후보 순서를 만든다.
- `WithGoalReview(goal, tasks, edges, title)`는 Task가 2개 이상이고 `goal.Compare`가 아닐 때, 이미 `GoalReview`·비교 Task가 없으면 `GoalReview: true`인 마지막 검토 Task를 모든 Task의 후행으로 덧붙인다(이름이 아니라 `Task.GoalReview` 열로 구분하며 등록할 때 `addGoalTx`가 일반 `T-<m>` 번호를 부여한다 → [[번호-정본-식별자]]). 예약 Goal은 시드 행이라 이 경로를 지나지 않는다. touches·allowed는 Task들의 합집합이며 너무 크면 접두로 줄인다(`GoalReviewPaths`).

## Goal 카드 입력

`core/graph/spec.go`의 `ParseNewGoalSpec`(새 카드: `id` 거부, `tasks` 1개 이상)·`ParseDraftGoalSpec`(설계 초안)·`ParseGoalSpec`(기등록 카드 전체)가 Goal JSON을 검증한다. Goal 필드는 `id`(기등록 `G-<n>`만), `title`, `spec`, `summary`, `defect_of`, `related_goals`, `design`, `tasks`이고 Task 필드는 `id`(기등록 `T-<m>`만), `title`, `spec`, `deps`, `touches`, `brief`, `allowed`, `checks`다. 새 Task끼리의 `deps`는 카드 `tasks`의 1-based 순번이다 → [[번호-정본-식별자#카드에서 번호를 쓰는 규칙]]. 모르는 키는 거부한다. `touches`가 빠지면 `SuggestTouches`가 저장소 head의 파일에서 후보를 제안한다. `ParseGoalPatch`(`core/graph/goal_patch.go`)는 갱신에서 바꿀 부분만 받는다. 등록과 갱신의 흐름은 [[Goal-설계-대화]]에 있다.

다음으로 실행이 어떻게 이 전이를 일으키는지는 [[Attempt-단계와-병합]]과 [[엔진-스케줄러]]를 본다.
