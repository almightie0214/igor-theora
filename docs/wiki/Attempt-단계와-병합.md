---
description: Task 하나의 attempt가 prepare부터 merge까지 거치는 단계, round·수정 흐름, 병합과 게시의 직렬화, 재시작 복구 규칙
---

# Attempt 단계와 병합

attempt는 Task를 한 번 시작해서 끝까지 미는 단위다. 엔진이 단계를 소유하고 구현 에이전트는 commit·merge·push를 하지 않는다. 상태 전이 규칙은 [[Task-생명주기]], 이 단계를 호출하는 스케줄러는 [[엔진-스케줄러]]에 있다. 코드는 `core/engine`의 `attempt.go`, `round_stages.go`, `stages.go`, `merge*.go`, `main_merge.go`에 모여 있다.

## 단계 순서

`runAttemptStages`(`core/engine/attempt.go`)가 `prepare → (round: implement → capture → review → gate)* → merge`를 돌린다. 각 단계는 `stage()`가 run 행을 열고 닫는다(`runs.stage`의 값: `prepare`, `implement`, `capture`, `gate`, `review`, `merge` 외에 보조 역할의 `curate`, `goal_review`, `design`, `design_review`, `retro`, `check`, `wiki`, `grade`, `advisor`, `core/store/schema.sql`).

1. **prepare.** upstream을 fetch한 뒤 remote-tracking head를 base로 `theora/G-<n>/T-<m>/a<k>` 브랜치의 worktree를 만든다(`taskTree`가 프로젝트의 `<project>/.theora/worktrees/G-<n>--T-<m>--a<k>`을 정한다. 번호 형식은 `core/gitops/goal_branch.go`가 강제한다 → [[번호-정본-식별자#명령·경로·주소]]). 되돌림(revert) Task는 대상 범위를 되돌린 commit으로 시작한다. 선행이 있는 running Task의 현재 실행 구간 base가 선행 병합 commit을 담지 못하면 엔진이 이 attempt를 끝내고 다음 attempt를 새 base로 prepare부터 시작한다 → [[실행-중-선행-추가]].
2. **implement.** `implementer` run이 `submit` 종료 tool을 불러야 성공이다. 안 부르면 `no_submit`이다. 병렬 lane(최대 4)은 같은 worktree의 자식 run이고 경로 잠금으로 배타다. 질문은 `ask_reviewer`(advisor 자식이 답함)와 `wait_answer`로 하고 사람 답 대기는 20분 뒤 paused가 된다([[에이전트-루프]], [[교훈-판정기-회고]]).
3. **capture.** 후보는 capture 뒤의 worktree HEAD 하나다. 판정 규칙은 [[Attempt-단계와-병합#capture 후보 판정]]에 따로 적었다. 요지: 엔진이 `add -A`와 고정 신원 commit으로 남은 변경을 HEAD 위에 commit하고(`gitops.Capture`), 남은 변경이 없으면 구현자가 직접 옮겨 둔 HEAD가 후보다. 충돌 표식이 남으면 충돌 round로 간다. "내용이 같다"는 commit 번호가 아니라 `sameContent`(`core/engine/task_git.go`)로 판정한다. 두 commit이 같거나 `Git.ChangedFiles(base, commit)`가 비면 같고, 조회가 실패하면 오류를 그대로 돌려준다. implement를 이어 가려고 통합 head를 병합한 commit은 번호만 base와 달라 후보로 받아들여지면 빈 diff가 검토까지 가므로 이 판정으로 걸러진다. 같은 `sameContent`가 `goalFixReview`(`core/engine/goal_review.go`)에서 지적을 모두 거절한 수정 제출에 reviewer packet의 `UnchangedFix` 안내를 싣는 기준이다. 구현자가 만든 개발 보조물(`save_skill`·`save_tool`)은 `core/engine/asset_*.go`가 얼려 두었다가 리뷰 통과 뒤 한 번만 게시한다.
4. **review.** `reviewRound`가 먼저 Task `checks`와 base/candidate 회귀 검사(`runCandidateChecks`, 구현자가 `submit`의 `adjacent`에 `2a` 규칙으로 선언한 검사를 base와 candidate에서 한 쌍으로 돌린다)를 후보에서 실행한다. gate 정의가 없어도 돈다. 실패하면 reviewer 없이 `gate_failed`다. 통과하면 새 대화의 `reviewer`가 base..candidate를 읽기 전용으로 판정한다(`submit_review`). 검토자가 `browser serve`로 명령 serve를 썼다면 run 직후 `guardReviewTree`(`core/engine/review_tree.go`)가 worktree를 candidate와 비교해 되돌리고, 바뀐 경로가 있으면 그 검토 run을 기존 `tool_denied` 실패로 끝낸다 → [[브라우저-도구#검토 run 뒤 worktree 검사]]. `changes_requested`면 `review_rejected`로 같은 implementer 대화에 findings를 붙인 수정 round를 돈다. 같은 blocking 지적이 두 번 연속 해결되지 않았을 때만 attempt가 소진 실패로 끝나고, 횟수 상한은 없다 → [[맴돌기-판정]]. 검토 범위(allowed 경로와 바뀐 파일) 안 파일의 지적은 minor일 수 없고 `submit_review`가 범위 안 minor를 거부하므로, 작은 결함도 이 수정 round에서 고친다 → [[검토-범위와-minor-지적]].
5. **gate.** review PASS 뒤 attempt base의 `theora.gate.json`을 candidate에서 실행한다(`roundGate`): `prepare` → 선행 `commands` → `tests` → 후행 `commands` 순서다. 정의 파일이 없으면 건너뛴다(통과가 아니다). 실패는 같은 대화의 수정 round로 가고, 앞 round의 gate 실패에도 있던 실패 항목(같은 케이스·같은 정규화한 사유)이 다시 실패해야 소진 실패다(횟수 상한 없음) → [[맴돌기-판정]]. 같은 attempt의 다음 round는 앞 gate 결과로 재실행 범위를 좁힌다 → [[관계도-테스트-선택#다음 round 재사용]]. 검사 구조는 [[Gate와-검사]].
6. **merge.** `mergeLocked`가 프로젝트마다 하나인 merge 잠금(`mergeMu`, 용량 1 채널이라 context로 풀린다 → [[엔진-스케줄러#멈춘 명령이 남을 붙잡지 않는다]]) 아래에서 최대 4번 `publishDirect`를 시도한다. 각 시도는 fetch → 병합 대상 head 계산 → 필요하면 `integrationCandidate`(base와 head가 다르면 병합하고 병합 tree gate `mergedGate`를 다시 돌림, 리뷰는 다시 하지 않음) → `publishMerge`다. `merge_validated{head, commit}` 노트를 **push 전에** 남기고 non-force push하며, 결과를 저장한 뒤에만 done이다. push가 경쟁에서 지면 다시 시도하고 4번 다 지면 `merge_raced`다.

## capture 후보 판정

구현자는 `run` 도구로 `git commit`을 못 하지만(`TaskCommandPolicy`) 스크립트나 외부 바이너리 구현자는 worktree에서 직접 commit·reset·병합 마무리를 할 수 있다. 그래서 capture는 "엔진이 commit할 나머지"가 아니라 capture 뒤 worktree HEAD를 후보로 본다. 판정은 `captureCandidate`(`core/engine/stages.go`)가 `acceptCaptureHead`(`core/engine/task_git.go`)로 한 곳에서 round와 상관없이 같은 순서로 한다.

1. `captureCandidate`는 엔진이 round 시작 전에 끝낸 병합(`a.capturedHead`)이 있으면 그것을 후보로 받고 끝난다. 아니면 충돌 표식을 검사한 뒤 `Git.Capture`를 부른다. `ErrNothingToCommit`이면 `treeHead`가 돌려준 HEAD를 쓴다. `gitops.Capture` 자체는 이 때문에 바뀌지 않았다.
2. HEAD가 attempt base를 포함하지 않으면(`IsAncestor`) 후보가 없다. 고아 commit이나 base보다 오래된 commit이다. capture run 결과에 `head`·`base`·`rejected: "head_without_base"`를 남기고 `gitops.ErrNothingToCommit`(`empty_candidate`)로 끝난다.
3. 앞 후보(`a.candidate`, 없으면 빈 값)가 없고 HEAD 내용이 base와 같으면 1라운드 무변경 규칙이다. 개발 보조물이 있거나(`a.assetDigest`) 승인된 무변경 Goal fix(`unchangedGoalFix`)면 받고 아니면 `empty_candidate`다.
4. 그 밖에는 `a.candidate = HEAD`이고 결과는 `candidate_commit`이다. HEAD 내용이 앞 후보(없으면 base)와 같으면 `unchanged: true`가 붙는다. 이 값은 "후보 내용이 앞 후보와 같다"는 뜻이라, 엔진이 만든 revert commit에서 시작한 무수정 capture나 구현자가 마무리한 충돌 병합 commit에는 붙지 않는다. `unchanged`를 읽는 병합 tree round의 건너뜀(`unchangedMergedCapture`)은 후보 id가 앞 후보와 같을 때만 쓰므로 동작은 같다.

후보 없음은 빈 값으로만 나타내고 base id로 바꿔 적지 않는다. 수정 round에서 구현자가 base로 되돌려 base commit 자체가 후보가 될 수 있어서다(앞 후보 내용은 착륙하지 않고 리뷰가 판단한다). `a.candidate`는 모든 round의 run 행 `CandidateCommit`에 적히고 재시작이 마지막 run 행에서 되살리므로, 다음 round·재시작 뒤 재capture도 같은 앞 후보를 본다. 그 뒤 `capture`(`core/engine/capture_sync.go`)가 통합 head가 움직였으면 `finishCaptureSync`로 후보에 병합하는 흐름은 그대로다.

### 충돌 표식은 base 기준으로 검사한다

`checkConflictMarkers`(`core/engine/conflict_markers.go`)는 `StageFiles(worktree, a.base)`(`core/gitops/merge_head.go`)를 본다. `StageFiles`는 `add -A` 뒤 `diff --cached --name-only --no-renames --diff-filter=d -z <from>`이라 `from` 뒤로 commit된 파일과 안 된 파일이 모두 나온다. 그래서 구현자가 표식이 남은 병합을 commit으로 마무리하거나 표식을 commit해도 `conflict_unresolved` round가 된다. 기준이 늘 attempt base(충돌 round에서는 새 통합 head)이므로 돌려보낸 표식 commit을 다시 내거나 엔진이 재시작해도 같은 표식이 다시 잡힌다. 표식은 main에 착륙하지 않는다. `dropConflictMarkers`(abort 뒤 정리)만 `from`을 그 worktree HEAD로 줘 staged 변경만 본다. `StageFiles`는 `engine.Git` interface(`core/engine/git_contract.go`)의 일부라 가짜 Git(`core/engine/fake_git_test.go`)과 `cmd/theora/engine_host_slots_contract_test.go`의 `hostFinishGit`도 이 메서드를 구현한다.

표식 round의 상태는 HEAD가 엔진이 둔 자리에 있다고 가정하지 않는다(`core/engine/conflict.go`).
- `openConflict`는 앞 후보가 없으면 `PreviousCandidate`를 비워 둔다. 검사를 통과하지 않은 구현자 HEAD를 앞 후보 자리에 적지 않는다.
- `continueConflictRound`는 `a.candidate`를 비우지 않고 `PreviousCandidate`로 둔다. 충돌 round의 run 행에도 앞 후보가 적힌다.
- `moveConflictTree`는 표식 round(`conflict_unresolved`)를 엔진 병합 복구와 따로 본다. 병합이 열려 있거나 HEAD가 `next.Base`를 포함하면 그대로 두고, 아니면 `next.Base`를 병합하되 깨끗해도 `a.capturedHead`를 두지 않는다. 표식 round의 후보는 늘 일반 capture(표식 검사 포함)로만 정해진다. HEAD가 `PreviousCandidate`와 다를 때의 `adoptConflictCommit`(`core/engine/conflict_entry.go`, base와 앞 후보를 둘 다 포함해야 엔진이 끝낸 병합을 capture 없이 받음)과 병합 뒤 `a.capturedHead`는 충돌 round(`conflict`)에만 쓴다.
- 충돌 round는 횟수로 세지 않는다. 표식이 남은 채 submit한 round(`conflict_unresolved`)가 사이에 capture 성공 없이 두 번 연속이고 남은 표식 파일이 겹칠 때만 attempt가 `merge_conflict`로 끝난다(`conflictLoop`, `core/engine/attempt_loop.go`). 통합 head가 움직여 새로 생긴 충돌은 되풀이가 아니다 → [[맴돌기-판정#충돌]].

테스트는 `core/engine/contract_capture_head_test.go`(전부 commit·일부 commit·reset 뒤 다시 씀·무변경·재시작·고아 HEAD·1라운드 commit)와 `core/engine/contract_conflict_test.go`가 가짜 Git 구현자 응답 안에서 worktree를 직접 움직여 확인한다. 실제 Git 쪽은 `core/gitops/contract_merge_transfer_test.go`의 `StageFiles` 기준 commit 검사다. 이 위키 작성 때 테스트를 실행해 보지는 않았다.

## 왜 이렇게 나뉘나

- 리뷰 PASS와 gate 성공(또는 정의 부재)이 모두 있어야 병합한다. gate 실패나 blocking finding을 남긴 채 통합하지 않는다.
- 병합만 프로젝트 단위로 직렬이고 나머지는 병렬이다. `lockAttemptMerge`는 `mergeMu`를 잡고 있다가 바이너리 교체가 대기 중이면 놓는다(`holdAttempt`).
- push 의도를 push 전에 노트로 남기므로 재시작 뒤 `finishPublished`가 `merge_validated` commit이 이미 head의 조상인지로 게시 여부를 확정한다(`merge_confirm` 진입, `resumeStages`/`confirmPublication`). 게시 확인에 실패하면 done 대신 `interrupted`로 둔다(`PublicationUnknown`).
- 충돌과 병합 tree gate 실패는 `mergeResult.Continue`로 같은 Task의 round(충돌 해소 round, 병합 gate 수정 round)로 돌아간다. `merged_gate_failed`도 횟수가 아니라 앞 round의 실패 항목과 겹칠 때만 소진 실패로 넘긴다(`finishMergedGate`, `core/engine/merge_gate.go`). 충돌 전용 역할이나 자동 rebase는 두지 않는다.
- 사용자 checkout의 전진은 부가 기능이다. `advanceLocal`은 fetch 없이 추적 head로 ff-only 전진을 시도하며 실패해도 게시 판단에 쓰지 않는다.

## 재시작과 복구

- 재시작하면 열린 run은 `interrupted`로 닫는다(`core/engine/reset.go`의 `resetRunningTasks` 계열). 어느 단계로 다시 들어가는지는 `resumeEntry`·`resumeStageEntry`(`core/engine/restart.go`)가 저장된 run 행만 읽고 정한다. 순서는 되풀이로 끝난 기록(`loop`) → 수정 round 끝(`fixRoundEnd`) → merge → 답 대기 재개 → `resumeImplementEntry` → 나머지다.
  - `resumeImplementEntry`: 마지막 root가 implement이고 succeeded·interrupted이며 저장된 submit이 있으면 round와 무관하게 `capture`다(재빌드 교체가 제출까지 끝난 implement를 보류한 경우, `holdFinishedImplement`). 그 밖에 `sameAsInterrupted`(interrupted, `provider_unavailable`, `provider_rejected`)이면 round와 무관하게 `implement`다. 이 두 갈래에 해당하지 않으면 round 1이고 capture가 아직 없을 때만 implement, 나머지는 capture부터 다시 한다(capture → review → gate).
  - 되살린 implement는 `restoreRoundFeedback`이 그 round의 지적·gate 출력과 충돌 이어가기 상태(`conflictTree`)를 복원한다.
- **진행 중인 병합.** conflict round의 implement·capture가 `MERGE_HEAD`를 연 채 끊기면 `resumeTree`가 `MERGE_HEAD == a.base`일 때만 병합을 그대로 둔다. `a.base`는 그 conflict round의 `Next.Base`이므로 해소 편집이 이어진다. capture entry면 `restoreCaptureConflict`가 앞 round run에서 `conflictTree`를 채워(`next.Base == a.base`일 때만) capture가 남은 병합을 commit하게 한다. 병합을 abort하면 capture가 `head_without_base`로 `empty_candidate`를 내 attempt를 하나 쓰기 때문이다. capture 자신의 sync 병합은 `MERGE_HEAD`가 새 통합 head라 값이 달라 abort한다. 값이 맞지 않는 병합은 salvage 뒤 abort하고(`abortResumedMerge`), 마지막 root가 implement일 때만 그 run에 `merge_aborted` note를 적으며 implement entry는 capture로 바꾸지 않고 implement로 둔다(round 1에는 제출이 없어 capture가 성립하지 않는다). 그러면 다음 판정이 새 대화로 연다.
- job의 첫 implement는 같은 준비 구간 안에서 직전 종료 방식과 worktree 진전을 판정해 저장된 events에서 대화를 이어 가거나 새 대화(같은 모델 1회 → 다음 모델)로 연다. 새 대화로 정하면 앞 대화에 전달된 Task 입력을 대기열로 되돌린다 → [[다음-attempt-모델-선택#같은 attempt 안 중단 재개 (run-turn)]], [[Task-입력-표시]].
- `resume`(`core/engine/restart.go`)은 저장된 run에서 앞 리뷰 지적과 구현자 처리(리뷰 계보)를 복원해 재시작 뒤 리뷰도 앞 지적을 받는다. 마지막 root run이 되풀이로 끝난 기록(`attempt_end`)이면 판정을 다시 하지 않고 재시도·분할 선택으로 간다 → [[맴돌기-판정]].
- 분할로 pending이 된 Task는 선행이 끝난 뒤 죽은 worktree를 이어 쓰지 않고 prepare부터 다시 한다. 이 새 실행 구간은 앞 구간의 재시도 모델과 "이미 재시도함" 판정을 물려받지 않고 그때 설정 사슬의 첫 모델로 시작한다 → [[다음-attempt-모델-선택]]. 이때 원 Task 사양 끝에는 분할 통합 의무가 한 층만 있다 → [[분할-통합-의무]].
- worktree 대조가 실패하면 salvage patch(`gitops.Salvage`)를 남기고 새 worktree로 시작한다. 다음 attempt는 이 patch의 원문이 아니라 경로와 파일 목록만 packet으로 받는다 → [[이전-attempt-인계]].

## 실패와 그 뒤

단계가 오류로 끝나면 `fail()`이 `graph.Failure`로 분류하고(`core/engine/attempt.go`), 소모하는 실패는 `returnAttempt`가 재시도 또는 분할을 정한다([[Task-생명주기]]). provider 장애·사용자 stop 같은 소모하지 않는 실패는 attempt를 쓰지 않고 `ready`/`paused`로 돌아간다([[Provider와-계정]]). gate·checks 진행 중 사람이 stop하면 그 단계 run이 `stopped_check`로 닫히고 다시 start하면 멈춘 자리가 구현자 입력에 들어 수정 round로 간다 → [[Gate와-검사#사람이 멈춘 검사]].

## Goal review

Task가 2개 이상인 Goal에는 등록 때 Goal 검토 Task(`Task.GoalReview`, 일반 `T-<m>` 번호)가 붙는다. `checkGoalReviews`(`core/engine/goal_review.go`)는 이 Task를 일반 attempt 슬롯이 아닌 슬롯 밖 `goalReview` run으로 먼저 돌려 Task별 병합 범위(`goalReviewMerge`)와 현재 main을 검토한다. PASS면 곧바로 done(`ReviewPassed` 이벤트), 지적이면 그 Task가 일반 attempt(round 1 `# Findings`)로 고친다. packet은 검토 Task의 allowed가 있으면 `Allowed paths:` 줄로 싣고, 검토 범위는 그 줄과 Task 색인이 가리키는 게시 파일의 `# Changed files`다(`goalReviewPacket`, [[검토-범위와-minor-지적]]). Goal 검토자도 `browser serve`로 명령 serve를 쓸 수 있고, 쓴 run 뒤에는 release worktree가 검토한 head와 같은지 `TreeChanges`로만 확인한다(release tree는 끝나면 지워지므로 되돌리지 않는다). 다르면 `tool_denied` 실패 run의 결과에 `tree_changed`가 남는다 → [[브라우저-도구#검토 run 뒤 worktree 검사]].

packet은 Task 수에 비례해 자라지 않는 색인이다: Task마다 한 줄(id·병합 범위 `from..to`·제목·바뀐 파일 수·결정 파일 경로)만 싣고 사양 원문·파일 목록·결정 전문·검토자 이력은 싣지 않는다. 검토자는 `diff` 도구와 `read_file`로 읽는다. 만든 첫 요청이 사슬에서 가장 작은 창의 압축 low-water에 들지 않으면 모델을 부르지 않고 `context_overflow`로 끝낸다(수정 Task의 구현·리뷰 첫 요청도 같다). goal_review run이 같은 원인(실패 종류·설계 hash·head·실행 선택 세대)으로 연속 실패하면 `checkGoalReview`가 다시 열지 않고 받은편지함에 알린다. 사용자 start가 풀어 준다 → [[Goal-review-입력과-재시작]].

## 병합 뒤 후속

Task가 done이 되어 Goal의 마지막 Task면 `requestCheck`(`core/engine/check.go`)가 `RequestWiki`를 기록한다 → [[위키-파이프라인]]. 같은 곳에서 착륙 확인(checker) 요청도 정한다 → [[교훈-판정기-회고]]. 병합이 성공하면 교훈 쌍을 기록하고 `curate` 단계(`retro` 역할)를 깨운다(`recordLessons`, `lessonsDue`).
