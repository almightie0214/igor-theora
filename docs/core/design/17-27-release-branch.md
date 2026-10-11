### 17.27 release PR의 head는 전용 브랜치다

> p2-goal-branch로 대체됨: [설계 정본](../../design/p2-goal-branch.md).

**관측 (2026-10-08, 코드 확인).** §17.9의 release PR은 통합 브랜치 자체를 head로 연다 (`gh pr create --base <release> --head <branch>`, `core/engine/release_run.go` `releasePR`). Task 병합은 §16.7-1에 따라 곧바로 `<remote>/<branch>`를 push하므로, release가 시작된 뒤 다른 Goal의 Task가 병합되면 PR head가 움직이고 7의 `headRefOid` 검사가 `head_moved`로 끝난다. 리뷰가 `pass`였어도 그 리뷰는 버려지고, 다음 (a)의 release는 `merge-base(<remote>/<release>, head)..head` 전체 — 이미 `pass`를 받은 부분까지 — 를 다시 리뷰한다. 첫 실제 release(PR #511)의 diff는 14,209줄이었고 reviewer run 하나가 10분 이상 걸렸다. Task가 이어서 병합되는 동안에는 이것이 반복될 수 있고 release가 끝내 병합되지 못할 수도 있다. 반대로 release 리뷰가 끝날 때 다른 Task가 아직 구현 중이면 head가 그대로라 병합되며, 그 Task는 다음 release가 자기 커밋만 리뷰한다 — 낭비는 병합이 release 도중에 끼어들 때만 생긴다.

**변경.** release는 리뷰할 commit(`candidate_commit` = head)을 전용 브랜치 **`theora-release`**(상수. 설정 키 없음)에 push하고 PR을 `--head theora-release`로 연다. 통합 브랜치가 release 도중 움직여도 PR head는 리뷰한 commit 그대로이므로 7은 그 commit을 병합하고, 그 사이에 들어온 커밋은 다음 (a)의 release가 그 부분만 리뷰한다 (base = 새 `<remote>/<release>`와의 merge-base). `head_moved`는 누군가 `theora-release`에 직접 push한 경우에만 남는다. 시작 조건(a)·(b)·(c), 리뷰 범위, fix Goal, 결과 JSON, schema는 바꾸지 않는다.

#### 17.27-1 절차의 바뀐 단계 (§17.9 번호)

§17.9 절차는 0 push·fetch → 1 gate → 2 PR → 3 review → 4 verdict → 5 코멘트 → 6 fix Goal → 7 병합이다. 바뀌는 것은 0·2·7뿐이고 1·3~6은 그대로다 (§17.21의 단계 note 여섯 `push`·`gate`·`pr`·`review`·`comment`·`merge`는 이 0·1·2·3·5·7에 대응한다. 4는 판정이라 시간이 들지 않고 6은 `comment` 단계 안에서 한다).

- **0.** 지금의 `git push <remote> <branch>` → `git fetch <remote> <release>` → 조상 검사(`nothing_to_release`면 끝) 다음에 `git push -- <remote> <head>:refs/heads/theora-release`를 더한다 (§16.7-1과 같은 환경. force 없음). 통합 브랜치는 앞으로만 자라므로 `theora-release`의 이전 tip은 새 head의 조상이고 push는 fast-forward다. GitHub가 병합 뒤 head 브랜치를 지웠으면 새로 만든다. 거부되면(사람이 `theora-release`를 고쳤거나 통합 브랜치를 force-push한 경우) `release_failed`다 (사람 몫). 기록은 다른 git push처럼 argv·exit code만이다.
- **2.** `gh pr list --base <release> --head theora-release …`·`gh pr create --base <release> --head theora-release …`. 제목·본문 규칙은 그대로다.
- **7.** `headRefOid` == head 검사는 그대로다 (이제 다른 것은 `theora-release`에 대한 직접 push뿐이며 결과는 지금처럼 `head_moved`다). 그 검사와 병합 사이에 직접 push가 끼는 경쟁을 막도록 병합을 `gh pr merge <n> --merge --match-head-commit <head>`로 한다 (GitHub가 PR head가 그 SHA가 아니면 병합을 거부한다. 거부는 다른 gh 실패처럼 `release_failed`). `Hosting.MergePR`은 기대 head를 인자로 받는다: `MergePR(ctx, n int, head string)`.

로컬 `theora-release` ref는 만들지 않는다 (commit을 remote ref로 바로 push한다). §17.9의 "로컬 `<release>` 브랜치 ref는 건드리지 않는다"도 그대로다.

#### 17.27-2 gitops와 설정

`func (r *Repo) PushCommit(ctx context.Context, remote, commit, branch string) error`: `remote`가 비면 오류, `commit`이 40자 소문자 hex가 아니면 오류, `branch`가 `-`·`+`로 시작하거나 `git check-ref-format refs/heads/<branch>`가 실패하면 오류. 그 뒤 지역 변수 `refspec := commit + ":refs/heads/" + branch`로 `git push -- <remote> <refspec>`를 `pushEnvironment`로 실행한다 (`Push`와 같은 구조). engine의 `Git` interface에 더한다. `core/gitops/safety_test.go`의 `pushArgument`(허용되는 push 호출의 AST 검사)는 마지막 인자로 식별자 `branch`와 함께 `refspec`도 받는다 (force 표시는 여전히 금지. `TestNoForbiddenGitArguments` 그대로 통과).

`GitHub.MergePR(ctx, n, head)`는 `gh pr merge <n> --merge --match-head-commit <head>` 뒤 지금처럼 `gh pr view <n> --json mergeCommit`이다 (`head`가 40자 소문자 hex가 아니면 gh 실행 없이 오류).

**설정 검사.** `project.release_branch`가 비어 있지 않으면 `project.branch`와 `project.release_branch` 모두 `theora-release`일 수 없다 (설정 오류 "theora-release는 release PR head 전용 브랜치다"). 통합 브랜치가 그 이름이면 Task push가 PR head를 움직이고, release 브랜치가 그 이름이면 0의 push가 gate·review 전에 배포 대상을 바꾼다.

#### 17.27-3 전환

이 절의 Goal이 병합되기 전에 열린 `<branch>` head의 release PR(지금 #511)은 새 목록 조회에 걸리지 않는다. 새 바이너리의 첫 release가 `theora-release` PR을 열면, 운영 세션이 옛 PR에 "superseded by #<새 번호>" 코멘트를 남기고 닫는다 (한 번뿐인 일이라 코드로 두지 않는다). fix Goal 개수(`fix-<PR 번호>-` 접두)는 새 PR 번호로 다시 센다.

#### 17.27-4 바뀌는 문장과 예산

이 절의 Task가 고친다: §17.9 시작 조건의 마지막 문장("release 중에도 admission은 계속된다…"를 "통합 브랜치가 release 도중 움직여도 7은 리뷰한 `theora-release` head를 병합하고, 그 사이의 커밋은 다음 (a)가 다시 한다"로), §17.9의 절차 0·2·7, "gh" 문단의 `Git` interface 목록과 `Hosting.MergePR`, "설정" 문단(`theora-release` 금지). `core/engine`·`core/gitops`의 logical lines가 §3.1 상한을 넘으면 같은 PR에서 상한을 올리고 `core/policy`의 값을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

#### 17.27-5 Task (Goal `p2-release-branch`)

절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). Task 하나 **`release-branch`**. `core/engine/release_run.go`를 바꾸는 다른 Goal과는 touches로 차례로 진행한다. 테스트는 실제 gh·GitHub와 운영 `.theora/`를 쓰지 않는다.

완료 조건: `TestGitPushCommitToBranch`(core/gitops, 임시 bare remote: 없는 `theora-release`에 commit push → 생성, 자식 commit push → fast-forward, 조상이 아닌 commit push → 오류, 40자 hex가 아닌 commit·`-`로 시작하는 branch·빈 remote → git 실행 없이 오류), `TestE2EReleasePRFromReleaseBranch`(core/engine fake: release 한 번에 `PushCommit(remote, head, "theora-release")`가 fetch·조상 검사 뒤 gate 전에 한 번, fake Hosting의 `OpenPR`·`CreatePR` head 인자가 `theora-release`, 조상 검사로 `nothing_to_release`면 `PushCommit` 없음, `PushCommit` 거부 → `release_failed`이고 PR·gate 없음), `TestReleaseMergesReviewedHeadAfterBranchMoves`(core/engine: reviewer 루프 도중 통합 브랜치에 다른 Task가 병합되어 head가 바뀌어도 fake `PRHead`가 리뷰한 commit을 돌려주면 result `merged_commit`이고 fake `MergePR`이 받은 head가 리뷰한 commit, `head_moved` 아님. fake `PRHead`가 다른 commit이면 지금처럼 `head_moved`이고 `MergePR` 호출 없음), `TestHostingMergeMatchesHead`(core/gitops 가짜 gh: `MergePR(ctx, 42, <sha>)`의 argv가 `pr merge 42 --merge --match-head-commit <sha>` 뒤 `pr view 42 --json mergeCommit`, hex가 아닌 head → gh 실행 없이 오류), `TestConfigRejectsReleaseHeadBranch`(core/config: release_branch가 있을 때 branch 또는 release_branch가 `theora-release`면 오류, release_branch가 비면 branch `theora-release`도 허용), `TestNoForbiddenGitArguments`(기존, `refspec` 허용 뒤 통과). 기존 release 테스트 중 PR head 인자나 push 순서를 단언하는 것은 새 절차에 맞춰 고친 뒤 통과.

변경 허용 경로: `core/gitops/push.go`·`core/gitops/hosting.go`와 테스트 `core/gitops/push_test.go`·`core/gitops/hosting_test.go`·`core/gitops/safety_test.go`(`pushArgument`만), `core/config/config.go`(설정 검사만)와 테스트 `core/config/release_test.go`, `core/engine/release_run.go`·`core/engine/types.go`(`Git`·`Hosting` interface), 테스트 `core/engine/fixture_test.go`(fake Git)·`core/engine/release_fixture_test.go`·`core/engine/release_test.go`·`core/engine/release_boundary_test.go`·`core/engine/release_step_test.go`·`core/engine/release_branch_test.go`(새 파일), `core/policy/**`(상한만), `docs/core/DESIGN.md`(17.27-4의 문장과 §17.27만).

- 운영 확인(Goal 뒤 운영 세션): 다음 release가 `theora-release → <release>` PR을 열었는지, 17.27-3대로 옛 PR을 닫았는지, release 도중 Task 병합이 있었다면 그 release가 리뷰한 commit을 병합했는지(`head_moved` 아님) 본다. 근거는 `.theora/evidence/`에 남긴다.

