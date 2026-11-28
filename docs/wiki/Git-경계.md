---
description: core/gitops가 Git 실행·worktree·병합·push·로컬 origin·위키 commit을 한 경계로 가두는 방식과 그 이유
---

# Git 경계

`git` 실행은 `core/gitops`에서만 한다. `core/policy`의 테스트가 `core/gitops` 밖에서 `exec.Command("git", ...)`를 부르는 production 코드를 막는다([[패키지-지도]]). 엔진은 `core/engine`에 정의한 `Git` interface로 이 패키지를 쓰고(`RepoGit` 어댑터가 실제 구현), 엔진 테스트는 가짜 Git을 쓴다.

## 호출의 성격

- `Repo`(`core/gitops/repo.go`)는 물리 경로·통합 브랜치·실행 파일 경로를 가지며 `Open`이 Git 버전(2.36 이상)과 프로젝트 root 조건을 검사한다. 호출은 하나의 진입점 `run`을 거친다. 환경에서 부모의 `GIT_*`를 걸러 내고 `GIT_TERMINAL_PROMPT=0`을 주며, Git 오류는 stderr 원문 대신 원인 이름만 담는다(`gitCommandError` — 필터가 비밀을 찍을 수 있어서다).
- 공유 `refs.lock`(`repoLock`)으로 읽기는 함께, 쓰기는 혼자 실행한다. 원자적 흐름은 엔진의 merge mutex가 맡는다([[Attempt-단계와-병합]]).
- 소유 worktree만 지운다. 사용자 변경을 reset·clean·force push로 지우지 않는다. 게시는 non-force push 하나뿐이다(`PushCommit`: `<commit>:refs/heads/<branch>`, `-`·`+`로 시작하는 브랜치 거부).

## worktree

Task worktree는 항상 `<project>/.theora/worktrees/` 바로 아래 자식이어야 한다(`treeAreaPath`가 다른 위치·링크·경로 길이 초과를 거부). 이름 규칙은 `G-<n>--T-<m>--a<k>`이고(브랜치 `theora/G-<n>/T-<m>/a<k>`는 `validTaskBranch`가 번호 형식을 강제한다. 비교 후보 ref는 `CompareRef`가 `G-<n>`·`T-<m>`만 받아 `refs/theora-compare/G-<n>/T-<m>`을 만든다 → [[번호-정본-식별자]]). 보조 역할은 이름 고정 worktree(`wiki`, `build`, `check`, `grade`, `retro`)를 쓴다. `AddWorktree`, `RemoveWorktree`, `Registration`(소유자 확인), `CheckoutDetached`, `PrepareIntegration`(통합용 worktree) 등이 있다.

run 임시 detached worktree는 프로젝트의 임시 폴더 아래 `run-<id>-gate-base`(base 검사)와 `run-<id>-cli`(구독 CLI 대상이 있는 읽기 전용 역할의 바이너리 작업 위치) 두 이름만 허용된다(`core/gitops/detached.go`의 `detachedPath`). `-cli` worktree의 판은 후보·base·HEAD commit 또는 `SnapshotCommit`(`core/gitops/submit_tree.go`: tree와 parent로 ref·index 없이 `commit-tree`한 객체)이다 → [[CLI-대상의-루프와-작업-폴더#읽기 전용 역할의 작업 폴더]].

### 일회용 ref 이전

`MigrateNumericRefs`(`core/gitops/migrate_refs.go`)는 일회용 변환 도구가 부르는 이전 전용 진입점이다. 상위 매핑 함수를 받아 체크아웃된 Task worktree(브랜치 이름·경로·`.owner`), 로컬 `theora/*` Task 브랜치, `refs/theora-compare/*` ref를 번호 이름으로 옮기고 지정한 run의 미게시 `refs/theora-wiki/<run>`을 해제한다. 대상 이름이 이미 있으면 아무것도 바꾸지 않고 거절하며, 중간에 실패하면 적용한 변경을 역순으로 되돌린다(`RefMigration.Rollback`). 엔진 실행 경로는 이 함수를 쓰지 않는다 → [[번호-정본-식별자#v3→v4 일회성 변환 도구]].

## 후보와 병합

- `Capture`(`changes.go`)가 `add -A`와 고정 신원으로 candidate commit을 만든다. 변경이 없으면 `ErrNothingToCommit`. 엔진은 이 오류를 받으면 worktree HEAD를 후보로 보고 base 포함·무변경 여부를 따로 판정한다([[Attempt-단계와-병합#capture 후보 판정]]). `StageFiles(worktree, from)`(`merge_head.go`)는 `add -A` 뒤 `from` 이후 바뀐 파일(commit된 것 포함, 삭제 제외)을 돌려주며 충돌 표식 검사의 입력이다. `from`은 commit id 검사를 거친다. `Salvage`는 worktree를 잃을 때 patch를 남긴다. `Diff`·`DiffStat`·`ChangedFiles`는 reviewer packet과 touches 검사의 입력이다.
- `TreeChanges`·`RestoreTree`(`restore_tree.go`)는 검토자가 명령 serve를 쓴 뒤의 worktree 검사용이다. `TreeChanges`는 엔진 worktree의 내용·index·HEAD를 검토 대상 commit과 읽기 전용으로 비교해 바뀐 경로를 돌려주고, `RestoreTree`는 소유 Task worktree만 그 commit으로 되돌린다(branch는 `update-ref`, 새 파일은 `os.Root.Remove`, 나머지는 `restore --source --staged --worktree`; `reset`·`clean`·`--force`는 쓰지 않는다). 호출 흐름은 [[브라우저-도구#검토 run 뒤 worktree 검사]].
- `Merge`(`integration.go`)는 통합 worktree에서 head와 후보를 합치고 충돌이면 `ErrMergeConflict`(충돌 파일 목록 포함)를 돌려준다. 충돌 해소는 같은 Task의 round에서 구현자가 한다 — 충돌 전용 역할이나 자동 rebase는 없다.
- `AdvanceBranch`는 사용자 checkout의 로컬 브랜치를 ff-only로 전진시키는 최선 노력이고, 브랜치가 체크아웃돼 있지 않으면 `ErrBranchNotCheckedOut`으로 구분한다.
- `IsAncestor`, `CommitsBetween`, `BuildChanged`는 head가 바뀐 때에만 부르는 판정(재빌드·위키·main 전진)의 재료다.

## 작업트리 파일 목록

`WorktreeFiles(ctx, root)`(`core/gitops/tree.go`)는 프로젝트 파일이 무엇인가에 답하는 한 곳이다. root가 Git 작업트리인지 `rev-parse --is-inside-work-tree`로 확인하고(아니면 오류) `ls-files -z --cached --others --exclude-standard`를 돌려, 정렬·중복 제거한 root 상대 slash 경로를 돌려준다. 작업트리에서 지워진 추적 파일, 디렉터리나 symlink로 바뀐 경로 아래의 항목, 미추적 임베디드 저장소 디렉터리 항목은 뺀다(`worktreeFileExists`). capture가 후보 commit에 넣는 규칙과 같아 검사 대상과 실제 commit되는 파일이 일치한다.

- 소비자는 두 곳이다. 구조 검사기(`cmd/structurecheck`, [[Gate와-검사#구조 검사기]])와 중복 함수 측정(`cmd/theora/theora_rules.go`의 `measureDuplicates` → `policy.Duplicates`). 후자는 `theora retro metrics`와 엔진 회고(`MeasureDuplicates` 의존)가 대상 프로젝트 작업트리에 쓴다. `Duplicates`는 받은 목록에서 `_test.go`와 `vendor`·`testdata` 경로를 뺀 Go 소스만 읽는다. 옛 `node_modules`·점 디렉터리 건너뛰기는 없다.
- git 실행은 `core/gitops` 밖에서 못 하므로 목록을 받는 일이 여기 있다. 목록은 완전해야 해서 `Repo.run`의 제한 캡처(512 KiB) 대신 `executeGit`(`core/gitops/repo.go`)의 명시적 stdout 수신기로 전체를 받는다. 실행이나 수신이 실패하면 부분 목록을 돌려주지 않는다. stderr 한도·오류 원문 비공개는 그대로이고 `BaseTreeFiles` 등 다른 호출의 캡처 한도는 바꾸지 않았다(`TestTreeReads/WorktreeFiles/large_list`가 512 KiB 넘는 목록을 확인).
- 결과가 캐시되는 Go 테스트는 이 목록으로 자기 입력을 고르지 않는다. Go 테스트 캐시는 인덱스·`.gitignore`·저장소의 info/exclude 파일·전역 제외 파일을 입력으로 보지 못해, 제외 규칙만 바뀌어도 옛 성공을 다시 쓸 수 있기 때문이다. 그래서 목록은 `go run`, `theora retro metrics`, 엔진 회고처럼 캐시되지 않는 실행의 입력이다(함수 주석에 적혀 있다).
- 테스트 fixture 주의: 새 임시 저장소는 사용자 전역 제외 규칙(`XDG_CONFIG_HOME/git/ignore`)을 상속해 미추적 파일이 사라질 수 있다. 목록을 기대하는 fixture(`core/gitops/smoke_fixture_test.go`의 기준 저장소, `cmd/theora/retro_contract_test.go`)는 저장소 로컬 `core.excludesFile`을 빈 파일에 연결해 제외 입력을 스스로 정한다. 운영 코드가 환경을 차단하지는 않는다. 실제 CLI를 도는 테스트는 fixture를 git 작업트리로 만들되 `os/exec`를 직접 쓰지 않고 `core/gitops`의 기존 경로를 쓴다.

## 기준 스냅샷 추출

`cmd/e2eselect`([[e2e-화면-선택]])가 병합 base의 관계도를 만들 때 쓰는 읽기 전용 호출 셋이 `core/gitops/tree.go`에 있다. worktree 등록과 Git 설정 잠금 경합을 피하려고 `AddWorktree`를 쓰지 않는다.

- `OpenWorktree(ctx, worktreeDir, branch)`: 주 checkout이든 링크드 worktree든 `rev-parse --is-inside-work-tree --git-common-dir`로 주 checkout 루트를 찾아 `Repo`와 그 루트를 돌려준다. 공통 디렉터리가 `.git` 폴더가 아니면 거부한다. `core/policy`의 엔진 테스트 검사(`checkEngineGit`)가 막는 실제 Git 진입점 목록에 이 이름도 있다([[패키지-지도#기계가 지키는 것]]).
- `(*Repo).MergeBase(ctx, worktreeDir)`: `<branch>@{upstream}`과 `HEAD`의 `merge-base`를 먼저 보고 upstream이 없으면 `refs/heads/<branch>`로 되돌아간다.
- `(*Repo).ExtractTree(ctx, commit, destDir)`: `git archive --format=tar <commit>` 스트림을 `os.OpenRoot(destDir)` 아래 일반 파일·디렉터리로만 푼다. 루트 밖으로 나가는 항목은 오류이고 symlink 등 다른 종류는 만들지 않는다. `archive`는 `git_class.go`의 `archiveClass`에서 읽기(`gitRead`)이며 `--remote`는 네트워크, `-o`·`--output`·`--exec`와 모르는 옵션은 쓰기로 분류된다. `archive`와 `AddWorktree`는 같은 `executeGit` 경계에서 `core.autocrlf`·`.gitattributes`를 같게 적용해 줄바꿈이 같은 바이트가 되며 `core/gitops/extract_tree_test.go`가 둘을 비교한다.

## upstream

통합 브랜치 `project.branch`의 upstream이 착륙 지점이다. 원격 설정이 없으면 `AttachLocalOrigin`(`local_origin.go`)이 `<프로젝트>/.theora/origin.git` bare 저장소와 `theora-local` 원격을 만들고 첫 head를 push·fetch로 확인한 뒤 `branch.<b>.remote`를 마지막에 써서 중단 후 재시도가 가능하게 한다. 불완전한 사용자 upstream은 자동으로 덮어쓰지 않는다. 엔진은 `Upstream`/`RemoteHead`로 remote-tracking head를 읽고 `Fetch`로 갱신한다.

## issue 사본

`GitHub`(`hosting.go`)는 `gh`로 issue를 만들고 고치고 댓글을 달고 닫는다. 인증은 `gh`가 맡고, upstream이 GitHub이며 `gh`가 인증됐을 때만 쓴다. Goal 카드가 정본이고 issue는 사본이라 Goal 종료와 사본 완료는 별개다. 한 Goal의 실패가 다른 Goal 전송을 막지 않고 1분 뒤 다시 시도한다(`core/engine/goal_issue.go`).

## 위키 commit

`WikiWorktree`·`CommitWiki`·`CherryPickWiki`·`WikiHistory`·`ReleaseWiki`(`core/gitops/wiki.go`)가 위키 게시를 맡는다. 자세한 흐름은 [[위키-파이프라인]]에 있다.
