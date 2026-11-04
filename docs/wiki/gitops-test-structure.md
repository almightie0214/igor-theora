---
description: core/gitops 테스트의 TestMain 환경 격리·기준 저장소 복사·저장소 소유 단위 병렬 구조, 직렬로 남는 환경 검사, checkout 밖 빈 폴더로 하는 저장소 없음 검사
---

# core/gitops 테스트의 구조 (`gitops-test-scope`)

이 구조를 만든 설계 문서 `docs/design/gitops-test-scope.md`는 저장소에서 지워졌다(`cleanup-leftovers`). 아래는 현재 `core/gitops/*_test.go`에서 읽은 결과다. 실제 git을 검사하는 `core/gitops` 패키지 테스트가 gate에서 가장 오래 걸려(설계가 적은 측정은 한 번에 608초, gate 이력 282~898초) 검사 대상(git)은 그대로 두고 **같은 준비를 한 번만 하고, 겹칠 수 있는 일을 겹치게** 바꿨다. 바뀐 것은 `core/gitops/*_test.go`뿐이며 production 코드는 그대로다. 실제 소요 시간은 설계가 150초 안팎을 기대값으로 적었을 뿐이고(기계 부하로 110~206초 흔들린다고 적었다, 지워진 문서의 수치다) 이 위키는 테스트를 실행하지 않아 달성 여부를 확인하지 못했다. 왜 이 패키지만 실제 git을 쓰는지는 [[gate-reuse-and-task-checks]]의 테스트 소유권 절에 있다.

## 세 가지 규칙

1. **환경 격리는 TestMain 한 곳이다** (`core/gitops/safety_contract_test.go`의 `TestMain`).
   - `-C` 인자로 불린 자식 프로세스는 `runSystemGit`(`smoke_test.go`)으로 가는 git 래퍼 분기다. `GitHubRepoSystemConfig` 사례가 `r.executable`을 테스트 바이너리로 바꿀 때만 쓴다.
   - 그 밖에는 `os.UserCacheDir()` 아래 `theora-gitops-test/run-*` 임시 루트(`testRootDir`)를 만들고, 그 아래를 `HOME`·`USERPROFILE`로 삼고 `GIT_CONFIG_GLOBAL`·`GIT_CONFIG_SYSTEM`을 `os.DevNull`로 `os.Setenv`한다. `m.Run()` 뒤 루트를 지운다(지우기 실패는 stderr 한 줄이고 종료 코드를 바꾸지 않는다).
   - 이유: 사례마다 `t.Setenv`로 격리하면 `t.Setenv`가 병렬 조상 아래에서 panic하므로 그 사례의 조상 최상위가 모두 직렬로 남는다. 일부 사례만 격리해서 나머지는 사용자 전역 git 설정을 읽는 문제도 있었다. 사용자 캐시를 쓰는 것은 checkout 밖이라 git이 상위 저장소를 찾지 않기 때문이다(`t.TempDir()`은 TMP가 checkout 안일 수 있어 대신하지 못한다). checkout 밖 경로가 필요한 사례는 이 루트 아래 새 폴더를 쓴다(`checkInspectProjectAbsentPathStaysEmpty`의 `os.MkdirTemp(testRootDir, "outside-")`, 아래 "저장소 없는 경로 검사").
2. **기준 저장소는 한 번 만들고 복사한다** (`smoke_fixture_test.go`).
   - `baselineRepository`(`sync.OnceValues`)가 `testRootDir/baseline`에 `.gitignore`(`.theora/`, `ignored`)와 `file`, `core.autocrlf=false`, 커밋 "initial"의 main 저장소를 한 번 만든다.
   - `repository(t)`는 이를 `os.CopyFS`로 `t.TempDir()`에 복사한 뒤 `Open`하고 `(Repo, dir, base)`를 돌려준다. `base`는 원본 HEAD라 복사본에서도 같다. 사례는 원본을 고치지 않는다. `newWikiTree`(`contract_wiki_test.go`)도 이 `repository`를 쓴다.
   - 이유: 예전에는 사례마다 init·config·add·commit·rev-parse와 `Open`의 git 호출을 새로 했고 내용은 늘 같았다. 복사는 git 프로세스를 줄인다. `cmd/theora/git_read_contract_test.go`의 `upstreamBaseline`이 먼저 쓰던 같은 방식이다([[gate-reuse-and-task-checks]]).
3. **병렬 단위는 저장소 소유다.** 자기 저장소를 직접 만드는 사례와 그 조상 최상위가 `t.Parallel()`을 단다. 같은 저장소·worktree를 공유하는 하위 사례(`checkTaskStateOperations` 등 branch·owner·표식을 바꾸는 것)는 그 안에서 직렬이다. `TestRefPublication`, `TestWikiCommit`, `TestBuildChanged`, `TestRepository`, `TestOwnedWorktree`, `TestMergeHead`, `TestTreeReads` 같은 최상위와 `contract_*_test.go`의 transfer·merge 사례가 이 모양이다(`t.Parallel` 위치는 `core/gitops` 아래 검색으로 확인).

## 직렬로 남는 것

환경 자체를 검사하는 사례는 `t.Setenv`를 부르므로 병렬 조상 아래에 둘 수 없다. 그래서 병렬 최상위로 옮기지 않고 직렬이다.

- `TestGitSafety`(`safety_contract_test.go`)의 `checkGitArguments` → `checkGitEnvironment`(`command_contract_test.go`: `GIT_DIR`·`GIT_CONFIG_COUNT` 상속 제거와 `GIT_CONFIG_NOSYSTEM` 값). 같은 최상위의 AST 검사 사례(`checkNoForbiddenGitArguments`, `checkForbiddenGitArgumentVariants`)는 하위에서 병렬이다.
- `TestHostingCommands`(`command_contract_test.go`), `TestGitPathSkipsWrapper`(`path_contract_test.go`): `PATH`·`PATHEXT`로 git·gh를 찾는 검사.

이 파일들에서 `t.Setenv`를 병렬 조상 아래에 새로 두면 `go test`가 panic한다. 설계는 이를 Task checks가 잡는다고 보았다. 공유 상태를 없애려고 production 코드를 바꾸는 선택은 하지 않았다.

## 저장소 없이 검사하는 판단

저장소를 만드는 이유가 순수 함수에 입력을 넣는 것뿐이면 표 검사로 옮겼다. 대표 사례가 `TestRefPublication`의 `GitHubRepo`다 (`checkGitHubRepo`).

- `address` 하위(`checkGitHubAddress`): URL 문법 판단을 `githubAddress`(`core/gitops/push.go`) 표로 직접 검사한다. 저장소 없음.
- `lookup` 하위(`checkGitHubRepoLookup`): 저장소 한 개에서 remote 이름을 바꿔 가며 단일 URL, 끝 개행 URL, push URL 불일치, push 중복, fetch URL 여러 개를 실제 git 출력으로 본다.
- 끝 개행 URL을 저장소 사례로 남긴 이유: `githubAddress`에 닿기 전에 `GitHubRepo`의 git 출력 처리가 거부하므로 순수 함수 검사로는 같은 보호가 되지 않는다. 호출 경계(git에 입력 전달, 출력 구분·정규화)가 책임지는 입력은 실제 git으로 확인해야 한다는 기준이다.
- system 설정 재작성은 `checkGitHubRepoSystemConfig`가 사례별 저장소·`.theora/system.gitconfig`로 따로 검사한다.

## 저장소 없는 경로 검사

`InspectProject`(`core/gitops/repo.go`)는 `.git`이 아직 없는 프로젝트 경로를 "새로 만들 수 있는 곳"으로 받아들이는 검사 함수다(`rootChecks(ctx, true)`의 `allowNew`). 이 성질은 `TestRepository`의 `InspectProjectAbsentPathStaysEmpty`(`checkInspectProjectAbsentPathStaysEmpty`, `smoke_test.go`)가 지킨다. 저장소가 아닌 빈 폴더를 넘기면 `Repo`가 돌아오고(`executable`은 `gitExecutable()`이 고른 것), 실패 목록과 현재 브랜치 문자열이 모두 비며, 검사가 그 폴더에 아무것도 쓰지 않아야 한다.

이 검사가 의미를 가지려면 폴더가 정말 어떤 저장소 안에도 있지 않아야 한다. `t.TempDir()`은 `TMP`가 checkout 안일 수 있어 git이 상위 저장소를 찾아 "저장소 없음" 조건이 깨지므로, `TestMain`이 만든 checkout 밖 루트 `testRootDir` 아래 폴더를 쓴다. 이 검사가 이전 코드와 어떻게 달랐는지는 이 위키가 변경 전 파일을 읽지 못해 확인하지 못했다. 같은 묶음의 `checkInspectProjectWithoutCommit`은 커밋 없는 저장소와 상위 저장소의 하위 폴더를 `t.TempDir()`로 검사한다.

## 하지 않은 것과 확인하지 못한 것

- git 프로세스 비용 자체는 줄이지 않았고, 중복이라는 근거 없이 사례를 지우지 않았다. 단언은 바꾸지 않는다는 규칙이다.
- 시간 단축 수치, `go test -race` 결과, 지운 저장소 사례별로 같은 입력을 덮는 검사의 대응표(구현 제출 요약에 있었을 것)는 이 위키가 확인하지 못했다.
- 모든 최상위의 병렬 여부를 사례 단위로 전수 대조하지는 않았다. 위 목록은 `t.Parallel` 호출 검색과 읽은 파일에서 확인한 범위다.

관련: [[git-and-publishing]](테스트 대상 코드), [[gate-and-quality-rules]](테스트 계약 규칙), [[recent-goals]].
