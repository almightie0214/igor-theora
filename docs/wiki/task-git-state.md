---
description: 구현 명령이 자기 Task worktree의 HEAD·브랜치·진행 중 Git 작업을 바꾸면 capture를 막는 엔진의 검증, 기록 note, 재진입·이어받기 규칙과 이상 tree 보존을 설명한다
---

# Task Git 상태 검증

구현 명령이 자유로워지면서([[implementer-commands]]) 모델이나 스크립트가 자기 Task worktree에서 직접 commit하거나 HEAD를 옮길 수 있게 됐다. 엔진은 그것을 되돌리지 않는다. 대신 엔진이 기록한 기대 상태에서 벗어나면 그 tree를 후보로 만들지 않고 attempt를 실패시킨다. 설계는 `docs/design/free-commands.md` §3, 정본은 `docs/core/design/04-execution.md`(§4.3·§4.7·§4.8)와 `09-git.md`(§9.3)다.

## 왜 공유 ref 스냅샷이 아닌가

공유 heads/tags/remotes를 찍어 두었다가 비교·원복하는 방식은 다른 Task나 사용자의 정상 동시 변경을 구현자의 잘못으로 귀속시킨다. 정상 스크립트의 원격 쓰기를 감지·원복하겠다는 약속도 하지 못한다. 그래서 지키는 대상은 **자기 Task worktree**의 소유 경로·owner·실제 checkout·등록 브랜치, HEAD commit, 진행 중 Git 작업 상태뿐이다. 변경 파일·실제 index·공유 ref는 자동으로 되돌리지 않는다.

## 읽기: `core/gitops/task_state.go`

- `Repo.TaskState(ctx, path, branch)`: 브랜치가 `theora/`로 시작해야 하고 `ownedTree`로 소유를 확인한 뒤 `readTaskState`를 부른다. `TaskState{Head, Operations}`를 돌려준다.
- `Repo.TaskMoveState`: 엔진이 worktree 이동 중인 경우를 위해 등록 브랜치와 toplevel이 맞는지만 보고 같은 `readTaskState`를 쓴다.
- `readTaskState`는 `WorktreeHead`와 `MERGE_HEAD`·`BISECT_LOG`·`BISECT_START`·`CHERRY_PICK_HEAD`·`rebase-apply`·`rebase-merge`·`sequencer`의 존재를 `이름=값` 문자열 목록으로 모은다. `MERGE_HEAD`는 파일 내용(대상 commit)이고, 나머지는 디렉터리/파일 내용을 해시한 값이다(`taskOperation`). 비정규 파일이 있으면 오류다.
- `sequencer`를 목록에 둔 이유: 여러 `--no-commit` cherry-pick이 `CHERRY_PICK_HEAD` 없이도 sequencer 상태를 남길 수 있어 `CHERRY_PICK_HEAD` 하나로 진행 중 작업을 대표할 수 없었다 ([[review-lessons]]).

## 기록과 검증: `core/engine/task_git.go`

기대 상태는 `taskGitState{Path, Branch, Head, Operations}`이고 run note `task_git_state`로 저장된다. `attemptState.gitExpected`가 메모리 사본이다.

| 시점 | 함수 | 하는 일 |
| --- | --- | --- |
| 구현 시작 전 | `openTaskGit` → `beginTaskGit`·`recordTaskGit` | 기대값을 정하고(`initialTaskGit`: 처음 base, 이전 capture 후보, 엔진의 merged/conflict 이동 기록) 실제와 대조한 뒤 note를 쓴다. 기록이 성공한 다음에야 모델을 부른다. |
| 구현 반환 뒤 | `finishImplement`(`stages.go`) | 취소가 아니면 `verifyTaskGit` |
| 부모 submit, lane 합류 뒤 `SubmitTree` 전 | `submitNotice`(`submit_scope.go`) | `verifyTaskGit` 뒤 `task_git_submit` note에 제출 tree를 기록. lane은 부모와 같은 worktree라 이 검증이 최종 경계다. |
| capture의 add 전 | `captureCandidate`(`stages.go`) | `verifyTaskGit` → 충돌 표식 검사 → `recordCaptureIntent`(`task_git_capture`: 기대 상태 + 제출 tree) → `Git.Capture` |

`verifyTaskGit`은 조회 실패도 정상으로 취급하지 않고 `markTaskGit`으로 `task_git_changed` note(경로·브랜치·attempt·expected/actual·원인)를 남긴 뒤 `a.gitChanged`를 세운다. 이 오류는 `internal_error` attempt 실패 체계로 흐른다. 현재의 source-bound 실패 판단은 [[fresh-attempt]]에 있다. 취소(`ctx.Err()`)는 변경으로 표시하지 않는다.

정상 변경은 기대값을 함께 갱신한다. 정상 충돌 해소의 `MERGE_HEAD`는 허용되고, capture 성공 뒤에는 `Head: a.candidate`로 갱신하며(`captureCandidate`의 defer), 엔진의 head 동기화·충돌 이동은 자기 note와 함께 기대값을 옮긴다. **모델이 남긴 commit을 엔진 동기화로 채택하지 않는다.**

## 재진입과 중단

- `restartTaskGit`(`restart.go`가 호출): 저장된 기대값을 확인한다. 마지막 단계가 capture면 `checkCaptureAbortRestart`, implement면 `checkPriorTaskGit`으로 앞선 note를 이어 쓰고 저장된 제출 tree를 복원한다. 디스크의 바뀐 HEAD를 새 기준으로 삼지 않는다. 명령 뒤 검증 전에 끊겨도 다음 구현 시작 전에 같은 기대값으로 검사한다.
- `validateCaptureEntry`(capture 재진입, `restart_stages.go`·`capture_sync.go`): 실제 상태가 기대와 같으면 이어가고, 다르면 `task_git_capture` 의도를 읽어 `matchCaptureIntent`가 "부모·tree가 기록과 맞고 작업 상태가 깨끗한" commit만 채택한다. 이미 `task_git_changed`가 있으면 상태가 다시 일치해도 재제출·capture하지 못한다.
- 소모 실패 뒤 이어받기가 이전 attempt의 진행 중 merge를 엔진이 abort하는 경로(`reset.go`의 `cleanAdoptSource` → `capture_sync.go`의 `cleanCaptureAbort`, `findCaptureAbort`, `sourceAbortState`)는 abort 전 상태와 후 상태, `after_abort` note를 의도로 기록하고 그 둘만 인정한다. 중단된 abort를 다시 중단해도 정상 tree를 이상 상태로 오판하지 않으며, 같은 반복 뒤 다른 HEAD·`MERGE_HEAD`는 거부하고 현장을 남긴다.
- 효과가 없는 prepare가 중간에 중단돼도 앞선 abort 의도를 찾는다(`findCaptureAbort`가 `prepareTreeRecorded`로 실제 tree 이동 note가 있는 prepare에서만 탐색을 멈춘다).

## 이어받기와 정리

- `core/engine/inherit.go`·`inherit_move.go`의 이어받기는 `inspectTaskSources`로 이전 attempt의 소유 tree마다 기대 상태를 검증한다. `changedTaskAttempts`가 `task_git_changed`가 있는 attempt 집합을 돌려주고, 그 attempt의 tree는 이어받기·carry commit·자동 삭제(`reset.go`의 `removePriorTrees`)에서 제외한다.
- 이상 tree는 salvage patch 생성(abort, carry commit 포함)도 하지 않고 파일·index·HEAD·다른 ref를 그대로 둔다(정본 §4.7의 결과이며 이 위키가 salvage 쪽 코드를 모두 따라가 확인하지는 않았다). Goal close도 worktree를 지우지 않는다. 사람이 현장을 보고 정리한다.
- 소유나 상태를 판단하지 못하는 이동은 두 attempt를 이상 tree로 표시하고 실패한다.

## 의존과 주의

- 상태 해석은 engine 소유, 읽기만 gitops 소유다. `Git` 인터페이스(`core/engine/git_contract.go`)에 `TaskState`·`TaskMoveState`·`TaskCommitTree` 등이 더해졌고 테스트용 가짜(`fake_git_test.go`)가 이를 구현한다.
- 같은 상태 규칙을 공유하는 곳이 많다(prepare 이동, head 동기화 `head_sync.go`, capture 동기화, 이어받기). 새 Git 상태 신호나 note를 도입하면 `prepareTreeRecorded`의 목록과 `taskGitNotes`의 선택 규칙도 함께 본다.
- 이 위키는 테스트(`TestTaskGitState`, `TestOwnedWorktree`, `TestAttemptInheritance` 등)를 직접 실행하지 않았다. 교훈 자료의 수정 후 검사 결과는 [[review-lessons]]에 자료의 서술로만 적는다.

관련: [[task-lifecycle]], [[git-and-publishing]], [[implementer-commands]].
