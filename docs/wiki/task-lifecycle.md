---
description: Goal과 Task의 상태 전이, attempt 안의 prepare부터 merge까지의 단계, 실패 분류와 재진입 규칙을 설명한다
---

# Task 수명주기와 attempt 절차

정본은 `docs/core/design/04-execution.md`(§4)다. 코드 위치는 `core/graph/transition.go`(순수 전이), `core/store/actions.go`·`tasks.go`(적용), `core/engine/attempt.go`·`stages.go`·`round_stages.go`·`merge.go`(실행)이다.

## 상태와 전이

Task 상태는 `pending`(선행 미완료), `ready`, `running`, `done`(`merged_commit` 있음), `blocked`(`blocked_reason` 있음), `paused`다. 직접 바꾸지 않고 `graph.Next`가 사건(`DependenciesDone`, `AttemptStarted`, `AttemptMerged`, `Retry`, `Answer`, `BudgetGrant`, `Close`, `UserStopped`, `ExecutionStarted` 등)을 받아 결과 상태·attempt·reason·merged commit을 함께 돌려준다. store에는 별도 전이 계산이 없다. Goal 상태는 저장하지 않고 Task에서 계산한다(`model.go`의 `GoalStatus`).

- 최초 `AttemptStarted`만 attempt를 0에서 1로 만든다. 소모 실패는 상한 미만이면 번호를 올리고, 상한에 닿으면 `blocked`다.
- `Retry`는 attempt를 0으로 돌리고 `Answer`·`BudgetGrant`·reset은 유지한다. `Answer`는 `needs_input: ` 막힘에만, `BudgetGrant`는 `budget_exhausted: `·`line_budget: ` 막힘에만 허용된다.
- 실행 선택(`start`/`stop`/`restart`)은 lifecycle과 별개다. `start`·`stop`은 선택만 저장하고 상태를 바꾸지 않는다. Task 범위 `restart`만 같은 transaction에서 closed가 아닌 blocked를 `Retry`로 풀고 선택을 저장한다 (`core/store/execution.go`의 40행 부근 검증과 88행 분기, [[console-board-and-detail]]).

## attempt 단계

각 단계 진입은 새 run을 연다. 같은 `(goal, task, attempt, round, stage)`에 여러 run이 있을 수 있어 식별자는 정수 `runs.id`다.

1. **prepare** — base는 `attemptHead`가 고르는 통합 head(upstream 있으면 remote-tracking, 없으면 `refs/theora/<branch>`)다. 등록 설계가 통합 head에 발행(`Design <goal>` commit)된 뒤에만 admission을 진행한다. 이전 attempt의 worktree는 확인 후 이어받는다 (`inherit.go`, `inherit_move.go`).
2. **implement** — implementer 루프. 성공하려면 `submit`이 필요하다. `delegate`로 같은 worktree의 독립 경로를 lane 1~4개에 맡길 수 있다(`lanes.go`). submit 때 직전 리뷰 지적에 `fixed`가 있으면 원인 판정(`cause_check.go`)이 한 번 돈다.
3. **capture** — 엔진이 worktree 변경을 add·commit해 candidate로 기록한다. main head가 움직였으면 `capture_sync`로 병합한다. 충돌은 충돌 round로 보낸다 (`capture_sync.go`, `conflict*.go`).
4. **gate** — base의 `theora.gate.json`으로 후보 tree를 검사한다. 파일이 없을 때만 gate 없이 리뷰로 가며 결과에 `gate: "absent"`를 남긴다 ([[gate-and-quality-rules]]).
5. **review** — reviewer가 읽기 전용 도구로 `base..candidate`를 보고 `submit_review`한다. 지적은 같은 implementer 대화의 fix round로 이어지며 implementer는 지적마다 고치거나 근거와 함께 거절한다.
6. **merge** — 엔진 전역 merge mutex 아래에서 head를 읽고 병합한다. head가 base와 같지 않으면 integration worktree에서 병합 tree gate를 다시 돌린다. 게시 전 `merge_validated{head,commit}` note를 쓰고, 게시 뒤 결과를 저장한 다음에만 Task를 done으로 전이한다. 경합이면 최대 4회 시도한다 ([[git-and-publishing]]).

비교 Task(`compare`)는 merge 대신 candidate를 `refs/theora-compare/<goal>/<task>`에 보존한다 ([[compare-ab]]).

## 실패 분류

실패 종류(`core/graph/model.go`): `no_submit`, `empty_candidate`, `gate_failed`, `review_rejected`, `merge_conflict`, `conflict_unresolved`, `merged_gate_failed`, `merge_raced`, `budget_exhausted`, `line_budget`, `compaction_failed`, `no_progress`, `provider_unavailable`, `provider_rejected`, `tool_denied`, `needs_input`, `interrupted`, `internal_error`.

- attempt를 **소모하지 않는** 것: `interrupted`, provider 장애, 질문(`needs_input`), `conflict_unresolved`, implement 토큰·시간 한도 대기. 이유는 provider 장애와 질문을 Task 결함으로 세지 않기 위해서다.
- `provider_unavailable`은 새 run admission을 `provider_backoff` 동안 멈추고, `provider_rejected`는 로그인 수정 확인 전까지 멈춘다. 둘 다 메모리 상태이며 엔진 재시작 때 초기화된다 ([[providers-and-accounts]]).
- 소모 실패는 worktree·브랜치를 지우지 않고 patch를 `.theora/salvage/`에 남긴다. 다음 prepare가 이어받기를 판정한다.

## 재기동과 재진입

별도 checkpoint 표를 두지 않는다. 시작 때 한 번 `reset`이 열린 run을 `interrupted`로 닫고, 기존 runs·events·worktree에서 대화·round·submit·gate 출력을 복원한다 (`reset.go`, `restart*.go`). 복원 불가면 그 Task만 ready로 되돌린다. 바이너리 교체도 같은 복원을 쓰므로 안전 경계에서만 일어난다 ([[engine-process]]).

## 스케줄러

엔진은 시작 때 한 번, 이후 wake를 받을 때만 tick한다(`core/engine/scheduler.go`, 주기 타이머 없음). `max_parallel_tasks`가 동시 attempt 수를 제한하고, `touches`(동시 실행 배제 선언)의 경로 포함 관계로 겹치는 Task는 함께 돌지 않는다. 순위가 있는 Goal 후보가 자리를 못 얻으면 낮은 순위 구현 Task를 멈추는 자리 양보가 있다. 보조 역할 worker(brief·retro·check·grade·wiki·maestro·curator 등)는 Task 슬롯 밖 background 칸에서 돈다 (`background_jobs.go`).

## Goal 사이

Goal review는 Task가 둘 이상인 Goal의 마지막 Task다(`goal_review.go`). Goal이 done이 되는 두 자리(마지막 Task 병합, Goal review pass)에서 엔진이 `wiki_request`와 조건부 `landing_check_request` note를 Goal당 한 번 남긴다 ([[project-wiki]], [[mcp-and-landing-check]]).
