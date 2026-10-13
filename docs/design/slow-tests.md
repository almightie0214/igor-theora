# 오래 걸리는 테스트를 줄여 gate를 2분 안에 끝낸다 (slow-tests)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적 (사용자 요청 2026-10-13).** "오래 걸리는 테스트도 정리하고." gate가 짧고 가볍게 끝나서, 엔진이 gate를 돌리는 동안 PC가 끊기지 않게 한다. 동시 실행 상한(`.theora/drafts/gate-cap.md`)은 이 Goal과 별개다.

**관측.** G-116 fake-git-tests 착륙 뒤 main `dbee65e4`, 엔진이 쉬는 동안 운영 세션이 쟀다 (`.theora/evidence/gate-tests-20261013/summary.txt`).

- 전 패키지 gate 단독 187 s: build 1 s, vet 1 s, test 184 s, structurecheck 1 s. 패키지별 `core/engine` 182 s, `core/gitops` 151 s, `cmd/theora` 27 s, 나머지 30 s 미만. CPU 평균 65%, 최대 93% (16 스레드).
- `go test ./core/engine` (G-111 git shim): git 프로세스 25,563 (G-111 65,712에서 −61%, fake-git-tests §6 목표 15,000 미달).
- **`core/engine`은 처리량이 한계다.** leaf 테스트 750개의 시간 합이 2,278 s이고 wall 182 s ≈ 합/16 + α다. 그중 **실제 git을 쓰는 98개 테스트 묶음이 2,161 s(95%)**, 가짜 Git 294개 묶음은 117 s다. 실제 git lifecycle 하나가 약 10 s(git 300~1,000개)다.
- **`core/gitops`는 직렬 경로가 한계다.** leaf 합 406 s인데 wall 151 s다. `TestMergeBudgetInvalidLeavesConflict`가 실제 저장소를 만드는 subtest 20개를 **직렬로** 돌아 107 s다. 같은 직렬 matrix가 `TestBudgetInterruptedWriteStaysOutsideCapture` 20 s, `TestMergeResolvesBudgetConflictByMax` 18 s, `TestCaptureBudgetMessageKeepsInputs` 15 s, `TestMergeBudgetIOFailureKeepsCause` 12 s, `TestInterruptedDeletionRejectsReusedLocations` 11 s, `TestRemoveWorktreeAfterInterruptedDeletion` 8 s다.
- **engine의 git 호출 34%는 main upstream 재조회다.** `goalHead`(`core/engine/goal_branch.go:14`)는 부를 때마다 `mainRemote` → `Upstream`(`for-each-ref … %(upstream:remotename)` + `rev-parse --verify --abbrev-ref main@{upstream}`) 뒤 `RemoteHead`(`rev-parse --verify refs/remotes/<remote>/main`)로 git 셋을 띄운다. shim 기록에서 이 셋이 각 2,933·2,933·2,654회다. upstream 이름은 엔진이 도는 동안 바뀌지 않는다 (시작 때 `cmd/theora/run.go:50`이 확인한다). 운영 엔진도 tick마다 같은 값을 다시 묻는다.
- 실제 git에 남은 이유는 `core/engine/real_git_cases_test.go`가 분류한다. 그중 **가짜의 stub 때문에** 남은 것이 다섯 묶음 26개다: 충돌 표식 없음(6), `ResolveBudgetConflict` stub(5), 설계 메서드 stub(7), `Salvage` stub(3), "가짜 merged continuation에서 internal_error/salvage 없음"(5; 원인은 가짜 `FastForwardTask`가 이미 옮겨진 HEAD를 거절하는 것이다, 3-6).
- 필수 대표·단계 테스트(`requiredGitNames`, 47개)에도 git 동작이 같은 변형을 여러 번 실제 저장소로 도는 matrix가 있다 (3절 표).

**결정.**
1. 규칙(DESIGN §3.3, fake-git-tests 1절)은 그대로다: git의 결과는 실제 저장소, 엔진의 반응은 가짜, 경계 대표는 실제.
2. 가짜의 stub 다섯과 `FastForwardTask`의 차이를 실제 의미로 채우고, 각 결과 종류를 계약 테스트로 실제 `gitops.Repo`와 묶는다. 그러면 stub 때문에 실제에 남은 테스트가 가짜로 간다.
3. matrix 테스트는 **git 동작이 다른 변형만** 실제 저장소로 돌고, 엔진 쪽 축(재시작 지점이 아닌 mode·retry·경로 분류·본문 형식·race 횟수)의 나머지 변형은 가짜로 돈다.
4. gitops의 budget 검증 표는 순수 함수(`parseMergeBudget`) 단위 테스트로 옮기고, 실제 병합은 한쪽당 하나만 남긴다. 나머지 직렬 matrix는 서로 다른 저장소를 쓰므로 subtest를 병렬로 돈다.
5. 엔진은 main upstream 이름을 처음 성공한 값으로 기억한다.
6. 테스트 삭제는 허용한다 (사용자 2026-10-12: "테스트 안 지우고 개선만 한 게 문제"). 단 지우는 변형의 단언은 남는 변형(가짜 포함)에 그대로 있어야 한다.

## 1. gitops budget 표를 단위 테스트로 (`gitops-budget-table`, 테스트만)

1. `TestMergeBudgetInvalidLeavesConflict`(`core/gitops/budget_merge_test.go:104`)의 잘못된 budget 10종 × ours/theirs 20 subtest를 다음으로 바꾼다.
   - `TestParseMergeBudgetRejectsInvalid`: 같은 10종을 `parseMergeBudget`에 넣어 각각 오류인지 표로 확인한다 (저장소 없음).
   - `TestMergeBudgetInvalidLeavesConflict`: 실제 저장소 병합은 `ours`와 `theirs`에 하나씩(지금 첫 항목 `"extra": 1`), 두 subtest만 남긴다. 단언(충돌 파일 목록, `MergeHead`, `ResolveBudgetConflict`가 풀지 않고 파일 그대로, `ConflictFiles`)은 그대로다.
2. 다음 테스트의 subtest에 `t.Parallel()`을 넣는다. 각 subtest가 자기 `repository(t)`/`budgetBranches`를 만들고 package 전역 상태를 바꾸지 않는 것을 implementer가 확인한다 (전역 hook을 바꾸는 subtest는 직렬로 두고 PR에 이유를 적는다): `TestBudgetInterruptedWriteStaysOutsideCapture`, `TestMergeResolvesBudgetConflictByMax`, `TestCaptureBudgetMessageKeepsInputs`, `TestMergeBudgetIOFailureKeepsCause`, `TestInterruptedDeletionRejectsReusedLocations`, `TestRemoveWorktreeAfterInterruptedDeletion`, `TestGitMergeHeadReportsConflicts`, `TestWorktreeAddRejectsCancelledAndInvalidInput`.

**완료 조건.** gate exit 0. 테스트 이름 `TestParseMergeBudgetRejectsInvalid` 존재, `TestMergeBudgetInvalidLeavesConflict`의 subtest가 2개. 변경 허용 경로: `core/gitops/` (`_test.go`만 고친다. production 파일 변경은 범위 위반), `theora.budget.json`(§3.1 예산을 측정값으로 올릴 때만, touches 아님). touches: `core/gitops/budget_merge_test.go`. deps: 없음.

## 2. main upstream 이름을 기억한다 (`main-remote-cache`, production)

1. `Engine`에 `remote struct{ mu sync.Mutex; name string }`을 둔다. `mainRemote`는 `name`이 있으면 그 값을 돌려주고, 없으면 지금처럼 `Upstream`을 부른 뒤 **성공하고 `ok`일 때만** 기억한다 (오류·upstream 없음은 기억하지 않아 다음 호출이 다시 묻는다).
2. 엔진 프로세스가 도는 동안 upstream 설정을 바꾸면 엔진 재시작 뒤에 반영된다. 이 한 줄을 `docs/core/design/09-git.md`의 프로젝트 저장소 요건 항목(main의 upstream이 있다) 뒤에 적는다.
3. `RemoteHead`는 기억하지 않는다 (remote-tracking 값은 fetch로 움직인다).

**완료 조건.** `TestMainRemoteRemembered`(새 `core/engine/goal_branch_test.go` 또는 기존 파일): 가짜 Git에서 `goalHead`를 세 번 부르면 `Upstream` 호출 기록이 1이고 `RemoteHead`는 3; 첫 `Upstream`이 오류면 둘째 호출이 다시 `Upstream`을 부른다. 기존 테스트 통과. gate exit 0. 변경 허용 경로: `core/engine/goal_branch.go`, `core/engine/types.go`(Engine struct), `core/engine/goal_branch_test.go`, `docs/core/design/09-git.md`, `theora.budget.json`(§3.1 예산을 측정값으로 올릴 때만, touches 아님). touches: `core/engine/goal_branch.go`. deps: 없음.

## 3. 가짜 Git의 stub을 채운다 (`fake-git-more`, 테스트만)

`core/engine/fake_git_test.go`의 stub 다섯과 `FastForwardTask`에 실제 의미를 준다. 각 항목마다 `core/engine/fake_git_contract_test.go`에 시나리오를 더해 가짜와 실제 `RepoGit`에 돌리고 같은 관찰을 비교한다 (fake-git-tests 3-2와 같은 방식).

1. **충돌 표식 (`MergeHead`만).** `MergeHead`(Task worktree)가 충돌로 판정한 파일은 디렉터리에 git과 같은 꼴로 쓴다: `<<<<<<< HEAD\n<ours>=======\n<theirs>>>>>>>> <label>\n` (label은 계약 테스트로 실제와 맞춘다; 비교는 표식 줄의 유무와 양쪽 내용 순서로 한다). integration `Merge`는 바꾸지 않는다: 실제 `abortMerge`(`core/gitops/integration.go:74`)가 원래 tree로 되돌리고 pending을 지우며, 기존 `contractConflict`(`fake_git_contract_test.go:306`)가 이것을 검사한다. 계약: 같은 파일을 서로 다르게 바꾼 두 branch를 `MergeHead` → 디렉터리 파일에 `<<<<<<<`·`=======`·`>>>>>>>` 줄이 있고 양쪽 내용이 그 순서로 있다.
2. **`ResolveBudgetConflict`.** 충돌 파일이 `theora.budget.json` 하나면(다른 충돌 파일이 있으면 그것은 그대로 두고 budget만) 양쪽 commit의 budget JSON을 읽어 키마다 큰 값으로 쓰고, 그 파일을 충돌 목록에서 빼고 `true`를 돌려준다. 어느 쪽이든 형식이 잘못되면(키 집합이 다르거나 정수가 아니거나 1 미만) 파일을 그대로 두고 `false`. 정확한 검증 규칙은 `gitops.parseMergeBudget`과 같아야 하며, 계약 테스트가 유효 1종·무효 1종으로 묶는다.
3. **`Salvage(path, base, patch)`** (실제 `core/gitops/changes.go:80-103`). `patch` 경로에 worktree 디렉터리와 `base` commit 파일의 차이를 쓰고 **patch 파일의 바이트 수**를 돌려준다. 차이가 없으면 빈 파일을 만들고 0. 내용 형식은 git diff가 아니어도 된다. 계약: 두 backend 모두 차이 있음 → 파일 있고 반환값 > 0이며 반환값 = 파일 크기; 차이 없음 → 빈 파일과 0.
4. **`UpstreamLog(from, to)`** (실제 `core/gitops/merge_head.go:73`: `git log --oneline --abbrev=12 -n 50 from..to`). `to`에서 닿고 `from`에서 닿지 않는 commit 전부(두 parent 모두 따라간다)를 실제와 같은 순서(commit 시각 역순; 가짜는 생성 순서 역순)로 최대 50개, 줄마다 `<id 앞 12자> <메시지 첫 줄>`로 돌려준다. 없으면 nil. 가짜 commit에 `message`를 둔다 (`Capture`의 message, 테스트 접근자 `f.commit`은 빈 문자열 또는 인자). 계약: 병합 commit이 낀 이력에서 두 backend의 줄 수와 메시지 부분이 같다 (id 부분은 12자 16진수인지만 본다).
5. **설계 메서드** (실제: `core/gitops/goal_branch.go:40-130`). `PrepareGoalDesign(start)`는 `start` commit을 head로 하는 detached integration worktree(실제 디렉터리, 파일은 그 commit의 것)를 만들고 경로를 돌려준다 (이미 있으면 지우고 다시). `CommitGoalDesign(worktree, goal, body)`는 goal id를 실제와 같이 검사하고, 그 worktree에 `docs/design/<goal>.md`를 `body`(CRLF→LF)로 쓰고 parent=worktree head, 메시지 `Design <goal>\n\nDesign-Hash: <sha256(body) hex>`인 commit을 만들어 worktree head를 옮기고 id를 돌려준다 (branch는 옮기지 않는다; 실제도 detached worktree에 commit하고 push는 엔진이 한다). `LatestDesignHash(goal, head)`는 `head`의 조상 중 메시지 첫 줄이 정확히 `Design <goal>`인 가장 최근 commit의 `Design-Hash:` 값을, 없으면 `""`를 돌려준다. 가짜 commit에 `message`를 둔다(4항과 공유).
6. **`FastForwardTask`** (실제 `core/gitops/task_forward.go:20-45`). 지금 가짜는 checkout에 넘겨 이미 옮겨진 HEAD를 거절한다 (`fake_git_test.go:811`). 실제처럼: `commit`이 worktree head의 조상이거나 같으면 파일을 건드리지 않고 성공(재시작 뒤 같은 호출, head 뒤에 dirty 편집이 있어도), head가 `previous`가 아니면 오류, 아니면 ff로 head와 파일을 옮긴다. `FastForwardCheckout`의 더 엄격한 검사는 그대로 둔다. 이것이 "가짜 merged continuation에서 실패" 묶음의 원인이다 (r1 리뷰). 계약: 같은 호출 두 번, dirty 편집이 있는 후손 head, 관계없는 head 거절.
7. **파일 나누기.** `fake_git_test.go`는 이미 논리 899줄로 900줄 상한(`internal/structurecheck/metrics.go:18`)에 닿았다. 이 Task가 책임별로 나눈다: 병합·충돌·budget은 새 `fake_git_merge_test.go`, 설계 commit·`UpstreamLog`·`Salvage`는 새 `fake_git_history_test.go`. 계약 시나리오도 `fake_git_contract_test.go`가 상한에 닿으면 새 `fake_git_contract_more_test.go`에 둔다.
8. 이 Task는 기존 테스트를 옮기지 않는다.

**완료 조건.** `TestFakeGitContract`에 위 여섯의 시나리오가 fake·real 두 변형으로 통과. gate exit 0 (structurecheck 포함). 변경 허용 경로: `core/engine/fake_git_test.go`, `core/engine/fake_git_contract_test.go`, 새 `core/engine/fake_git_merge_test.go`, 새 `core/engine/fake_git_history_test.go`, 새 `core/engine/fake_git_contract_more_test.go`, `theora.budget.json`(§3.1 예산을 측정값으로 올릴 때만, touches 아님). touches: `core/engine/fake_git_test.go`, `core/engine/fake_git_contract_test.go`. deps: 없음.

## 4. 실제 git 테스트를 줄인다 (`real-git-trim`, 테스트만)

1. **stub 때문에 남은 묶음을 가짜로.** `real_git_cases_test.go`의 다음 묶음의 테스트를 `newFixture`(가짜)로 옮긴다: "Budget merge content/resolution"(5), "Conflict markers, Git checkpoint commits or upstream log"(6), "Design publication/content/history"(7), "Salvage patch content/availability"(3), "Fails with fake merged continuation"(5). 가짜에서도 실패하면 원인을 보고, 3절의 가짜 의미가 실제와 다르면 3절 범위의 수정이므로 이 Task에서 `fake_git_test.go`를 고칠 수 있다(계약 테스트가 함께 통과해야 한다). git 결과 자체(표식 줄 내용, budget 파일 바이트)를 단언하는 테스트는 실제에 남기고 묶음의 이유를 새로 적는다.
2. **필수 matrix의 변형을 줄인다.** 아래 표의 테스트는 "실제" 열의 변형만 `newGitFixture`로 돌고 나머지 변형은 가짜로 돈다 (같은 helper에 fixture 생성 함수를 인자로 넘긴다). 가짜에서 실패하는 변형은 실제에 두고 PR에 이유를 적는다.

| 테스트 | 변형 | 실제로 남는 것 | 근거 |
|---|---|---|---|
| `TestE2EGoalReviewFindingsFixedInRounds` | retry false·true | false | retry는 `MaxFixRounds` 축이다 |
| `TestRebuildTriggersOnCoreChange` | 경로 5 + 실패 2 | `core/change.go`, `build failure` | 경로 분류는 `BuildChanged`(가짜 구현 있음) |
| `TestE2EDesignCommittedOnRegistration` | 본문 3 | `"Design A\r\n"` | 줄끝 정규화가 실제 commit에 닿는 경우 하나 |
| `TestE2EMergeRetriesWhenRemoteMainMoved` | race 1·3·4 | 1 | 횟수는 엔진 재시도 축 |
| `TestE2EMergeAckLostOnLastTry` | mode 4 | `accepted` | push ack 결과는 `PushCommit` 실패 주입으로 가짜가 낸다 |
| `TestCaptureConflictKeepsReviewDispositions` | kind 2 × mode 4 | kind마다 `live` | mode는 재시작 경로의 엔진 축 |
| `TestMergedContinueKeepsReviewDispositions` | mode 4 | `live` | 같음 |
| `TestRestartAfterMergedGateContinue` | mode 3 | `merge boundary`, `requested` | `requested`는 재시작 전에 Task worktree를 옮긴다 (`merge_continue_test.go:189`); `before request`만 가짜 |
| `TestSettingsReloadBabysitter` | 4 | 바꾸지 않음 | watchTrace가 git을 실행한다 |

   재시작 **지점**(`before_note`·`before_merge`·`conflict`·`clean`, inherit의 `cut`, `TestConflictRoundRestoresAfterRestart`의 point 등)은 그 지점의 디스크 git 상태가 검사 대상이므로 줄이지 않는다.
3. `TestRealGitFixtureCount`의 상한을 측정값으로 내리고(1항 26개 중 2항 표로 변형을 남기는 4개를 빼면 최선 75), 분류 표를 갱신한다. 변형만 가짜로 옮긴 테스트는 함수 이름이 계속 실제에 닿으므로 상한에서 빠지지 않는다; 대신 새 `TestRealGitVariants`가 2항 표의 테스트마다 실제로 도는 변형 이름을 helper 표에서 읽어 표와 같은지 확인한다 (변형을 다시 늘리면 실패).

**완료 조건.** 1·2항 이동과 3항 상한. 옮긴 테스트의 단언은 그대로. gate exit 0. PR에 `go test ./core/engine -count=1 -json`의 leaf 합(실제·가짜 묶음별)을 전후로 적는다. 변경 허용 경로: `core/engine/` (`_test.go`만 고친다), `theora.budget.json`(§3.1 예산을 측정값으로 올릴 때만, touches 아님). touches: `core/engine/real_git_cases_test.go`, `core/engine/real_git_count_test.go`, `core/engine/fake_git_test.go`. deps: `fake-git-more`.

## 5. 기대와 측정

| | 지금 (dbee65e4) | Goal 뒤 기대 |
|---|---|---|
| 실제 git에 닿는 engine 테스트 (AST) | 97 | 80 이하 (최선 75) |
| `go test ./core/engine` leaf 합 | 2,278 s | 1,300 s 이하 |
| `go test ./core/engine` git 프로세스 (shim) | 25,563 | 13,000 이하 |
| `core/gitops` wall (gate 안, 단독) | 151 s | 50 s 이하 |
| `core/engine` wall (gate 안, 단독) | 182 s | 100 s 이하 |
| gate 전체 wall (전 패키지, 단독) | 187 s | 120 s 이하 |

착륙 뒤 운영 세션이 `.theora/evidence/gate-tests-20261013/`과 같은 방법(엔진이 쉬는 동안, `TMP=.theora\tmp`, 전 패키지 gate 단계별 시간과 `go test ./core/engine` shim; shim은 gate 자식의 env 허용 목록 때문에 기본 경로를 내장한 판을 쓴다)으로 재서 이 절에 적는다. 그 뒤 gate 동시 실행 상한이 필요한지 정한다.

## 6. 하지 않는 것

- gate 동시 실행 상한 (`.theora/drafts/gate-cap.md`, 5절 측정 뒤).
- `worktree list`(2,310회)·`rev-parse HEAD`·branch head 조회의 일반 캐시. 2절은 엔진 수명 동안 변하지 않는 upstream 이름만 기억한다.
- 재시작 지점·inherit 이동 단계 테스트의 축소. 그 지점의 디스크 상태가 검사 대상이다.
- `TestGitStuckCommandReleasesLock`(12.7 s) 등 gitops의 고정 대기. 직렬 경로에서 빠지면 wall에 닿지 않는다.
- `cmd/theora`(27 s)·`core/agent`(18 s).
- GOCACHE 위치. 운영 세션이 `Theora UI.cmd`에서 `.theora\gocache`로 옮겼다 (2026-10-13, 저장소 밖).

## 7. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `gitops-budget-table` | 테스트 | 0 | — |
| `main-remote-cache` | 엔진 | 약 15 | — |
| `fake-git-more` | 테스트 | 0 | — |
| `real-git-trim` | 테스트 | 0 | `fake-git-more` |
| `goal-review` | (엔진이 붙인다) | | 전부 |

- `gitops-budget-table` brief — 왜: gitops 패키지 wall 151 s 중 107 s가 잘못된 budget 20종을 실제 저장소로 하나씩 병합하는 직렬 테스트다. 무엇을: 검증 표는 `parseMergeBudget` 단위 테스트로, 실제 병합은 양쪽 하나씩만 남기고, 나머지 직렬 matrix는 병렬로 돈다. 어떻게: `_test.go`만 고친다.
- `main-remote-cache` brief — 왜: 엔진의 git 호출 34%가 `goalHead`마다 main upstream 이름을 다시 묻는 것이다 (운영 tick도 같다). 무엇을: 처음 성공한 upstream 이름을 Engine이 기억한다. 어떻게: `mainRemote`에 mutex로 지키는 값 하나, 실패는 기억하지 않는다.
- `fake-git-more` brief — 왜: 가짜 Git의 stub 다섯과 `FastForwardTask` 차이 때문에 26개 테스트가 실제 git에 남아 있다. 무엇을: 충돌 표식·budget 자동 해결·Salvage·UpstreamLog·설계 commit·FastForwardTask를 실제와 같은 의미로 구현한다. 어떻게: 항목마다 계약 시나리오로 실제 `gitops.Repo`와 묶고, 900줄 상한 때문에 파일을 책임별로 나눈다.
- `real-git-trim` brief — 왜: engine 테스트 시간의 95%가 실제 git 테스트다. 무엇을: stub 때문에 남은 묶음을 가짜로 옮기고 필수 matrix는 git 동작이 다른 변형만 실제로 돈다. 어떻게: 같은 helper에 fixture 생성 함수를 넘기고, 실제 변형 목록을 `TestRealGitVariants`가 지킨다.
