# core/gitops 테스트를 동시에 돌리고 기준 저장소를 한 번만 만든다 (gitops-test-scope)

초안 2026-11-04 r3(astra r1·r2 FAIL 반영). 등록 전.

## 0. 결과

`go test ./core/gitops -count=1 -timeout=30m`이 608초(2026-11-04 main 418d71881 실측, 그 뒤 core/gitops 변경 없음) → **150초 이하**. 실제 git을 검사하는 패키지라 검사 대상(git)은 그대로 두고, 같은 준비를 한 번만 하고, 저장소가 필요 없는 판단은 저장소 없이 검사하고, 기다리는 일을 겹친다.

완료 후 관찰 가능한 결과:

1. 위 시간. 측정값은 checks의 `go test ./core/gitops -count=1 -timeout=30m` 출력 `ok ... <초>s` 한 줄이다. 기준은 위 608초를 쓰고 바꾼 뒤만 잰다. 150초를 넘으면 이 Goal 안에서 더 줄인다(착륙 뒤로 미루지 않는다).
2. 보호하는 동작과 입력 범위는 그대로다. 사례 이름·수는 바뀔 수 있다(§2 규칙 3). 리뷰는 지운 사례마다 같은 입력을 어느 검사가 덮는지 본다.
3. Goal 전체가 순감소다(`git diff --numstat` 합계로 추가 < 삭제). 새 기능·호환 코드·production 변경 없음. 바뀌는 것은 `core/gitops/*_test.go`뿐이다.

검증 담당: Task checks와 gate, 독립 리뷰. 착륙 뒤 운영 관찰: gitops를 고치는 다음 Goal들의 gate에서 core/gitops 시간.

## 1. 측정과 원인

1-1. gate 이력(10/30~11/03, 43건)에서 core/gitops는 282~898초였다. 측정 원본: 조율 세션 보관 `.theora/cleanup/gitops-test-profile-20261104.json`(구현 worktree에는 없다. 필요한 수치는 이 문서 표에 있다)(`go test -json`). 608초는 기본 `-timeout` 10분에 거의 닿는다(astra 리뷰 환경에서는 실제로 10분에 걸렸다). gate는 `-timeout=45m`라 안 걸리지만 checks에는 timeout을 적는다.

1-2. git 프로세스 하나는 이 기계에서 0.11~0.36초다(`git rev-parse HEAD` 20회, 측정할 때마다 다름). 네트워크 대기·재시도 sleep·사례 사이 잠금 대기는 없다(astra 확인: GitHub 판정은 URL 설정 조회, push/fetch는 임시 로컬 저장소). 시간은 git 호출과 직렬 실행에서 나온다.

1-3. 최상위 테스트 15개 중 `t.Parallel`을 부르는 최상위는 없다. 하위 사례 30곳만 자기 최상위 안에서 겹친다. 최상위별 실제 경과(`run`→`pass` 시각, 병렬 하위 포함. `Elapsed` 합계는 509초라 패키지 608초와 안 맞는다):

| 최상위 | 초 | 큰 하위 |
|---|---|---|
| TestRefPublication | 185 | AttachLocalOrigin 76.4(직렬), GitHubRepo 43.9(URL 13개마다 저장소), ObjectFormat 28.3 |
| TestWikiCommit | 144 | 직렬 15개 |
| TestOwnedWorktree | 69 | TaskStateOperations 30.2(같은 worktree 공유) |
| TestMergeHead | 55 | |
| TestTreeReads | 52 | |
| TestRevertCommit | 32 | merge 32.4(부모 `Elapsed`는 0) |
| TestBuildChanged | 26 | |
| TestRepository | 16 | |

1-4. `repository(t)`(smoke_fixture_test.go)가 기준 저장소를 매번 새로 만든다: init·config·add·commit·rev-parse git 5회 + `Open`의 git 6회. 호출 위치는 직접 40곳(`newWikiTree` 안 1곳 포함)과 `newWikiTree(t)` 15곳이고, 표 반복 때문에 실행 횟수는 더 많다. 내용은 매번 같다(`.gitignore`, `file`, 커밋 1개). `gitTest` 호출 위치는 297곳이다.

1-5. 병렬을 막는 원인은 **환경 격리를 사례마다 `t.Setenv`로 한다**는 것이다. `t.Setenv`는 자기나 조상이 병렬이면 panic하므로, 이것을 부르는 사례의 조상 최상위는 모두 직렬로 남는다:
- 사용자 git 설정 격리(HOME·USERPROFILE·GIT_CONFIG_GLOBAL·GIT_CONFIG_SYSTEM): `TestBuildChanged`, `TestRepository` → `checkInspectProjectWithoutCommit`. 다른 사례들은 격리 없이 사용자 전역 git 설정을 읽는다(astra 환경에서 사용자 ignore 파일 접근 거부로 실패) — 격리가 일부에만 있다.
- 검사 대상이 환경 자체인 사례(GIT_DIR·GIT_CONFIG_COUNT 상속 제거, PATH·PATHEXT로 git 찾기): `TestGitSafety` → `checkGitArguments` → `checkGitEnvironment`, `TestHostingCommands`, `TestGitPathSkipsWrapper`.

같은 저장소·worktree를 하위 사례끼리 공유하는 곳(`checkTaskStateOperations`, `checkTaskStateRejected`: branch·owner·작업 표식 변경)도 그 안에서는 직렬이어야 한다. 테스트의 `Chdir`, 바뀌는 패키지 전역 변수, 고정 포트는 없다. `checkGitHubRepoSystemConfig`의 `r.executable` 교체는 사례 자기 Repo라 병렬을 막지 않는다.

1-6. 저장소가 필요 없는 판단을 저장소로 검사한다. `checkGitHubRepo`는 URL 문법 13개마다 저장소를 만들지만(11회×13 git), 판정은 순수 함수 `githubAddress`(push.go)와 fetch/push URL 비교다. 실제 git이 해야 하는 일은 URL 설정 조회·출력 처리·push URL 불일치·system rewrite(`checkGitHubRepoSystemConfig`)다. 끝 개행 URL(`…repo
`)은 `githubAddress`에 닿기 전에 `GitHubRepo`의 git 출력 처리가 거부하므로 순수 함수 검사로는 같은 보호가 안 된다(astra r2 probe).

1-7. TestMain(safety_contract_test.go)의 `-C` 분기는 `GitHubRepoSystemConfig`가 `r.executable`을 테스트 바이너리로 바꿀 때만 쓰는 git 래퍼다. 일반 `gitTest`는 실제 git과 상속 환경을 쓴다.

1-8. 하지 않는 것: git 프로세스 비용 자체(기계 설정). 사례끼리 중복이라는 근거가 없는 사례 삭제.

## 2. Task — `gitops-test-speed` 하나

규모: `core/gitops/*_test.go` helper 교체·`t.Parallel` 추가·URL 표 이동. 읽기: 이 문서, smoke_fixture_test.go `repository`, safety_contract_test.go `TestMain`·`checkGitHubRepo`, push.go `githubAddress`, cmd/theora/git_read_contract_test.go `upstreamBaseline`(기준 저장소 한 번 + 복사 선례).

규칙:

1. **환경 격리와 테스트 소유 경로는 TestMain 한 곳.** 래퍼 분기 다음, 환경을 바꾸기 전에 `os.UserCacheDir()`를 읽고(`MkdirAll`) 그 아래에 프로세스 소유 임시 루트(`os.MkdirTemp`)를 만든다. 사용자 캐시는 checkout 밖이라 상위 저장소를 git이 찾지 않는다 — 지금 `checkInspectProjectWithoutCommit`이 사용자 캐시를 쓰는 이유와 같다. 루트 아래 홈을 두고 HOME·USERPROFILE·GIT_CONFIG_GLOBAL·GIT_CONFIG_SYSTEM을 `os.Setenv`로 한 번 정한다. `m.Run()` 뒤 `os.Exit` 전에 루트를 지운다. 사용자 설정 격리용 `t.Setenv`(1-5 첫 묶음)는 지운다. 테스트가 checkout 밖 경로가 필요하면(`checkInspectProjectWithoutCommit`의 저장소 없음 경로 등) 자기 `UserCacheDir`·`Setenv` 대신 이 루트 아래 새 폴더를 쓴다. `t.TempDir()`은 TMP가 checkout 안일 수 있어 대신하지 못한다. 이 설정에서 다르게 동작하는 사례가 있으면 그 사례가 필요한 값을 자기 저장소 config로 정하고 submit에 적는다.
2. **기준 저장소는 한 번.** `repository(t)`가 만드는 저장소(main, `core.autocrlf=false`, `.gitignore`·`file`, 커밋 "initial")를 TestMain의 임시 루트 아래에 `sync.OnceValues`로 한 번 만들고, 사례마다 `os.CopyFS`로 `t.TempDir()`에 복사한 뒤 `Open`한다. 반환값(Repo, dir, base)은 그대로이고 base는 원본 HEAD다. 원본에는 worktree·절대 경로 config를 두지 않는다. 사례는 원본을 고치지 않는다.
3. **저장소가 필요 없는 판단은 저장소 없이.** 사례가 저장소를 만드는 이유가 순수 함수에 입력을 넣기 위해서뿐이면 그 함수의 표 검사로 옮긴다. 거부를 호출 경계(git에 입력 전달, git 출력 구분·정규화)가 책임지는 입력은 실제 git 사례로 남긴다 — 다른 함수가 같은 입력을 거부한다고 같은 보호가 되지 않는다. 확인된 곳: `checkGitHubRepo`(URL 문법 → `githubAddress` 표. 저장소 사례로 남는 것: 단일 URL 조회, 끝 개행 URL, fetch 여러 개, push 불일치, push 중복. system rewrite는 `checkGitHubRepoSystemConfig`). 다른 사례도 같은 기준으로 본다 — 1-3의 큰 하위부터 저장소를 만드는 이유를 확인한다. 지운 저장소 사례마다 같은 입력을 덮는 검사를 submit에 적는다.
4. **병렬 단위는 저장소 소유.** 자기 저장소를 직접 만드는(`repository`·`newWikiTree`·`t.TempDir`) 사례와 그 조상 최상위에 `t.Parallel()`을 단다. 같은 저장소를 공유하는 하위 사례(1-5 끝)는 그 안에서 직렬이다. 환경 자체를 검사하는 사례(1-5 둘째 묶음)는 하나의 직렬 최상위에 모으거나 지금 최상위를 직렬로 두고, 그 최상위의 다른 사례는 병렬 최상위로 옮긴다. `t.Setenv`가 병렬 조상 아래 남으면 `go test`가 panic하므로 빠뜨림은 checks가 잡는다. 공유 상태를 없애려고 production을 바꾸지 않는다.
5. 단언은 바꾸지 않는다(3에서 옮기는 사례는 같은 단언을 표에서 한다).

touches/allowed: `core/gitops/`(spec에 `_test.go`만 바꾼다고 적는다).
checks:
- `go vet ./core/gitops`
- `go test ./core/gitops -count=1 -timeout=30m` — 측정값(150초 이하)
- `go test -race ./core/gitops -count=1 -timeout=30m` — 병렬로 바꾼 사례의 공유 메모리 경합

## 3. 순서·실행

- Task 하나라 goal-review Task는 붙지 않는다.
- f(`cleanup-perf-verify`, G-521)의 allowed/touches에 core/gitops가 없어 파일·의존 충돌이 없다. 바로 등록·시작한다.
- 목표 근거(astra 계산): 직렬 최상위를 보수적으로 남기면 약 49초, 최상위만 병렬이면 최장 TestRefPublication 185초 때문에 약 234초. 하위 병렬과 URL 표 이동이 들어가면 최장 묶음은 AttachLocalOrigin 76초, 그 안 독립 사례까지 겹치면 긴 단위는 TestRevertCommit/merge 32초 수준이다. 규칙 1로 직렬 최상위가 환경 검사 사례(0초대)만 남고, 규칙 2가 저장소마다 git 5회를 뺀다. 150초는 하위 병렬까지 해야 닿는 목표다.
