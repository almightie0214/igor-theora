---
description: 재시작으로 열린 attempt의 Task worktree를 resumeTree가 한 번 판정하는 규칙(그대로·merge 중단 정리·salvage 뒤 교체), gitops.TaskState와 Registration이 읽는 것, 지워진 Git 의도 저널
---

# Task worktree 확인과 지워진 Git 의도 저널

구현 명령이 자유로워지면서([[implementer-commands]]) 모델이나 스크립트가 자기 Task worktree에서 직접 commit하거나 HEAD를 옮길 수 있다. 예전에는 엔진이 기대 Git 상태를 run note로 기록하고(`task_git_state`·`task_git_submit`·`task_git_capture`·`task_git_changed`) 모든 단계 앞뒤로 대조하며, 중단된 abort·이동·동기화를 note로 재생하는 **Git 의도 저널**이 있었다. Goal `cleanup-engine-restart`(설계 문서 `docs/design/cleanup-engine-restart.md`는 저장소에서 지워졌다)가 이것을 걷어 냈다. 이유는 재시작을 "열린 attempt는 capture부터 다시"로 단순화하면 재생할 중간 상태가 없어지기 때문이다. 정본은 `docs/core/DESIGN.md` §4.2·§9다.

지금 코드에 없는 것(`core` 아래 검색에서 찾지 못했다): `task_git_*` note와 `verifyTaskGit`·`recordCaptureIntent`·`restartTaskGit`류, 이전 attempt worktree를 이동·rename·merge로 물려받는 `adoptTree`와 `changedTaskAttempts`, capture 동기화·head 동기화의 의도 note 재생(`captureSyncNote`·`taskHeadIntent`), source abort 재생(`task_git_abort`·`sourceAbortState`), `attemptState`의 `gitExpected`. 옛 DB에 이 note가 남아 있어도 읽는 코드가 없다(호환 코드를 두지 않는 규칙). 따라서 구현 명령이 HEAD·브랜치를 바꾼 것을 capture 앞에서 기대값과 비교해 `internal_error`로 막는 검증도 이 코드에는 없다. `Git.Capture`가 worktree를 add·commit하고 캡처 결과가 후보가 된다(`core/engine/stages.go`의 `captureCandidate`). 이 변화가 구현 명령의 직접 commit을 어떻게 다루는지는 `core/gitops`의 capture 구현까지 따라가 확인하지 못했다.

## 읽기: `core/gitops`

- `Repo.TaskState(ctx, path, branch)`: 브랜치가 `theora/`로 시작해야 하고 `ownedTree`로 소유(등록·toplevel·`.owner`)를 확인한 뒤 `readTaskState`를 부른다. `TaskState{Head, Operations}`를 돌려준다.
- `readTaskState`는 `WorktreeHead`와 `MERGE_HEAD`·`BISECT_LOG`·`BISECT_START`·`CHERRY_PICK_HEAD`·`rebase-apply`·`rebase-merge`·`sequencer`의 존재를 `이름=값` 문자열 목록으로 모은다. `MERGE_HEAD`는 파일 내용(대상 commit), 나머지는 내용을 해시한 값이다. `sequencer`를 목록에 둔 이유는 여러 `--no-commit` cherry-pick이 `CHERRY_PICK_HEAD` 없이 sequencer 상태를 남길 수 있어서다 ([[review-lessons]]).
- `Repo.Registration(ctx, path)`: Git이 등록한 브랜치와 `<path>.owner` 파일 내용을 **값으로** 돌려준다. 둘이 어긋나도 오류가 아니라 값이고, 읽기 자체가 실패해야 오류다. 소유 확인(`ownedTree`)이 대조 실패를 오류로 돌려주는 것과 달라서, 호출자가 "읽지 못함"과 "맞지 않음"을 나눌 수 있다.
- `Repo.TaskMoveState`는 `Git` 인터페이스(`core/engine/git_contract.go`)에 선언돼 있지만 읽은 범위에서 엔진 production의 호출은 찾지 못했다.

## 재개 때의 판정: `resumeTree`

`resumeEntry`가 `capture`·`implement` entry를 고르면 job의 첫 동작으로 `resumeStages`(`core/engine/attempt.go`)가 `resumeTree`(`core/engine/restart.go`)를 한 번 부른다(`merge_confirm`은 push 확인을 먼저 한다). git 호출은 열린 attempt 시작당 한 번이고 admission 경로에서 git·fetch는 하지 않는다 (DESIGN §16). 판정 순서는 다음과 같다.

1. **capture entry인데 제출이 없으면** 기록된 단계를 이을 수 없으므로 교체한다(`capture submission missing`).
2. **소유 대조.** `resumedTreeMismatch`가 `Registration`으로 등록 브랜치와 `.owner` 내용을 기록된 `a.branch`와 값으로 비교한다. 어긋나면(디렉터리 없음 포함) 교체한다. `Registration`의 **읽기 실패**만 오류로 남아 job이 끝나고 다음 시작에서 다시 묻는다. 대조를 `TaskState` 호출 뒤에 두면 `TaskState`가 돌려주는 대조 실패까지 "읽지 못함"으로 흘러 일시 오류가 worktree 교체로 처리되었다는 리뷰 교훈이 이 순서를 만들었다.
3. **`TaskState`.** 이 시점에는 소유가 맞으므로 오류는 읽기 실패로 확정되어 그대로 반환된다. 진행 중 작업이 없으면 그대로 entry를 실행한다.
4. **진행 중 작업이 `MERGE_HEAD` 하나뿐**(capture 동기화·충돌 round 중 죽음)이면 salvage patch를 남기고 `AbortMerge`한 뒤 `a.entry = "capture"`로 마지막 root run의 base·candidate에서 capture를 다시 한다.
5. **그 밖의 진행 중 작업**은 교체한다.

교체(`replaceResumedTree`)는 경고 로그 `restart tree replaced`를 남기고, salvage patch를 남긴 뒤 `removeTaskTree`(소유 경로만, `<path>.owner`가 없으면 아무것도 지우지 않는다)로 worktree를 지우고 `true`를 돌려준다. `resumeStages`는 `prepareFromScratch`로 attemptState를 비우고 같은 attempt를 prepare부터 새 worktree로 다시 시작한다. 사용자 변경을 `reset`·`clean`하지 않는 규칙은 그대로이고, 소유 worktree만 지우되 지우기 전에 patch로 남긴다.

## salvage

`salvage`(`core/engine/reset.go`)는 `Git.Salvage(worktree, base, path)`로 변경을 patch로 남긴다. 파일 이름은 `.theora/salvage/<worktree>-r<마지막 root run id>.patch`다. 같은 attempt에서 대조 실패 salvage를 뒤의 실패 salvage가 덮어쓰지 않게 하려는 것이다. 재개 salvage(`salvageResumed`)는 경로를 경고 로그와 그 run의 `salvage_patch` note로 남기고, `fail`의 salvage 경로는 run 결과 필드 `salvage_patch`로 남긴다. 다음 attempt의 packet은 이 patch를 `Previous attempt` 자료로 읽는다(`readHistoryRun`, 200KiB 상한) — 구현자 계약상 힌트다 ([[fresh-attempt]]).

## 남은 진행 중 경로

capture 동기화와 충돌 round는 진행 중 경로로 남았다. `finishCaptureSync`(`core/engine/capture_sync.go`)는 `repo.WorktreeHead`로 HEAD를 보고, 이미 병합 commit이면 부모가 `[candidate, to]`이고 tree가 깨끗한지 확인해 채택(`acceptSyncedCapture`)한다. 아니면 `mergeCaptureHead`가 병합하거나 충돌 round를 연다. `inspectHead`(`core/engine/head_sync.go`)는 편집·진행 중 병합이 있는 tree를 건드리지 않고, 깨끗한 tree에서 충돌하면 abort만 한다. 충돌 abort는 `abortConflict`(`conflict.go`)가 `afterAbort`를 결과에 남긴다.

관련: [[task-lifecycle]], [[git-and-publishing]], [[implementer-commands]]. 이 위키 작업은 `TestRestart`·`TestResumeEntry`·gitops 계약 테스트를 실행하지 않았다.
