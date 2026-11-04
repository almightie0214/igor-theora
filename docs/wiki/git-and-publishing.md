---
description: core/gitops의 Git 실행 보호, 소유 worktree, upstream push 한 길의 게시와 로컬 bare origin 보장, 위키 commit 형식(설계 발행 없음), hosting(gh) 판정을 설명한다
---

# Git 통합과 게시

정본은 `docs/core/design/09-git.md`(§9)다. 구현은 `core/gitops/`이고 엔진 쪽 어댑터는 `core/engine/repo.go`의 `RepoGit`이다. engine은 소비자 정의 `Git` interface만 쓴다 ([[repo-map]]).

## 실행 경계 (보호 설정)

- 모든 Git 실행은 한 진입점(`core/gitops/repo.go`·`command.go`)을 지나며 hooks 비활성, 서명 끔, `gc.auto=0`, fsmonitor 끔을 붙이고 부모의 `GIT_*` 환경을 지운다. 훅·서명·자동 정리가 별도 프로그램이나 메타데이터 writer를 만들지 않게 하기 위해서다. 그래서 운영자는 엔진을 멈춘 동안 `git gc`로 정리한다.
- Git stderr 원문은 로그에 넣지 않고 `lock_held`·`object_missing` 같은 원인 이름으로만 분류한다 (비밀 포함 가능성).
- 분류별 잠금(`git_class.go`): 읽기끼리는 함께, 쓰기는 혼자 실행하고 fetch·push·clone 등 네트워크 명령은 잠금 밖이다. 여러 명령의 원자적 흐름은 상위 잠금(엔진 merge mutex)이 맡는다.
- 실행 파일 탐색은 `gitops.Executable`이 소유한다. PATH에서 먼저 찾고 없으면 `RefreshPath`가 Windows 레지스트리의 시스템·사용자 Path를 다시 읽어 실행 중에 설치된 `git`·`gh`를 찾는다. 실패 오류에는 설치 안내가 들어간다 (`git_path_windows.go`, `git_path_other.go`, [[first-run-and-hosting]]). Git 2.36 이상이 필요하다.

## 소유 worktree와 후보

Task branch는 `theora/<goal>/<task>/a<n>`, 경로는 `<project>/.theora/worktrees/<goal>--<task>--a<n>`이다. 생성 전에 `<path>.owner`를 배타 생성해 소유를 기록하고, 삭제는 소유 기록·Git 등록이 일치할 때만 한다. `worktree remove --force`와 `branch -D`는 Theora 소유 대상에만 쓰며 사용자 변경을 force push·`reset --hard`·`clean`으로 지우지 않는다. 엔진 전용 worktree는 `build`, `integration`, `wiki`, `grade`다. 특정 branch 없이 만드는 detached worktree는 `core/gitops/detached.go`가 이름을 `build`·`release`·`designer`·`designer-<chat>`·`retro`·`check`·`grade`·`wiki`와 임시 `run-<id>-gate-base`로 제한한다(조율자 제거 뒤 `maestro` 이름은 허용 목록에 없다, 남아 있는 옛 worktree는 지우지 않는다, [[roles-and-agent-loop]]). 재시작으로 열린 attempt를 다시 시작할 때만 소유 검사 `ownedTree`·`Registration`·`TaskState`로 worktree를 한 번 판정하고, 맞지 않으면 salvage patch를 남긴 뒤 소유 worktree를 지우고 새로 만든다 ([[task-git-state]]). 구현자의 직접 `git commit`·`push` 등은 run 도구가 미리 거부하고 commit·병합·게시는 엔진만 한다 ([[implementer-commands]]).

## 통합 ref와 게시

main에 들어가는 길은 하나다. Task 병합과 위키 게시는 모두 merge 잠금 아래 fetch → (Task는 필요하면 병합 tree gate) → upstream non-force push다 (`simplify-landing` Goal, `docs/design/simplify-landing.md`). 엔진은 PR을 열지도 기다리지도 않고, 엔진 소유 통합 ref(`refs/theora/<branch>`)로 게시하지도 않는다. 보호된 main처럼 push가 거부되는 저장소 지원은 하지 않기로 했고, 그런 저장소는 `merge_raced`로 끝난다.

- 통합 대상은 `project.branch`의 upstream remote-tracking head다 (`core/engine/goal_branch.go`의 `goalHead`→`RemoteHead`). `mainRemote`는 upstream이 없으면 오류를 돌려주는데, 참가한 프로젝트는 아래 `ensureUpstream` 때문에 늘 upstream을 가진다. `goalHead`는 fetch하지 않고, fetch(`refreshMain`)는 merge 시도·실제 admission 앞(`attemptHead`)에서 한다. 엔진 ref를 읽던 `CasRef`·`RefHead`와 `local_main_diverged` 상태는 없어졌고, `IntegrationHead`(`core/gitops/goal_branch.go`)는 upstream이 없을 때 로컬 branch head를 돌려준다.
- 게시는 `publishMain`이 부르는 `PushCommit(remote, commit, branch)` 하나다. `git push -- <remote> <commit>:refs/heads/<branch>`이며 force가 없고, 입력 검증은 공통 `commitID`(SHA-1·SHA-256 전체 ID)와 branch 검사를 지난다 (`core/gitops/push.go`). 사용자 branch는 CAS로 쓰지 않는다.
- 사용자 checkout의 전진(`AdvanceBranch`)은 best-effort ff-only다. checkout된 브랜치가 expectedOld일 때만 하며 실패해도 done을 취소하지 않고 사용자 변경을 지우지 않는다 (`core/engine/main_merge.go`).
- 비교 결과는 `refs/theora-compare/<goal>/<task>`(`compare_ref.go`)에 보존하며 main에 게시하지 않는다 ([[compare-ab]]).
- 규모 예산 승인이나 별도의 Budget commit 없이 검증된 후보를 병합한다 (`core/engine/merge.go`, [[gate-and-quality-rules]]).

## 엔진 참가의 upstream 보장

`project add`·`project path`(`projectInstall`, `cmd/theora/project.go`)와 엔진 참가(`assembleProjectDeps`, `cmd/theora/run.go`)는 같은 `ensureUpstream`(`cmd/theora/command_git.go`)을 부른다. `Remote`·`Upstream`·`AttachLocalOrigin` 세 메서드의 지역 인터페이스 `upstreamRepository`만 쓰므로 `engine.Git`은 넓어지지 않았고 head 없는 `InspectProject` 저장소에서도 같게 동작한다.

- **`branch.<b>.remote` 키가 있으면** 아무것도 쓰지 않고 `Upstream`의 완전성만 돌려준다. 사용자가 정한 원격 설정은 보정하거나 덮지 않는다. 완전하지 않으면 참가는 고정 오류 `errRunUpstreamIncomplete`로 실패해 상태 행에 남고 다음 갱신이 다시 시도한다. `project add`는 그대로 성공하고 끝에 upstream 설정 안내 한 줄을 낸다.
- **키가 없으면** `Repo.AttachLocalOrigin`(`core/gitops/local_origin.go`)이 `<project>/.theora/origin.git` bare 저장소와 원격 `theora-local`을 만들어 upstream으로 삼는다. 순서는 bare 준비 → 원격 확인 → 첫 head 선택 → `publishFirstHead` → `branch.<b>.merge` → 마지막에 `branch.<b>.remote`다. remote 키가 완료 표식이라 어느 단계에서 끊겨도 다음 호출이 처음부터 다시 해 끝낸다. 첫 head는 옛 로컬 모드의 통합 head였던 `refs/theora/<branch>`가 commit이면 그것이고, 없으면 로컬 branch head다. 둘 다 없는(unborn) 저장소는 false를 돌려주고 add가 첫 commit을 만든 뒤 한 번 더 부른다. 남은 `refs/theora/<branch>`는 지우지 않는다.
- **완료는 추적 ref가 증명한다.** `publishFirstHead`는 push → fetch → `RemoteHead(theora-local, branch)`가 첫 head와 같은지 확인한 뒤에만 merge·remote 키를 쓴다. fetch가 FETCH_HEAD만 갱신하고 추적 ref를 못 만드는 기존 `theora-local`(url만 있거나 다른 branch만 fetch)은 완료로 표시하지 않고 오류로 거부한다. `theora-local`이 다른 주소를 가리켜도 오류이며 원격을 바꾸지 않는다.
- **프로젝트 밖으로 새지 않는다.** `localOriginPath`·`localOriginPart`가 `.theora`와 `origin.git`을 Lstat 종류(링크 아닌 디렉터리)와 `physicalPath` 해석 결과가 프로젝트 안인지로 함께 검사하고, bare 초기화 뒤 한 번 더 해석해 생성 창에 끼어든 링크도 push 전에 거부한다. 그 경계를 add·path·엔진 참가가 모두 지난다.
- **객체 형식을 따른다.** `localOriginBare`는 프로젝트의 `--show-object-format`으로 origin을 만들고 기존 origin의 형식이 다르면 거부한다. SHA-256 저장소도 참가할 수 있다.
- `project add`는 원격 판정과 파일 쓰기보다 먼저 `ensureUpstream`을 불러, add가 만든 commit이 origin의 첫 head 위에서 게시되게 한다. 로컬 head가 추적 head와 다르면(예: 엔진 ref가 앞섬) 쓰기 전에 exit 2이고 사용자가 `git merge --ff-only theora-local/<b>`로 맞춘다. `.theora/`는 add가 `.gitignore`에 넣으므로 origin이 작업 tree에 잡히지 않는다.

## 문서 commit: 위키 하나

| 종류 | 제목·trailer | 만드는 곳 |
| --- | --- | --- |
| 위키 | `Wiki <run id>` + `Wiki-Base:`, `Wiki-Goals:` | `gitops/wiki.go`의 `CommitWiki` |

위키 commit은 gate·독립 리뷰 없이 merge mutex 안에서 `publishMain`으로 직접 게시한다. 처리 완료의 정본은 main에서 닿는 `Wiki` commit의 `Wiki-Goals` 합집합이다 ([[project-wiki]]).

등록된 Goal 설계를 `docs/design/<goal>.md`로 main에 발행하던 경로(`Design <goal-id>` commit·`Design-Hash` trailer·엔진의 `publishGoalDesign`)는 없어졌다. 설계는 등록 카드(DB)가 정본이고 packet은 그 카드를 직접 읽으므로(`core/engine/stages.go`, `goal_review.go`의 `StartGoalReviewRun`) 발행 문서가 없어도 실행 경로가 막히지 않는다. 설계 문서(`docs/design/cleanup-support.md`)는 이 저장소에서 읽지 못해 중단 결정의 사용자 이유는 확인하지 못했고, 위 내용은 코드에서 읽은 결과다. 엔진이 main에 쓰는 문서 commit은 위키 하나다. `engine.Git` 인터페이스(`core/engine/git_contract.go`)에서도 `PrepareGoalDesign` 선언이 빠졌다. 같은 이름의 `Repo.PrepareGoalDesign`(`core/gitops/goal_branch.go`)은 integration worktree를 준비하는 함수로 남아 `CherryPickWiki`(`core/gitops/wiki.go`)가 직접 쓴다. 이전에 발행됐던 `docs/design/*.md`는 지금 저장소에 없고 엔진이 새로 만들지도 않는다(`cleanup-leftovers`). 카드 설계의 바이트 해시(`store.DesignHash`)는 Goal review가 검토 시작 시점의 설계를 고정하는 데 쓴다 (`core/store/goal_design.go`, `goal_review.go`).

## Goal issue 사본 job

Goal 등록·닫기 CLI와 콘솔 등록은 로컬 카드만 쓰고 엔진을 깨운다 (`cmd/theora/tasks.go`, `cmd/theora/console_goal_write.go`). 외부 사본은 완료 조건이 아니다. `schedule`은 `startIssues`를 호출하고, hosting이 있고 교체 대기가 아니며 재시도 시간이 되면 별도 background job이 네트워크 작업을 한다 (`core/engine/scheduler.go`, `core/engine/goal_issue.go`). 위키 게시도 별도 job이며 Git 작업에서 Task 병합과 merge 잠금을 공유한다 ([[project-wiki]]).

`Store.IssueCopies`는 닫힘이 확인되지 않은 비예약 Goal과 Task·전송 상태를 하나의 읽기 snapshot으로 가져온다 (`core/store/goal_issue.go`). job은 각 Goal에 대해 카드 생성 또는 본문 hash 비교 후 수정 → done Task의 병합·검토 댓글 → done 또는 closed Goal의 issue 닫기 순서로 처리한다. 성공한 생성 번호·본문 hash·댓글 표식은 저장하고, 닫기 성공은 `issue_closed=1`, 실패는 `-1`이다. 한 Goal에서 실패해도 다른 Goal을 처리하며 실패가 있으면 1분 뒤 재시도한다. 외부 전송과 로컬 기록은 별개이므로 기록 실패 시 외부에서 이미 수락한 전송의 중복 가능성을 없다고 보장하지 않는다.

완료 닫기 문구의 commit은 Task 등록 순서가 아니라 `latestGoalMerge`가 저장된 병합 commit들의 Git 조상 관계로 고른다 (`core/engine/goal_review.go`). Goal update로 나중에 등록된 Task가 최종 검토보다 앞서 병합될 수 있기 때문이다. `core/engine/contract_goal_issue_test.go`는 이 순서와 닫기 실패 경로를 다룬다. 이 위키는 테스트를 실행하지 않았다 ([[review-lessons]]).

## Hosting (gh)

hosting은 push 대상이 GitHub 저장소로 확인되고 `gh auth status`가 성공할 때만 켜진다 (`cmd/theora/run.go`의 `hostingEnabled`·`runHosting`, `core/gitops/hosting.go`). 판정 순서는 upstream 없음 `no_upstream` → `GitHubRepo(remote)` 실패 `not_github`(gh는 확인하지 않음) → gh 없음 `gh_missing` → 인증 실패 `gh_login` → 켜짐이다. 꺼진 이유는 홈 `run.state`에 남아 콘솔 처음 설정 안내가 쓴다. `GitHubRepo(remote)`는 조회·push 주소가 같은 한 줄일 때만 `HOST/OWNER/REPO`를 돌려주므로 로컬 origin 경로나 두 주소가 다른 upstream은 `not_github`다. 이 값은 켜고 끄는 판정에만 쓰고, 켜진 host는 Repo 없는 `gitops.GitHub{ProjectPath}`라 issue 사본은 계속 gh 기본 저장소에 쓴다. Goal·retro 카드가 issue 번호만 저장하기 때문이다. hosting은 Goal issue 사본에만 쓰이고(PR 착륙은 없다) 없어도 로컬 Goal이 정본이다. `runHosting`과 `retryHosting`이 같은 `hostingEnabled`를 쓰며 `hostingRepository`는 `Upstream`·`GitHubRepo` 두 메서드다. `GitHubRepo`는 호스트 이름을 보지 않아 GitHub가 아닌 https 호스트도 통과할 수 있다(설계가 받아들인 한계).
