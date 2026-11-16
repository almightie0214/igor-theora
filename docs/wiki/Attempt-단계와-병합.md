---
description: Task 하나의 attempt가 prepare부터 merge까지 거치는 단계, round·수정 흐름, 병합과 게시의 직렬화, 재시작 복구 규칙
---

# Attempt 단계와 병합

attempt는 Task를 한 번 시작해서 끝까지 미는 단위다. 엔진이 단계를 소유하고 구현 에이전트는 commit·merge·push를 하지 않는다. 상태 전이 규칙은 [[Task-생명주기]], 이 단계를 호출하는 스케줄러는 [[엔진-스케줄러]]에 있다. 코드는 `core/engine`의 `attempt.go`, `round_stages.go`, `stages.go`, `merge*.go`, `main_merge.go`에 모여 있다.

## 단계 순서

`runAttemptStages`(`core/engine/attempt.go`)가 `prepare → (round: implement → capture → review → gate)* → merge`를 돌린다. 각 단계는 `stage()`가 run 행을 열고 닫는다(`runs.stage`의 값: `prepare`, `implement`, `capture`, `gate`, `review`, `merge` 외에 보조 역할의 `curate`, `goal_review`, `design`, `design_review`, `retro`, `check`, `wiki`, `grade`, `advisor`, `core/store/schema.sql`).

1. **prepare.** upstream을 fetch한 뒤 remote-tracking head를 base로 `theora/<goal>/<task>/a<n>` 브랜치의 worktree를 만든다(`taskTree`가 `.theora/worktrees/<goal>--<task>--a<n>`을 정한다). 되돌림(revert) Task는 대상 범위를 되돌린 commit으로 시작한다. 선행이 있는 running Task의 현재 실행 구간 base가 선행 병합 commit을 담지 못하면 엔진이 이 attempt를 끝내고 다음 attempt를 새 base로 prepare부터 시작한다 → [[실행-중-선행-추가]].
2. **implement.** `implementer` run이 `submit` 종료 tool을 불러야 성공이다. 안 부르면 `no_submit`이다. 병렬 lane(최대 4)은 같은 worktree의 자식 run이고 경로 잠금으로 배타다. 질문은 `ask_reviewer`(advisor 자식이 답함)와 `wait_answer`로 하고 사람 답 대기는 20분 뒤 paused가 된다([[에이전트-루프]], [[교훈-판정기-회고]]).
3. **capture.** `add -A`와 고정 신원 commit으로 candidate를 만든다(`gitops.Capture`). 그 attempt가 아직 후보를 받아들이지 않은 round 1에서 worktree HEAD의 내용이 base와 같으면(무변경) `empty_candidate`이고(승인된 무변경 Goal fix는 `unchangedGoalFix`가 후보로 받는다) 충돌 표식이 남으면 충돌 round로 간다. "내용이 같다"는 commit 번호가 아니라 `sameContent`(`core/engine/task_git.go`)로 판정한다. 두 commit이 같거나 `Git.ChangedFiles(base, commit)`가 비면 같고, 조회가 실패하면 오류를 그대로 돌려준다. implement를 이어 가려고 통합 head를 병합한 commit은 번호만 base와 달라 예전에는 후보로 받아들여져 빈 diff가 검토까지 갔는데, 지금은 여기서 걸러진다. 이미 후보가 있는 재capture(재시작 뒤)와 round 2 이상의 이어 가기는 이전 후보를 그대로 잇는다(`unchangedCapture`). 같은 `sameContent`가 `goalFixReview`(`core/engine/goal_review.go`)에서 지적을 모두 거절한 수정 제출에 reviewer packet의 `UnchangedFix` 안내를 싣는 기준이다. 구현자가 만든 개발 보조물(`save_skill`·`save_tool`)은 `core/engine/asset_*.go`가 얼려 두었다가 리뷰 통과 뒤 한 번만 게시한다.
4. **review.** `reviewRound`가 먼저 Task `checks`와 base/candidate 회귀 검사(`runCandidateChecks`, 구현자가 `submit`의 `adjacent`에 `2a` 규칙으로 선언한 검사를 base와 candidate에서 한 쌍으로 돌린다)를 후보에서 실행한다. gate 정의가 없어도 돈다. 실패하면 reviewer 없이 `gate_failed`다. 통과하면 새 대화의 `reviewer`가 base..candidate를 읽기 전용으로 판정한다(`submit_review`). `changes_requested`면 `review_rejected`로 같은 implementer 대화에 findings를 붙인 수정 round를 돈다. 검토 범위(allowed 경로와 바뀐 파일) 안 파일의 지적은 minor일 수 없고 `submit_review`가 범위 안 minor를 거부하므로, 작은 결함도 이 수정 round에서 고친다 → [[검토-범위와-minor-지적]].
5. **gate.** review PASS 뒤 attempt base의 `theora.gate.json` 명령만 candidate에서 실행한다(`roundGate`). 정의 파일이 없으면 건너뛴다(통과가 아니다). 실패는 같은 대화의 수정 round로 가고 `limits.max_fix_rounds`에 닿으면 소진 실패다. 이유는 [[Gate와-검사]].
6. **merge.** `mergeLocked`가 엔진 전역 `mergeMu` 아래에서 최대 4번 `publishDirect`를 시도한다. 각 시도는 fetch → 병합 대상 head 계산 → 필요하면 `integrationCandidate`(base와 head가 다르면 병합하고 병합 tree gate `mergedGate`를 다시 돌림, 리뷰는 다시 하지 않음) → `publishMerge`다. `merge_validated{head, commit}` 노트를 **push 전에** 남기고 non-force push하며, 결과를 저장한 뒤에만 done이다. push가 경쟁에서 지면 다시 시도하고 4번 다 지면 `merge_raced`다.

## 왜 이렇게 나뉘나

- 리뷰 PASS와 gate 성공(또는 정의 부재)이 모두 있어야 병합한다. gate 실패나 blocking finding을 남긴 채 통합하지 않는다.
- 병합만 전역 직렬이고 나머지는 병렬이다. `lockAttemptMerge`는 `mergeMu`를 잡고 있다가 바이너리 교체가 대기 중이면 놓는다(`holdAttempt`).
- push 의도를 push 전에 노트로 남기므로 재시작 뒤 `finishPublished`가 `merge_validated` commit이 이미 head의 조상인지로 게시 여부를 확정한다(`merge_confirm` 진입, `resumeStages`/`confirmPublication`). 게시 확인에 실패하면 done 대신 `interrupted`로 둔다(`PublicationUnknown`).
- 충돌과 병합 tree gate 실패는 `mergeResult.Continue`로 같은 Task의 round(충돌 해소 round, 병합 gate 수정 round)로 돌아간다. `merged_gate_failed` 수정 횟수는 `max_fix_rounds`로 센다(`core/engine/merge_gate.go`). 충돌 전용 역할이나 자동 rebase는 두지 않는다.
- 사용자 checkout의 전진은 부가 기능이다. `advanceLocal`은 fetch 없이 추적 head로 ff-only 전진을 시도하며 실패해도 게시 판단에 쓰지 않는다.

## 재시작과 복구

- 재시작하면 열린 run은 `interrupted`로 닫고(`core/engine/reset.go`의 `resetRunningTasks` 계열), 진행 중이던 attempt는 capture부터 다시 한다. 단계 중간 재개는 없다. 단 implement run이 열려 있던 경우는 기존 run·event·worktree로 이어 쓴다.
- 분할로 pending이 된 Task는 선행이 끝난 뒤 죽은 worktree를 이어 쓰지 않고 prepare부터 다시 한다.
- worktree 대조가 실패하면 salvage patch(`gitops.Salvage`)를 남기고 새 worktree로 시작한다.

## 실패와 그 뒤

단계가 오류로 끝나면 `fail()`이 `graph.Failure`로 분류하고(`core/engine/attempt.go`), 소모하는 실패는 `returnAttempt`가 재시도 또는 분할을 정한다([[Task-생명주기]]). provider 장애·사용자 stop 같은 소모하지 않는 실패는 attempt를 쓰지 않고 `ready`/`paused`로 돌아간다([[Provider와-계정]]).

## Goal review

Task가 2개 이상인 Goal에는 등록 때 `goal-review` Task가 붙는다. `checkGoalReviews`(`core/engine/goal_review.go`)는 이 Task를 일반 attempt 슬롯이 아닌 슬롯 밖 `goalReview` run으로 먼저 돌려 Task별 병합 범위(`goalReviewMerge`)와 현재 main을 검토한다. PASS면 곧바로 done(`ReviewPassed` 이벤트), 지적이면 그 Task가 일반 attempt(round 1 `# Findings`)로 고친다. packet은 `goal-review` Task의 allowed가 있으면 `Allowed paths:` 줄로 싣고, 검토 범위는 그 줄과 `# Files now`다(`goalReviewPacket`, [[검토-범위와-minor-지적]]).

## 병합 뒤 후속

Task가 done이 되어 Goal의 마지막 Task면 `requestCheck`(`core/engine/check.go`)가 `RequestWiki`를 기록한다 → [[위키-파이프라인]]. 같은 곳에서 착륙 확인(checker) 요청도 정한다 → [[교훈-판정기-회고]]. 병합이 성공하면 교훈 쌍을 기록하고 curator를 깨운다(`recordLessons`, `lessonsDue`).
