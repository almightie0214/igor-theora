# 재빌드는 release 브랜치(main)를 따른다 (p2-rebuild-main)

이 파일이 이 Goal의 설계 정본이다. DESIGN §17.10 머리에 이 파일을 가리키는 한 줄을 둔다.

## 0. 관측 (2026-10-10)

- **재빌드는 통합 브랜치 head를 따른다.** `core/engine/rebuild.go`의 `checkBuildHead`는 `e.deps.Git.Head`(= `project.branch`, 지금 `core/p2`)를 읽고, `core`·`cmd/theora`·`go.mod`·`go.sum`이 바뀌었으면(`BuildChanged`) 빌드한 뒤 교체한다 (§17.5·§17.10). 그래서 Task 하나가 core/p2에 병합될 때마다 엔진이 그 코드로 바뀐다.
- **엔진 동작을 바꾸는 여러 Task짜리 Goal이 자기 중간 상태로 돌게 된다.** 다음 Goal `p2-goal-branch`(docs/design/p2-goal-branch.md, PR #563)는 Task 8개로 Task 병합 대상을 Goal 브랜치로 바꾸고 착륙을 만든다. 앞 Task가 병합되어 재빌드되면, 착륙이 아직 없는 엔진이 남은 Task를 Goal 브랜치에 병합해 Goal이 끝나지 못한다.
- **release는 로컬 release 브랜치를 건드리지 않는다** (§17.9 "로컬 `<release>` 브랜치 ref는 건드리지 않는다"). 지금 로컬 `main`은 `8880dd9c`, `origin/main`은 `1f564f92`다.
- **빌드의 VCS 표시는 사용자 주 checkout의 HEAD다** (2026-10-09 사고, 운영 메모). `.theora/worktrees/build`는 저장소 안에 중첩된 worktree이고, Go의 VCS 표시는 `.git` 디렉터리만 인식해 위로 올라가 주 checkout HEAD를 적는다. 그래서 재빌드는 "주 checkout HEAD == 빌드한 head"일 때만 맞게 동작한다.

**결정 (사용자, 2026-10-10).** 재빌드는 main에 병합될 때 한다. 리뷰를 통과해 main에 들어간 코드로만 엔진이 바뀐다.

## 1. 규칙

1. **재빌드 head.** `project.release_branch`가 비어 있지 않으면 재빌드 판정 head는 **로컬 `<release>` 브랜치**(`refs/heads/<release>`)의 head다. 비어 있으면 지금처럼 `project.branch`의 head다. 그 밖의 재빌드 규칙(빌드 경로·대상 경로 판정·교체 시점 §17.10·대기 상한 30분)은 그대로다.
2. **앞으로만 간다.** 판정 head가 지금 바이너리 revision(`state.BinaryRevision`, 시작 뒤에는 마지막으로 시도한 head)의 자손이 아니면 빌드하지 않고 WARN 한 줄(`rebuild skipped: head is not a descendant`, head·revision)을 남긴다 (같은 head에는 한 번만). 이 Goal이 core/p2에서 병합된 직후의 새 바이너리는 revision이 core/p2 head이고, 로컬 main은 그 자손이 아니므로 옛 main으로 되돌아가지 않는다. release가 core/p2를 main에 병합하면 main head가 그 자손이 되고, tree가 같으면 `BuildChanged`가 거짓이라 빌드하지 않는다.
3. **release 병합 뒤 로컬 release 브랜치를 맞춘다.** release run의 7(병합)이 성공하면 같은 run 안에서 `git fetch <remote> <release>` 뒤 로컬 `<release>`를 `<remote>/<release>`로 앞으로 옮긴다: `<release>`를 체크아웃한 worktree가 있으면 그 worktree에서 `git merge --ff-only <commit>`(§4.3-6-3과 같은 규칙: 실행 직전 head가 기대값이 아니면 하지 않는다), 없으면 `git update-ref refs/heads/<release> <commit> <old>`(CAS). 앞으로가 아니거나 실패하면 WARN(`release branch not advanced`, 사유·git 종료 코드)이고 run 결과는 바뀌지 않는다. 끝나면 wake(§17.8)해서 다음 tick이 1의 판정을 한다. 시작 때(§17.9 (b))에도 release 브랜치 upstream이 있으면 같은 fetch·전진을 한 번 한다.
4. **빌드 산출물의 revision은 엔진이 적는다 (1차 리뷰 지적 1).** VCS 표시는 주 checkout의 HEAD라서, release 병합 commit `M`의 tree가 주 checkout HEAD와 다르거나(§17.9 절차 7의 release fix처럼 release에만 들어간 변경), 빌드 중 주 checkout이 다음 head로 전진하면(§17.10-2의 빌드 중 release, §17.10-5의 보관 바이너리) 산출물의 코드와 표시가 어긋난다. 그래서 `buildCommands`는 빌드 전에 그 경로의 `<바이너리 경로>.revision`을 지우고, 빌드와 `version` 확인에 성공하면 같은 파일에 두 줄을 쓴다: 빌드한 head 40자, 그리고 그 순간 바이너리의 `<크기> <수정 시각 UnixNano>`. `BinaryRevision()`은 실행 파일 옆에 이 파일이 있고 둘째 줄이 지금 실행 파일의 `os.Stat` 크기·수정 시각과 같을 때만 첫 줄을 쓴다. 파일이 없거나, 형식이 틀리거나, 크기·시각이 다르면(같은 경로에 다른 빌드를 덮어쓴 경우. 2차 리뷰 지적 4) 지금처럼 VCS 표시를 쓴다. 내용 해시 대신 크기·시각을 쓰는 것은 콘솔 snapshot마다 불리는 함수가 수십 MB를 읽지 않게 하기 위해서다. 산출물마다 자기 파일을 가지므로 보관된 `M1` 바이너리는 `M1`로 보고된다. 파일을 쓰지 못하면 빌드 실패와 같다 (WARN, 교체하지 않는다). 패키지 전역 변수나 `-ldflags`는 쓰지 않는다.
5. **주 checkout.** 4 덕분에 재빌드의 정확성은 주 checkout 위치와 무관하다. 다만 §4.3-6-3·§17.7은 통합 브랜치를 체크아웃한 주 checkout을 ff하므로, 주 checkout이 core/p2에 있는 동안은 지금과 같다. 주 checkout을 main으로 옮기는 것은 다음 Goal(`p2-goal-branch`)의 전환 단계다.

## 2. Task (Goal `p2-rebuild-main`)

Task 하나 **`rebuild-main`**. 예상 production 변경 약 150줄. §3.1 상한에 막히면 측정값으로 올리고 `core/policy`의 값과 DESIGN §3.1 기록을 고친다. 테스트는 실제 gh·GitHub·운영 `.theora/`를 쓰지 않는다 (fake Hosting, 임시 저장소와 bare remote).

완료 조건 테스트:
- `TestE2ERebuildWatchesReleaseBranch`: release_branch가 있으면 core/p2 병합으로는 빌드하지 않고, release 병합 뒤 로컬 release 브랜치가 전진하면 빌드한다.
- `TestE2EReleaseAdvancesLocalReleaseBranch`: 병합 성공 뒤 fetch·전진. 체크아웃돼 있으면 ff-only, 없으면 CAS. 실패는 WARN이고 run 결과(`merged_commit`)는 그대로.
- `TestE2ERebuildSkipsOlderHead`: 판정 head가 바이너리 revision의 자손이 아니면 빌드하지 않고 WARN은 한 번.
- `TestE2ERebuildFollowsIntegrationWithoutRelease`: release_branch가 비면 지금 동작 그대로.
- `TestRebuildWritesRevisionFile`: 빌드 성공 뒤 `<바이너리>.revision`이 빌드한 head이고, 쓰기 실패면 교체하지 않는다.
- `TestBinaryRevisionPrefersRevisionFile`: 실행 파일 옆 revision 파일의 크기·시각이 맞으면 그 값, 없으면 VCS 표시.
- `TestBinaryRevisionIgnoresStaleRevisionFile`: 같은 경로의 바이너리를 바꾸면(크기 또는 수정 시각이 다르면) 옛 revision 파일을 쓰지 않는다. 빌드는 시작 전에 옛 파일을 지운다.
- `go run ./cmd/structurecheck -root .`에 hard finding이 없고 `theora gate` exit 0.

변경 허용 경로: `core/engine/rebuild.go`(`buildCommands`·`BinaryRevision` 포함)·`release.go`(adapter)·`types.go`(`Git` interface), `core/release/run.go`·`runner.go`·`host.go`, `core/gitops/integration.go`(다른 브랜치의 체크아웃 판정·CAS가 필요하면), 테스트 `core/engine/rebuild_*_test.go`·`release_*_test.go`·`fixture_test.go`(fake Git만)·`core/release/runner_test.go`·`core/gitops/*_test.go`, `core/policy/*_test.go`(상한 값만), `docs/core/DESIGN.md`(§3.1 상한 기록과 §17.10 머리의 안내 한 줄만).

운영 확인(Goal 뒤 운영 세션): release 병합 뒤 로컬 main이 `origin/main`과 같아졌는지, core/p2 병합으로 재빌드가 일어나지 않는지, 다음 release 병합이 재빌드·교체까지 가는지(`theora status`·콘솔의 바이너리 revision == main head, `.revision` 파일) 본다. 근거는 `.theora/evidence/`에 남긴다.
