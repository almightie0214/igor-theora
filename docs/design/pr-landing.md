# 보호된 main에도 PR로 착륙한다 (pr-landing)

프로젝트 설정 `project.landing`을 `"pr"`로 두면 엔진은 검증한 Task 병합 commit을 main에 직접 push하지 않는다. 그 commit을 Task 브랜치 이름의 원격 브랜치에 올리고, `gh`로 PR을 열고, auto-merge를 건다. Task는 GitHub이 그 PR을 병합해 결과가 fetch한 main에 들어간 뒤에야 done이 된다. 설계 발행도 PR로 한다. 설정을 두지 않으면 지금처럼 직접 push한다.

## 0. 결과

사용자 요청(2026-10-25): 추가할 기능 후보 중 1·2·3(되돌리기·착륙 뒤 사용 확인·PR 착륙 모드)에 "1,2,3 진행하는게 좋겠다." PR 착륙 모드의 병합 주체는 질문에 "GitHub auto-merge"를 골랐다. 그 선택지의 설명은 "Theora가 gate·리뷰 PASS 뒤 PR을 열고 auto-merge를 겁니다. 원격 CI와 보호 규칙을 통과하면 GitHub이 병합하고, 그때 Task가 done이 됩니다."였다.

관측(2026-10-25, origin/main e3a2c3c4, 확인 명령은 4c8fb506에서 다시 실행):

- 엔진의 main 게시는 `publishMain` 하나다. Task 병합(`publishMerge` → `publishMain`)과 설계 발행(`publishGoalDesign` → `publishMain`)이 모두 upstream main에 non-force push한다. 필수 PR·필수 검사로 main을 보호한 저장소에서는 이 push가 거부된다. Task 병합은 네 번 시도 뒤 `merge_raced`로 attempt를 소모하고, 설계 발행은 1분마다 실패를 반복한다. 그래서 그런 저장소의 Goal은 끝까지 갈 수 없다.
- `gitops.GitHub`에는 issue 호출(`CreateIssue`·`EditIssue`·`CommentIssue`·`CloseIssue`)만 있다. 엔진의 게시 완료는 곧 push 성공이며, 비동기 병합을 기다리는 경로가 없다.
- gh 2.94를 cli/cli 소스에서 확인했다.
  - `pkg/cmd/pr/merge/merge.go`(`NewMergeContext`·`isImmediatelyMergeable`·`mergeRun`)와 `http.go`(`mergePullRequest`)
    - `gh pr merge --auto`는 필수 검사가 아직 통과하지 않은 PR에 auto-merge를 건다.
    - 이미 바로 병합할 수 있는 PR(`CLEAN`·`HAS_HOOKS`·`UNSTABLE`)이면 auto-merge 없이 바로 병합한다.
    - `--match-head-commit`은 API의 `expectedHeadOid`로 PR head만 고정한다. base는 고정하지 않는다.
    - merge queue에 든 PR에는 `--disable-auto`가 끄기 API 없이 성공한다.
  - `pkg/cmd/pr/checks/checks.go`는 `--json`일 때 exit code 판정 전에 출력하고 끝나므로, 상태는 `bucket`으로 읽는다.
- 저장소의 auto-merge 허용 여부는 `gh repo view --json` 필드에 없다. 예로 board-game 저장소의 `gh api repos/{owner}/{repo}`는 `allow_auto_merge: false`이고, 비공개 무료 저장소라 branch protection API가 403이다.
- gh 호출은 저장소를 지정하지 않아 gh 기본 저장소·`GH_REPO`를 따른다. Git push는 원격의 push URL을 따른다. 둘이 같은 저장소라는 보장이 없다.

결과:

1. **설정과 대상.** `project.landing`은 `"push"`(기본, 지금 동작)와 `"pr"`만 받는다. `"pr"`이면 PR 호출은 upstream 원격의 단일 주소에서 구한 `HOST/OWNER/REPO`를 `--repo`로 지정한다. 다음 경우 그 프로젝트는 엔진 호스트에 참가하지 못한다(맡지 못함).
   - upstream이 없거나 `gh auth status`가 실패한 경우
   - 원격의 조회 주소와 push 주소가 하나로 같지 않은 경우
   - 그 주소를 GitHub 저장소로 해석하지 못한 경우

   PR 모드는 직접 push로 물러나지 않는다.
2. **착륙의 판정 주체.** PR 모드에서 main에 무엇이 들어갈지는 저장소 보호 규칙(필수 검사, "Require branches to be up to date")과 GitHub auto-merge가 정한다. 사용자가 고른 대로다. Theora는 후보 gate·독립 리뷰·병합 tree gate를 거친 commit만 PR head로 올린다. 보호 규칙이 없는 저장소에서는 GitHub이 그 PR을 바로 병합하며, 그 사이 main이 움직였다면 Theora가 검사하지 않은 조합이 들어갈 수 있다. 이는 그 저장소의 정책이다.
3. **Task 착륙.**
   - 병합 tree 검사까지는 지금과 같은 N을 만든다(§4.3-6-1·-2).
   - N을 Task 브랜치 이름의 원격 브랜치에 non-force push하고, PR을 열거나 이어 쓰고, `--auto --merge --match-head-commit <N>`으로 auto-merge를 건다.
   - 그다음 merge run은 merge mutex를 놓고 30초마다 PR을 확인한다.
   - PR이 검증한 head로 병합되어 그 결과가 fetch한 main에 들어가면, 기존 결과 저장 → done 순서로 끝난다.
4. **한 Task 브랜치에 게시 가능한 PR은 늘 하나이고, auto-merge는 기다리는 merge run이 있을 때만 걸려 있다.**
   - 재게시는 같은 브랜치·같은 PR을 갱신한다. GitHub은 같은 head·base의 열린 PR을 하나만 허용한다. 새 PR은 이 attempt의 이전 PR이 병합되지 않은 채 닫혔음이 확정됐을 때만 연다.
   - merge run이 기다림을 성공 밖의 결과로 떠나면, 결과를 기록하기 전에 그 PR의 auto-merge를 끄고 꺼짐 또는 병합을 확인한다. 그런 결과는 정지, 교체·엔진 끄기의 취소, fix round, 질문, 소모 실패다. 그래서 끝나거나 멈춘 attempt의 PR이 나중에 스스로 착륙하지 않는다.
   - done으로 가는 모든 경로는 같은 판정(`pullLanded`)을 지나며, 그 판정이 "이 브랜치에 auto-merge가 걸린 열린 PR 없음"을 확인한다.
   - PR은 열린 채 남아 다음 게시가 이어 쓴다.
5. **원격 필수 검사 실패**는 병합 tree gate 실패와 같은 fix round로 간다(§4.8). 로컬 gate 정의가 없어도 같다. round 수와 상한, 무변경 submit의 처리는 그 round의 기존 규칙 그대로다. 원격 검사를 다시 돌리는 별도 동작은 없다.
6. **main 이동·PR 충돌**(`BEHIND`·`DIRTY`)은 새 게시 단계다. 새 head에 다시 병합하고 병합 tree gate를 거친 뒤, 같은 PR 브랜치에 앞 브랜치 head의 후손 commit을 올린다. 충돌은 기존 충돌 round다.
7. **저장소 거부**(PR 생성·auto-merge 요청 실패, 기다리던 PR이 병합 없이 닫힘)는 Task를 엔진 질문의 `needs_input`으로 막는다. 답하면 같은 attempt의 merge를 다시 연다. 사람이 PR 브랜치에 commit을 더해 병합한 경우(검증 commit의 후손이 병합됨)는 게시로 받고 더해진 commit을 WARN·note로 남긴다. 그 commit의 검사는 결과 2대로 저장소 규칙이 맡는다.
8. **설계 발행**은 `theora/design/<goal>` 브랜치의 PR로 한다. 설계 발행은 기다리는 주체가 없으므로 auto-merge를 걸지 않는다. 1분마다의 발행 재시도에서, 그 PR이 등록 설계의 현재 hash를 담고 GitHub이 병합 가능하다고 보고할 때만 병합을 요청한다. 그 hash가 fetch한 main에 들어간 뒤에만 `design_published`를 기록한다.
9. **admission은 표식이 아니라 main을 본다.** 두 모드 모두, Task admission과 Goal review 시작은 통합 head의 실제 최근 `Design-Hash`가 등록 설계 hash와 같을 때만 진행한다. `design_published`는 발행 재시도를 건너뛰는 캐시로만 남는다. 그래서 보낸 게시의 결과를 확인하기 전에 엔진이 멈추고 등록 설계가 되돌려져도, main에 실제로 들어간 판본이 admission을 정한다.

확인:

- 리뷰 전 필수 검사는 아래 명령이다. 설계자가 origin/main에서 그대로 실행해 모두 exit 0을 확인했다(아직 없는 Test 이름은 `ok … [no tests to run]`). 각 Task가 자기 행을 더한다.
  - `go test ./core/gitops -run '^(TestHostingCommands|TestRefPublication|TestGitSafety)$' -count=1`
  - `go test ./core/engine -run '^(TestPullLanding|TestTaskMerge|TestGoalDesignPublication|TestFakeGitContract|TestTaskStop)$' -count=1`
  - `go test ./core/config -run '^TestConfigParsing$' -count=1`
  - `go test ./cmd/theora -run '^TestEngineParent$/^hostingGitCases$' -count=1`
- 테스트는 가짜 Git(`fakeGitBound`)과 가짜 PR 호출·주입 Clock으로 한다. 실제 GitHub은 부르지 않는다. 전체 검사는 gate가 한다.
- **착륙 뒤 운영 관찰(운영자 담당, 미실행).** 사람이 고른 시험 저장소 하나에서 한다.
  - 준비: 저장소 설정의 "Allow auto-merge"·"Allow merge commits"·"Automatically delete head branches"와 main 보호 규칙(필수 검사 하나, "Require branches to be up to date")을 켠다. merge queue는 끈다. `project.landing: "pr"`로 그 프로젝트를 엔진에 다시 참가시킨다.
  - 확인할 것:
    1. 작은 Goal 하나가 설계 PR → Task PR → auto-merge → done으로 간다.
    2. 필수 검사를 일부러 실패시키면 fix round로 가고 PR의 auto-merge가 꺼진다.
    3. "Allow auto-merge"를 끈 저장소에서, 필수 검사가 아직 대기 중인 PR이 needs_input 질문을 만든다.
    4. 기다리는 Task를 정지하면 auto-merge가 꺼지고 PR은 열린 채 남는다.
  - 결과는 `.theora/evidence/pr-landing/`에 남긴다.

## 1. 부족한 것

- **게시 종류 하나.** `publishMain`은 push와 엔진 ref CAS만 안다. PR을 열고 원격 병합을 판정하는 게시가 없다.
- **PR 호출과 대상 저장소.** `gitops.GitHub`에 PR 목록·생성·auto-merge 걸기·끄기·병합·상태·필수 검사·실패 로그·검사 재실행 호출이 없다. `run`의 번호 검사(셋째 인자 양수, `list`·`create` 제외)는 PR 번호와 Actions run id에 맞는다. 호출 대상 저장소를 push 대상에 묶는 값이 없다.
- **PR 브랜치의 non-force 갱신.** 다시 게시할 때 만드는 새 N은 앞서 PR 브랜치에 올린 commit의 후손이 아니다. 엔진 Git 경계는 force push를 허용하지 않는다(`GitSafety`: `push -- remote refspec`만 허용). "트리는 새 N, 부모는 새 N과 앞 브랜치 head"인 commit이 필요하다.
- **게시 권한의 수명.** 지금의 게시는 merge mutex 안의 짧은 동기 단계이며, worker가 끝나면 게시도 끝난다. 원격 auto-merge는 worker가 끝나도 살아 있다. 그래서 정지·소모·질문 뒤에도 PR이 착륙할 수 있다. 또 mutex 사용처(설계 발행·curator `writeDigest`·정지 확인 `checkStoppedPublication`·Tick)는 모두 짧은 대기를 가정한다.
- **게시 판정 하나.** 포함 판정(`finishPublished`, 정지 확인, `mergeLocked`의 지연 확인)은 "기록된 commit이 main의 조상인가"만 본다. PR 모드에서는 이것이 틀린다. squash 병합을 알아보지 못하고, 검증한 N 위에 사람이 얹은 미검증 commit이 병합돼도 N이 조상이라 성공으로 본다.
- **게시 의도의 코드 후보.** `merge_validated{head,commit}`에는 Budget commit을 뺀 코드 commit이 없다. `budgetCodeCommit`은 메모리 필드라 재진입하면 사라진다(`commitLineBudget`·`mergedGate`).
- **원격 검사 결과 전달.** 병합 tree fix round의 continuation은 `mergedGate`의 defer 안에서만 만들어진다. 그 함수는 gate 정의가 없으면 먼저 성공으로 반환한다.
- **merge stage의 질문.** DESIGN §4.4는 "엔진은 merge needs_input을 만들지 않는다"이다. 답 진입(`answeredImplement`)은 implement stage만 받는다. `mergeResult`에는 질문 필드가 없어 Maestro packet(`maestroFailure`)이 질문을 읽지 못한다.
- **설계 발행.** `publishGoalDesign`은 직접 push만 한다.
- **설정.** `project.landing` 키가 없다. hosting은 upstream·gh 인증으로 켜고 끄기만 한다(`runHosting`).

## 2. 설계

### 2.1 설정과 참가

- `core/config`의 `Project`에 `Landing string`(`json:"landing"`)을 둔다. 빈 값·생략은 `"push"`로 읽고, `"push"`·`"pr"` 밖의 값과 null은 설정 오류(exit 2)다. `project add`는 이 키를 쓰지 않는다.
- `cmd/theora`의 `runHosting`은 `"pr"`이면 다음을 확인한다.
  - hosting이 켜졌는지(upstream 있음·gh 인증 성공)
  - `gitops.Repo.GitHubRepo(upstream)`이 값을 돌려주는지
  - 실패하면 `runConfigurationFault` `errRunLandingHosting`이다. 이유 표시와 참가 실패 격리는 기존 `runConfigurationError` 경로다.
- `GitHubRepo(remote)`는 `remote get-url --all <remote>`와 `remote get-url --push --all <remote>`가 각각 한 줄이고 서로 같을 때만 그 주소를 `HOST/OWNER/REPO`로 바꾼다. 받는 형식은 `https://`·`ssh://`·`git@host:owner/repo`이고, 끝의 `.git`은 뗀다. 그래서 fetch·ls-remote·push·gh가 같은 저장소를 본다.
- `assembleProjectDeps`는 `"pr"`이면 `Deps.Pulls`에 `gitops.GitHub{ProjectPath, Repo}`를 넣는다. `GitHub.run`은 `Repo`가 있으면 하위 명령 뒤에 `--repo <Repo>`를 붙인다. issue 사본용 `Deps.Hosting`과 `goal_issue.go`의 등록 경로는 `Repo` 없이 지금 그대로다.
- 엔진은 `Deps.Pulls == nil`이면 지금 그대로다. 프로젝트 설정은 참가 때 읽으므로 바꾼 뒤에는 그 프로젝트 엔진을 끄고 켠다(§11.6).

### 2.2 PR 게시 단계: `openPull`

Task 착륙과 설계 발행이 같이 쓰는 엔진 함수 하나다. 입력은 원격 브랜치 이름, 올릴 commit X, 제목, 본문이다. 호출자는 merge mutex를 쥔 짧은 단계 안에서 부른다.

1. `RemoteBranchHead(remote, branch)`(`git ls-remote -- <remote> refs/heads/<branch>`)로 그 브랜치 head B를 읽는다.
2. B가 있고, X와 다르고, X의 조상이 아니면 X를 `JoinCommit(X, B)`로 바꾼다. `JoinCommit`은 트리가 X와 같고 부모가 X·B인 commit이다. 트리가 같으므로 X의 gate 결과가 그대로 적용된다. B가 로컬에 없으면 `Fetch(remote, branch)` 뒤 다시 본다.
3. 호출자가 게시 의도를 기록한 뒤 `PushCommit(remote, X, branch)`로 non-force push한다. B가 X이면 push하지 않는다.
4. `PullsForBranch(project.branch, branch)`로 그 브랜치의 PR을 찾는다. 호출은 `gh pr list --repo <Repo> --base <project.branch> --head <branch> --state all --limit 100 --json number,url,state,headRefOid,mergeCommit,mergeStateStatus,autoMergeRequest,isCrossRepository`이며, 같은 저장소(`isCrossRepository` 거짓)인 PR만 쓴다.
   - **완전한 목록만 부재를 확정한다.** gh는 생성 시각 내림차순으로 `--limit`개에서 멈추고 전체 개수를 알려 주지 않는다. 그래서 돌려받은 개수가 `--limit`과 같으면 목록이 잘렸을 수 있다. 이때 "병합된 PR 없음"·"걸린 열린 PR 없음"·"열린 PR 없음"을 확정하지 않고 판정 오류(2.3의 불명확 경로)로 돌려준다. 새 PR도 열지 않는다.
   - 한 브랜치의 PR은 attempt·질문 답마다 하나씩만 늘므로 보통 100개에 닿지 않는다. 닿으면 운영자가 그 브랜치의 오래된 PR을 정리한다. 이 경계는 `--limit` 값이 아니라 "잘렸을 수 있는 목록으로 부재를 확정하지 않는다"는 규칙이다. 열린 PR이 없으면, 이 attempt의 PR(아래 2.3) 중 `MERGED`가 있는지 먼저 본다. 있으면 새 PR을 열지 않고 호출자에게 "판정으로 돌아감"을 돌려준다. 없을 때만 `gh pr create --base <project.branch> --head <branch> --title <제목> --body-file <본문>`으로 연다. 그래서 한 브랜치에 게시 가능한 PR은 늘 하나다.

이 브랜치는 Theora 소유다. 사람이 PR 브랜치에 push한 commit은 다음 게시의 B가 되어 이력에는 남지만, 트리는 Theora의 X로 덮인다. 사람의 수정 요청은 `task tell`로 한다.

### 2.3 게시 판정 하나: `pullLanded`

PR로 보낸 게시의 "게시됐는가"는 게시 의도와 그 브랜치의 PR 목록으로 판정한다. 기다림, 재진입, `mergeLocked`의 지연 확인, 정지 확인(`checkStoppedPublication`)이 모두 이 함수를 쓴다.

- **게시 의도가 게시를 정의한다.** 외부 효과(push) 전에 쓰는 `merge_validated`에 게시 종류와 대상을 함께 적는다: `merge_validated{head, commit, code, pull:{repo, base, branch}}`. `pull`이 없으면 직접 게시다.
  - 판정 방식은 지금 설정이나 나중에 쓰는 note가 아니라 이 의도를 따른다. `pull`이 있는 기록은 PR 판정, 없는 기록은 지금의 조상 판정이다. 그래서 push 모드에서 결과 저장 전에 멈춘 게시를 남긴 채 `"pr"`로 바꿔도 그 기록은 지금처럼 판정되며, PR을 연 직후 멈춘 게시도 PR 판정을 받는다.
  - PR 번호는 기록하지 않는다. 판정 때마다 의도의 `repo`·`base`·`branch`로 `PullsForBranch`를 읽는다.
  - 의도의 `repo`가 지금 `Deps.Pulls.Repo`와 다르거나 `Deps.Pulls`가 없으면, 그 기록에 대한 gh 호출(조회·끄기·걸기)을 하지 않고 판정 오류로 돌려준다. 그래서 원격 주소를 바꾼 뒤에도 다른 저장소의 같은 번호 PR을 건드리지 않는다. 오류는 아래의 게시 불명확 경로다. 운영 안내(§11)에 "PR을 기다리는 Task가 있으면 `landing`이나 원격 주소를 바꾸지 않는다"를 적는다.
- **이 attempt의 PR.** 그 브랜치의 PR 중 head(`headRefOid`)가 이 attempt의 기록 commit이거나 그 후손인 것만 이 attempt의 PR이다.
  - head가 기록 commit이 아니면, 조상 판정 전에 `pullHead(pr)`로 그 객체를 확보한다. `pullHead`는 로컬에 객체가 없을 때 `FetchPullHead(remote, n)`(`git fetch -- <remote> refs/pull/<n>/head`)로 받는다. GitHub이 돌려준 head OID를 로컬 git에 넘기는 모든 자리(이 판정, 2.8의 설계 PR hash 조회)는 이 함수를 지난다. GitHub은 PR head를 `refs/pull/<n>/head`로 PR이 닫히거나 브랜치가 지워진 뒤에도 남긴다. 그래서 사람이 더한 commit을 엔진이 받기 전에 squash 병합되고 브랜치가 지워진 경우도 판정된다.
  - 받기 실패는 판정 오류(아래 불명확 경로)다. 같은 run에서 이미 받은 head는 다시 받지 않는다.
  - retry로 같은 브랜치 이름이 다시 쓰여도, 이전 attempt의 PR head는 이 attempt 기록의 후손이 아니므로 섞이지 않는다.
- **결과**: 게시·미병합 둘과 오류다.
  - **게시**: 이 attempt의 PR 하나가 `MERGED`이고, `mergeCommit`이 fetch한 head에 포함됐으며, 같은 목록에서 이 브랜치에 auto-merge가 걸린 열린 PR이 없다. 그런 PR이 있으면 끄고 다시 읽어 확인한 뒤에야 게시다. 끄기·확인 실패는 오류다. done으로 가는 모든 경로가 이 판정을 지난다: 기다림, 재진입, `mergeLocked`의 지연 확인, 정지 확인, 떠나기 절차의 확인.
    - result `new`는 그 merge commit이고, `expected_old`는 그 merge commit의 첫 부모다(`CommitParents`). 그래서 기록 범위는 검증 때의 H가 아니라 실제로 착륙한 main 직전부터 그 병합까지다. 기다리는 동안 main이 움직여도 다른 변경이 이 Task에 들어가지 않는다. squash 병합과 일반 병합이 같다.
    - 병합된 head가 기록 commit의 후손이면(사람이 PR 브랜치에 commit을 더함), 게시로 받고 기록 commit..head의 commit을 WARN과 merge run note로 남긴다.
  - **미병합**: 이 attempt의 PR 중 `MERGED`가 없다.
  - **오류**: 다음 경우이며, 새 상태가 아니라 지금 §4.3-6-4의 fetch·조회 실패와 같은 오류다.
    - `MERGED`인데 merge commit이 fetch한 head에 아직 없음("포함을 확인하지 못함")
    - 위의 대상 불일치
    - gh·git 조회 실패
  - 오류는 같은 자리로 간다.
    - `mergeLocked`의 지연 확인: `interrupted`·`publication_unknown`
    - 정지 확인(`stoppedResult`): 확인 오류로 정지를 마치지 않고 running과 자료를 유지
    - 기다림: 다음 확인

### 2.4 Task 착륙의 흐름

`Deps.Pulls`가 있으면 `mergeLocked`는 게시 단계와 기다림을 나눈다.

- **게시 단계**(merge mutex 안, 지금의 반복 그대로):
  1. fetch → `pullLanded` → 병합·병합 tree gate로 N을 만든다.
  2. `openPull`(제목 `T-<n> | <Task 제목>`, 본문은 Goal 번호와 제목, `<goal>/<task>`, attempt)을 부른다.
  3. push 전에 `merge_validated{head:H, commit:<올릴 commit>, code:<Budget commit을 뺀 코드 commit>, pull:{repo, base, branch}}`을 쓴다.
  4. gh 호출 기록(`CommandResult`)은 issue 경로처럼 merge run note에 남긴다.
  5. `gh pr merge <n> --auto --merge --match-head-commit <X>`로 auto-merge를 건다. 이미 PR이 바로 병합 가능하면 gh가 바로 병합한다. 병합 방식은 merge commit 하나로 고정한다.
  6. 4회 시도 한도는 지금처럼 이 단계마다다.
- **기다림**(mutex 밖, 같은 merge run): `Clock.Wait` 30초마다 fetch → `pullLanded`를 본다.
  - 게시면 mutex를 잡고 결과 저장 → done이다(지금 순서).
  - `OPEN`이고 `BEHIND`·`DIRTY`이거나, PR head가 마지막 기록 commit과 다르면 새 게시 단계로 간다(같은 PR을 갱신한다). 그 사이 PR이 병합되면 `openPull`이 새 PR을 열지 않고 판정으로 돌아가며, 판정이 게시를 확인한다.
  - `gh pr checks <n> --required --json name,bucket,link`에 `fail`·`cancel` bucket이 있으면 2.6이다.
  - `CLOSED`면 2.7이다.
  - 그 밖(검사 대기, 사람 승인 대기)은 계속 기다린다. 상한은 없다.
  - gh 조회 실패는 run당 종류별 WARN 한 번만 남기고 계속 기다린다.
- 기다리는 merge run은 Task 슬롯을 계속 쓴다. 여러 Task의 PR이 동시에 기다릴 수 있다. 보호 규칙이 up-to-date를 요구하면 한 PR이 병합될 때 나머지가 `BEHIND`가 되고, 각자 새 게시 단계(새 병합 tree gate)를 탄다.
- **재진입**(§4.7 표 "merge, continue 없음"): 먼저 `pullLanded`로 판정한다.
  - 게시면 기록된 결과로 마친다.
  - 아니고, 열린 PR의 head가 마지막 `merge_validated`의 commit이며 지금 head가 그 기록의 head이면, 병합·gate 없이 진행한다. `code`로 `budgetCodeCommit`을 되살리고, auto-merge를 다시 걸고(2.4의 5), 기다림으로 간다.
  - 그 밖은 §4.3-6을 처음부터 한다.

### 2.5 기다림을 떠날 때

auto-merge는 기다리는 merge run이 있을 때만 걸려 있다. merge run이 기다림이나 게시 단계를 성공 밖의 결과로 떠나면, 결과를 기록하기 전에 취소와 무관한 30초 context로 다음을 한다.

- 대상: 취소(정지·교체·엔진 끄기), 2.6의 fix round, 2.7의 질문, 소모 실패(`merge_raced`, 상한의 `merged_gate_failed`)
- 성공은 대상이 아니다. 성공은 `pullLanded`의 "걸린 열린 PR 없음" 확인을 이미 지났다.
- 순서:
  1. 이 attempt의 열린 PR에 `gh pr merge <n> --disable-auto`
  2. `pullLanded`와 `PullsForBranch`의 `autoMergeRequest`로 확인
- 확인 결과에 따른 처리:

| 확인 결과 | 처리 |
| --- | --- |
| 게시 | 성공(done). 지금의 지연 확인 규칙이다. |
| `autoMergeRequest`가 비고 미병합 | 원래 결과를 기록한다. PR은 열린 채 남는다. |
| `pullLanded` 오류(포함 확인 못함 포함), 또는 끄기·확인 실패 | `interrupted`와 `publication_unknown: true`. 지금 규칙대로 running과 자료를 유지하며, 재진입이 다시 판정한다. |

- **정지 확인**(`checkStoppedPublication`)도 기록된 PR이 있으면 같은 끄기·확인을 한 뒤 판정한다. 끄기나 확인이 실패하면 게시 불명확이며, 지금 규칙대로 paused로 기록하지 않는다. mutex는 지금처럼 이 짧은 확인 동안만 잡는다.
- PR을 닫지 않으므로 사람 승인과 검사 기록이 PR에 남는다. 다음 게시는 같은 브랜치의 열린 PR을 이어 쓴다. retry로 attempt 번호가 다시 1부터 시작해도 같은 브랜치 이름이면 같은 PR이다. 끝난 attempt의 PR은 auto-merge 없이 열려 있다가, 사람이 닫거나 다음 게시가 이어 쓴다.
- 프로세스가 죽어 끄지 못한 PR은 엔진이 없는 동안 착륙할 수 있다. 그 Task는 merge stage에 있으므로 재진입의 `pullLanded`가 결과를 done으로 받는다.
- 교체(§15.4): 기다리는 merge는 안전 경계가 아니므로 3분 상한으로 결정된다. 취소된 run은 위 규칙으로 끄고, 새 엔진의 재진입이 다시 건다.

### 2.6 원격 필수 검사 실패

- 판정은 2.4의 `bucket`으로만 한다. 로컬 gate 정의의 유무와 무관하다.
- 2.5대로 auto-merge를 끈 뒤 gate stage run 하나를 연다. 실행하지 않은 명령 행 없이 엔진 판정으로 실패를 기록한다. 기존 `lineMeasurementFailure`가 `gate.Summary(gate.Report{}, …, text)`로 쓰는 방식이다.
  - 판정 글: `원격 필수 검사 실패 (PR #<n>)`, 그리고 실패한 검사의 이름·bucket·링크를 줄마다 적는다. 링크가 `/actions/runs/<id>/`이면 `gh run view <id> --log-failed` 출력을 붙인다. 로그는 잘려도 오류가 아니며 잘렸음을 적는다.
  - 실제로 실행한 gh 호출(`pr checks …`, `run view …`)은 argv·exit·출력 그대로 그 gate run의 note에 `CommandResult`로 남긴다.
  - 재실행 판정(`untouchedGatePackages`)은 실행한 gate 명령이 없으므로 적용되지 않는다.
- continuation은 병합 tree gate 실패와 같은 함수가 만든다. 지금 `mergedGate`의 defer에 있는 생성 부분을 나눠 두 경로가 함께 쓴다. 보통 round 상한 미만이면 merge를 `merged_gate_failed`와 `continue{base:H, candidate:<기록의 code>, gate_run}`으로 닫고 다음 round implement로 간다. 상한이면 attempt를 소모한다.
- 무변경 submit과 round 상한은 병합 tree round의 기존 규칙(§4.8)을 그대로 따른다. 같은 commit을 다시 게시하면 push가 없으므로 원격 검사도 다시 돌지 않는다. 그러면 다음 확인에서 같은 실패가 다시 round를 연다. 실패가 일시적이면 사람이 GitHub에서 검사를 다시 돌린다. 다음 merge run이 auto-merge를 다시 걸면 GitHub이 병합한다.

### 2.7 저장소 거부 → `needs_input`

- 다음 경우 merge가 `a.question`과 merge result의 `question`에 엔진 질문을 넣고 `RunError{Failure: needs_input}`로 끝난다. 끝나기 전에 2.5의 끄기·확인을 한다.
  - `gh pr create`·`gh pr merge --auto` 실패. context 취소는 제외한다.
  - 기다리던 이 attempt의 열린 PR이 `CLOSED`가 됨
- 질문은 고정 문구에 호출 이름, gh exit code, PR 링크를 넣는다. 예: `PR 착륙이 저장소에서 막혔다 (pr merge --auto, exit 1, <url>). 원문은 이 merge run의 gh 호출 기록 note에 있다. 저장소 설정(auto-merge·merge commit 허용·권한·검사)을 고친 뒤 답하면 같은 attempt의 merge를 다시 한다.` gh stderr 원문은 질문에 넣지 않는다.
- Maestro가 먼저 본다. 저장소 설정은 사람 소유(환경)이므로 사람에게 넘긴다. 일시 오류라면 Maestro가 바로 답해도 되며, 다시 실패하면 같은 질문이 다시 온다.
- 답 진입(`answeredImplement`)은 merge stage의 needs_input도 받아 `restartAttempt`로 같은 attempt의 merge를 다시 연다(2.4 재진입). `Store.Answer`는 이미 그 run에 답 note를 붙인다. merge의 needs_input은 attempt를 소모하지 않고 worktree·PR을 그대로 둔다.

### 2.8 설계 발행과 admission

- **admission의 기준(두 모드 공통).** 지금 `scheduler.go`의 `ready`와 Goal review 시작은 `DesignHash(goal.Design) != goal.DesignPublished`인 Goal을 보류한다. 이것을 한 함수 `designOnMain(goal)`로 바꾼다.
  - 비어 있지 않은 설계면, 표식이 일치하더라도 `goalHead`의 `LatestDesignHash`가 등록 hash와 같을 때만 참이다.
  - 표식은 일치하는데 main이 다르면, 그 Goal을 보류하고 표식을 비운다(`SetGoalDesignPublished(…, "")`). 다음 동기화가 다시 발행한다.
  - 판정에 쓰는 head는 fetch한 것이어야 한다. tracking ref는 fetch 전에는 오래된 값일 수 있다. 그래서 `admit`이 슬롯에 넣을 Task를 고른 Goal마다, 그 Tick에서 한 번 `refreshMain` 뒤의 `goalHead`로 판정한다. Goal review 시작도 같다. fetch가 실패하면 최신성을 확인하지 못한 것이므로 그 Goal은 그 Tick에 보류하고, 다음 Tick에 다시 판정한다(prepare의 "WARN 뒤 가진 ref"와 다르다). upstream이 없는 로컬 모드는 엔진 ref가 정본이라 fetch하지 않는다. 실행 가능한 Task가 기다리기만 하는 Tick에는 fetch하지 않는다.
  - 원인: 지금은 표식 일치를 "main에 그 판본이 있고 진행 중 게시가 없다"의 증거로 쓴다. 그래서 push나 병합 요청이 반영된 뒤 표식을 쓰기 전에 엔진이 멈추고 등록 설계가 되돌려지면, main에는 새 판본이 있는데 admission은 이전 판본으로 진행된다. 직접 push 모드에도 있는 원인이다. 표식을 증거로 쓰지 않으면, 이미 보낸 요청이 언제 반영되든 그 뒤의 admission이 main의 실제 판본을 본다.
  - 한계: admission의 fetch와 prepare의 fetch 사이에 main의 설계가 바뀌면 그 attempt는 그 base의 설계를 읽는다. 다음 admission이 보류하고 다시 발행한다. 엔진 밖 push가 main을 바꿀 때와 같은 경계다.
- **PR 모드의 게시.** `Deps.Pulls`가 있으면 `publishGoalDesign`은 지금의 hash 판정을 쓰고 게시만 바꾼다. 발행은 지금처럼 등록 hash가 `design_published`와 다를 때 시도한다.
  1. 지금처럼 fetch한 head의 `LatestDesignHash`가 hash와 같으면 `design_published`를 기록한다.
  2. 아니면 X를 정한다. `PullsForBranch(project.branch, "theora/design/<goal>")`의 열린 PR이 있고, `pullHead`로 확보한 그 head의 `LatestDesignHash`가 같은 hash이며 `mergeStateStatus`가 `BEHIND`·`DIRTY`가 아니면 X는 그 head다. 그 밖이면 지금처럼 fresh head에 `Design <goal-id>` commit을 만들어 X로 쓴다.
  3. `openPull(branch, X, 제목 "Design <goal-id>", 본문)`을 부른다.
  4. PR이 `CLEAN`·`HAS_HOOKS`·`UNSTABLE`이면 auto-merge 없이 `MergePull`(`gh pr merge <n> --merge --match-head-commit <X>`)로 병합을 요청한다.
- auto-merge를 쓰지 않는 이유: 설계 발행에는 기다리며 끌 주체가 없다. 그래서 병합 권한은 재시도 순간에만 쓴다. 설계를 되돌리거나 비우면 그 판본의 발행 재시도가 멈추고, 열린 이전 설계 PR은 스스로 병합되지 않는다.
- `publishGoalDesign`은 게시 완료 여부를 함께 돌려준다. 미완료는 WARN 없이 기존 Goal별 1분 예약(`retryLater("design/<goal>")`)이다. gh 실패(병합 가능하다고 보고된 PR의 병합 거부 포함)는 지금 발행 실패처럼 WARN과 1분 재시도다. 설계 발행은 Task가 아니라 질문을 만들지 않는다.
- 닫힌 Goal의 설계를 발행하는지는 지금 직접 push 모드와 같으며 바꾸지 않는다.

### 2.9 한계 (단순화)

- merge queue를 쓰는 base는 지원하지 않는다. 큐에 든 PR에는 auto-merge 끄기가 효과 없이 성공하므로(0의 관측), 정지 뒤에도 착륙할 수 있다. 운영 준비에서 merge queue를 끈다.
- 기다리는 PR도 Task 슬롯을 쓴다. 필수 검사나 사람 승인이 오래 걸려 슬롯이 문제가 되면, PR 대기를 슬롯 밖 확인으로 옮기는 것을 다음 설계로 다룬다.
- up-to-date 규칙을 쓰는 저장소에서는 PR 하나가 병합될 때마다 기다리던 PR이 다시 게시되고 원격 검사가 다시 돈다.
- PR 브랜치와 끝난 attempt의 열린 PR은 지우거나 닫지 않는다. 저장소의 "Automatically delete head branches"와 사람이 정리한다.

## 3. 하지 않는 것

- PR 모드에서 직접 push로 물러나기
- 저장소 보호 규칙의 조회·강제. 무료 비공개 저장소는 API가 403이다.
- squash·rebase 방식 선택. merge commit 하나로 고정한다.
- PR 본문의 issue 연결(`Refs #n`). issue 사본은 gh 기본 저장소를 쓰므로 번호가 다른 저장소의 것일 수 있다.
- issue 사본 경로의 대상 저장소 변경
- 리뷰어 지정·라벨·draft PR
- GitHub 밖의 호스팅
- merge queue 지원(2.9)
- 콘솔·Telegram의 PR 전용 표시. PR은 merge run log의 note로 본다.
- `project add`의 초기 파일 commit 게시 변경. 보호된 main이면 사람이 그 파일을 먼저 PR로 넣는다.
- PR 닫기·브랜치 삭제, 원격 브랜치 force push, 직접 push 경로의 동작 변경

## 4. Task

### pr-calls

`gitops`에 PR 호출, 대상 저장소, 원격 브랜치 조회, `JoinCommit`을 더한다. 엔진은 아직 부르지 않는다.

- `gitops.GitHub`
  - `Repo` 필드를 둔다. 비어 있지 않으면 `run`이 하위 명령 뒤에 `--repo <Repo>`를 붙인다. 지금의 issue 호출은 `Repo` 없이 만들어지므로 바뀌지 않는다.
  - 새 메서드는 모두 기존 `run`(환경·출력 상한·번호 검사)을 쓰고 호출 기록 `[]CommandResult`를 돌려준다.

| 메서드 | gh 호출 | 비고 |
| --- | --- | --- |
| `PullsForBranch(base, head)` | `pr list --base <base> --head <head> --state all --limit 100 --json number,url,state,headRefOid,mergeCommit,mergeStateStatus,autoMergeRequest,isCrossRepository` | 목록과 함께 "잘렸을 수 있음"(개수 = limit)을 돌려준다 |
| `CreatePull(base, head, title, bodyFile)` | `pr create --base <base> --head <head> --title … --body-file …` | URL은 `createdNumber(…, "pull")` |
| `AutoMerge(n, head)` | `pr merge <n> --auto --merge --match-head-commit <head>` | |
| `DisableAutoMerge(n)` | `pr merge <n> --disable-auto` | |
| `MergePull(n, head)` | `pr merge <n> --merge --match-head-commit <head>` | |
| `RequiredChecks(n)` | `pr checks <n> --required --json name,bucket,link` | JSON 출력이면 exit code와 무관하게 `bucket`을 돌려준다 |
| `FailedLog(id)` | `run view <id> --log-failed` | 잘려도 오류가 아니며 잘림 여부를 돌려준다 |

- head·base가 `-`로 시작하면 실행 전에 거부한다. `CreatePull`의 head는 `theora/`로 시작해야 한다.
- `gitops.Repo`
  - `GitHubRepo(remote)`: 2.1의 규칙. `remote get-url --push --all <remote>`의 `--push`는 지금 `GitSafety`의 문자열 검사(`forbiddenGitArgument`의 `push` 포함 판정)에 걸린다. 그래서 그 검사에 `remote`·`get-url` 조회 호출의 `--push` 옵션만 허용하는 형태 판정을 더한다. 기존 `pushArgument`처럼 호출 모양으로 판정하며, 그 밖의 `push` 문자열은 계속 거부한다. 문자열을 나눠 검사를 피하지 않는다.
  - `RemoteBranchHead(remote, branch)`: `ls-remote -- <remote> refs/heads/<branch>`. 없으면 빈 값이다.
  - `FetchPullHead(remote, n)`: 양수 n만 받아 `fetch -- <remote> refs/pull/<n>/head`를 실행한다(FETCH_HEAD만 쓰고 로컬 ref를 만들지 않는다).
  - `JoinCommit(commit, prior)`: `commit-tree <commit>^{tree} -p <commit> -p <prior>`를 메시지 `Theora PR update`, identity `Theora <theora@local>`로 실행한다. 두 인자는 전체 commit id여야 한다.
- DESIGN을 현재 동작으로 고친다.
  - §9.4: PR 브랜치 게시, `RemoteBranchHead`, `JoinCommit`, `GitHubRepo`
  - §9.5: Hosting 연산과 `--repo`
  - §13.1: 자동 엔진의 gh 하위 명령 목록에 pr list·create·merge·checks, run view를 더한다.
  - TESTS.md: `HostingCommands`·`RefPublication`·`GitSafety`
- 테스트:
  - `TestGitSafety`: `checkGitClassTableIsNotAnArgument` 표에 `remote get-url --push` 조회 호출은 허용, 같은 `--push`의 다른 명령 호출과 `push --force`는 거부 행을 더한다.
  - `TestHostingCommands`
    - 새 메서드의 argv와 `Repo`가 있을 때의 `--repo`, `Repo`가 없을 때 issue argv가 지금과 같음
    - 취소 오류, 0·음수 번호 거부, `-`로 시작하는 head·base와 `theora/` 밖 head 거부
    - PR URL(`/pull/12`) 읽기
    - 비어 있지 않은 JSON 출력과 exit 8을 함께 받은 checks가 오류가 아님
  - `TestRefPublication`(실제 Git)
    - `RemoteBranchHead`가 있는 브랜치와 없는 브랜치를 구별한다. `FetchPullHead`는 원격의 `refs/pull/<n>/head` 객체를 받고, 0·음수 번호를 거부한다.
    - `JoinCommit` 결과는 트리가 commit과 같고 부모가 둘이며, prior를 가리키는 원격 브랜치에 non-force push가 성공한다.
    - `GitHubRepo`는 세 주소 형식과 `.git` 유무를 바꾸고, 해석할 수 없는 주소, 둘 이상의 주소, 다른 push 주소를 거부한다.
- 허용 경로: `core/gitops/hosting.go`, `core/gitops/push.go`, `core/gitops/command_contract_test.go`, `core/gitops/smoke_test.go`, `core/gitops/safety_contract_test.go`, `docs/core/design/09-git.md`, `docs/core/design/13-security.md`, `docs/core/TESTS.md`

읽을 DESIGN: §9.1·§9.4·§9.5·§13.1.

### pr-merge

엔진의 Task 착륙을 2.2–2.5대로 한다. `Deps.Pulls == nil`인 직접 push 경로는 바꾸지 않는다. 운영에서는 `Deps.Pulls`가 아직 nil이라 엔진 동작이 그대로다. 실패를 round·질문으로 보내는 것은 pr-checks다. 이 Task에서 gh 쓰기 호출의 실패는 오류로 반환한다.

- `core/engine/types.go`
  - `Pulls` interface: 2.2–2.8이 쓰는 `gitops.GitHub` 메서드, `var _ Pulls = gitops.GitHub{}`
  - `Deps.Pulls`
  - `Git.JoinCommit`·`Git.RemoteBranchHead`·`Git.FetchPullHead`
- `fake_git_test.go`의 세 메서드(원격 전용 객체와 객체 없음 오류 포함)와 `TestFakeGitContract`의 같은 동작 행
- 새 파일 `core/engine/pull_landing.go`: `openPull`, `pullLanded`(게시·미병합·오류), 기다림 루프, 떠날 때의 끄기·확인
- `main_merge.go`의 `publishMerge`·`finishPublished`·`readMergeValidated`(`code` 필드)
- `merge.go`의 `mergeLocked`: 게시 단계와 기다림 분리, 재진입 판정, 지연 확인
- `task_stop.go`의 `checkStoppedPublication`, `restart_runs.go`의 merge 기록 복원
- DESIGN을 고친다.
  - §4.3-6에 `4.3-6-6 PR 착륙`을 더한다: 0의 결과 2, 2.2–2.5, 2.9
  - §4.7: 표의 merge 행
  - §4.10: 정지 확인의 auto-merge 끄기
  - TESTS.md core/engine: `PullLanding` 계약
- 책임별 production 규모 추정은 약 260줄이다: `openPull` 40, `pullLanded`와 의도별 판정·대상 대조 70, 기다림 50, 떠날 때 35, 재진입·`code` 복원 30, `publishMerge`·정지 확인 연결 20, types 15.
- `TestPullLanding`(새 파일 `contract_pull_landing_test.go`, 가짜 Git·가짜 `Pulls`·주입 Clock) 표 행:
  1. PR 하나를 열고 `AutoMerge(n, N)`를 부른다. 기다리는 동안 merge mutex가 비어 있어 다른 Task의 게시가 진행된다. 가짜 GitHub이 PR을 `MERGED`로 바꾸고 N을 담은 merge commit을 원격 main에 올린 뒤에만 done이며, result `new`는 그 merge commit이다.
  2. 기다리는 중 `BEHIND` → 새 head 위 병합 tree gate 뒤 같은 PR 브랜치에 앞 head의 후손 commit이 non-force로 올라가고 `AutoMerge`가 새 commit으로 불린다. `CreatePull`은 한 번이다. 다른 base의 같은 head 이름 PR과 다른 저장소 PR은 쓰지 않는다.
  3. 기다리는 중 취소(교체) → 결과 기록 전에 `DisableAutoMerge`가 불리고 run은 interrupted다. 새 엔진은 병합·gate 없이(gate run 수 그대로) 같은 PR에 auto-merge를 다시 걸고 기다린다. Budget commit이 있으면 되살린 `budgetCodeCommit`이 기록의 `code`다.
  4. 끄지 못한 채 엔진이 없는 동안 squash 병합(PR head N, N이 조상이 아닌 merge commit이 main에 있음) → 재진입이 done으로 기록한다. PR head가 N 뒤의 U로 병합됨 → done이고 U가 WARN·note에 있다. U가 로컬에 없고 squash 병합 뒤 브랜치가 지워진 경우도, `FetchPullHead`로 U를 받은 뒤 같다. 가짜 Git은 원격 전용 객체를 두어, 받기 전 `IsAncestor`가 객체 없음 오류를 내게 한다. `FetchPullHead` 실패면 게시 불명확이다. retry 전 이전 attempt의 병합된 PR이 같은 브랜치에 있어도 이 attempt의 판정에 들어가지 않는다.
  5. 기다리는 동안 다른 commit이 main을 H에서 H′로 전진시킨 뒤 병합 → result `expected_old`는 H′(merge commit의 첫 부모)다.
  6. 의도 기록의 종류로 판정한다.
     - push 모드에서 push 뒤 결과 저장 전에 멈춘 기록(`pull` 없음)이 남은 채 `Deps.Pulls`를 켬 → 재진입이 지금의 조상 판정으로 done을 기록한다.
     - `pull` 의도를 쓰고 PR을 연 직후 멈춤 → 재진입이 그 브랜치의 PR로 판정한다.
     - `pull` 기록이 있는데 `Deps.Pulls`가 없거나 `Repo`가 의도의 repo와 다름 → gh 호출 없이 게시 불명확으로 running을 유지한다.
  7. 기다리는 Task 정지 → `DisableAutoMerge` 뒤 `autoMergeRequest`가 비고 미병합이면 paused이며 PR은 열린 채다. 끄기 직전 병합돼 main에 보이면 done이다. `MERGED`인데 fetch한 head에 아직 없으면 확인 오류로 정지를 마치지 않는다(running 유지). 끄기 실패도 게시 불명확이다.
  8. 게시 단계가 `merge_raced`로 attempt를 소모 → 그 기록 전에 `DisableAutoMerge`가 불린다.
  9. 재게시 경합: 사람이 PR P에 U를 push → 재게시 시작 → 가짜 GitHub이 첫 판정 뒤, 다음 push·PR 검색 전에 P를 병합 → `openPull`은 새 PR을 열지 않고(`CreatePull` 0회) 판정으로 돌아가 done이다.
  10. 판정 목록에 auto-merge가 걸린 열린 PR이 남아 있음(가짜 GitHub 주입) → 끄고 다시 확인한 뒤에야 done이다. 끄기 실패면 done이 아니라 게시 불명확이다.
  11. 가짜 GitHub이 한계 개수만큼의 PR을 돌려줌(그 밖에 걸린 열린 PR이나 MERGED PR이 있다고 가정) → `CreatePull`이 불리지 않는다. 정지는 끝나지 않고, 떠나기·재진입은 미병합으로 끝내지 않으며, 게시 불명확으로 running을 유지한다.
- 허용 경로:
  - `core/engine/`: `types.go`, `pull_landing.go`, `main_merge.go`, `merge.go`, `task_stop.go`, `restart_runs.go`, `restart.go`, `repo.go`, `fake_git_test.go`, `fake_git_contract_test.go`, `contract_pull_landing_test.go`
  - `docs/core/design/04-execution.md`, `docs/core/TESTS.md`

읽을 DESIGN: §4.3-6 전체, §4.7(같은 attempt의 복원·표), §4.10, §15.4의 교체 경계.

### pr-checks

원격 필수 검사 실패를 2.6대로 fix round로 보내고, 저장소 거부를 2.7대로 질문으로 만든다.

- `merge_gate.go`의 `mergedGate`에서 continuation 생성 부분을 나눈다. 원격 검사 실패의 gate stage 기록이 그 생성 함수를 쓰며, gate 정의 유무와 무관하다.
- 실패 기록은 `lineMeasurementFailure`처럼 빈 보고와 판정 글로 쓰고, 실행한 gh 호출은 note의 `CommandResult`로 남긴다.
- 2.7: merge가 `a.question`·merge result `question`을 남긴다. `answer.go`의 `answeredImplement`가 merge stage needs_input을 받는다. `attempt.go`·`restart.go`는 질문 결과와 merge 재진입에 필요할 때만 고친다.
- DESIGN을 고친다.
  - §4.3-6-6에 원격 검사 실패와 저장소 거부를 더한다.
  - §4.4: merge needs_input 문장
  - §4.8: 병합 tree round 문단에 원격 검사 실패를 더한다.
  - TESTS.md의 `PullLanding` 문장
- 책임별 production 규모 추정은 약 140줄이다: continuation 분리 25, 원격 실패 기록·로그 55, 질문·답 진입 45, types 15.
- `TestPullLanding` 행:
  1. 필수 검사 `fail` → `DisableAutoMerge` 뒤 gate run이 생긴다.
     - 그 gate 출력에는 판정 글·검사 줄·실패 로그가 있고, 명령 행은 없다. note에는 실제 gh 호출 기록이 있다.
     - merge는 `merged_gate_failed`와 `continue{candidate: code}`로 닫히고, 다음 implement 메시지에 그 출력이 있다.
     - gate 정의가 없는 저장소에서도 같다.
  2. 그 round가 무변경이고 가짜 GitHub의 검사가 여전히 `fail` → 기존 round 규칙대로 다음 round가 열리고, 상한에서 attempt를 소모하기 전에 `DisableAutoMerge`가 불린다. 가짜 GitHub이 검사를 `pass`로 바꾸면 다음 merge가 auto-merge를 다시 걸고 done이 된다.
  3. `AutoMerge` 실패 → `DisableAutoMerge`·확인 뒤 질문 needs_input으로 blocked되고, merge result에 `question`이 있다. `Answer` 뒤 같은 attempt의 merge가 다시 열려 PR 생성 없이 auto-merge를 다시 건다.
  4. 기다리던 PR `CLOSED` → needs_input. 답 뒤 재진입은 열린 PR이 없으므로 같은 브랜치에 새 PR을 열고 auto-merge를 건다(같은 질문이 반복되지 않는다).
- 허용 경로:
  - `core/engine/`: `merge_gate.go`, `pull_landing.go`, `types.go`, `answer.go`, `attempt.go`, `restart.go`, `merge.go`, `contract_pull_landing_test.go`
  - `docs/core/design/04-execution.md`, `docs/core/TESTS.md`

읽을 DESIGN: §4.3-6-2, §4.4, §4.7, §4.8, §6.1(gate 없음), pr-merge가 더한 §4.3-6-6.

### pr-design-config

설계 발행을 2.8대로 하고 `project.landing` 설정과 참가를 2.1대로 연다. 이 Task가 착륙해야 `"pr"`을 쓸 수 있다.

- 바꿀 곳:
  - `core/engine/goal_branch.go`의 `publishGoalDesign`·`syncGoalDesigns`와 `designOnMain`
  - `core/engine/scheduler.go`의 `ready`가 `designOnMain`을 쓴다. Goal review도 `ready`가 고른 goal-review Task에서 시작하므로 같은 판정을 지난다. 그렇지 않은 경로가 있으면 `goal_review.go`의 시작 판정도 같은 함수를 쓴다.
  - `core/config/config.go`의 `Project.Landing`과 검증
  - `cmd/theora`
    - `run.go`의 `errRunLandingHosting`·`runConfigurationError`·`runHosting`·`assembleProjectDeps`
    - `command_git.go`의 `runRepository`에 `GitHubRepo`(issue 등록이 쓰는 `hostingRepository`는 그대로)
- DESIGN을 고친다.
  - §4.3-1의 설계 발행·admission 문단
  - §9.4의 설계 발행 문단
  - §9.5의 PR 모드 연결
  - §11.1의 `project.landing`과 예제 JSON, "PR을 기다리는 Task가 있으면 `landing`이나 원격 주소를 바꾸지 않는다"는 운영 안내
  - TESTS.md의 `ConfigParsing`·`PullLanding`
- 테스트:
  - `TestPullLanding` 설계 행
    - `theora/design/<goal>` PR이 `Design <goal-id>` 제목으로 열린다. 가짜 GitHub이 `BLOCKED`인 동안 `MergePull`도 Task admission도 없다. `AutoMerge`는 불리지 않는다.
    - 같은 hash의 열린 PR이면 재시도가 새 commit을 만들지 않는다. `BEHIND`면 새 head 위 후손 commit을 올린다. `CLEAN`이 되면 `MergePull`이 불리고, 병합 뒤 `design_published`가 기록되며 Task가 시작한다.
    - 설계를 발행본으로 되돌린 Goal은 열린 이전 설계 PR에 `MergePull`을 부르지 않는다.
    - 열린 설계 PR의 head가 원격에만 있음(다른 쪽이 브랜치에 commit을 더함, 가짜 Git의 원격 전용 객체) → `FetchPullHead`로 받은 뒤 hash를 판정한다. 같은 hash면 그 head를 X로 써 병합을 진행하고, 다르면 새 commit을 그 위에 올린다.
    - A 발행 뒤 B에 `MergePull`을 보내고 표식 기록 전에 멈춤 → 등록 설계를 A로 되돌림 → 새 엔진이 main=A를 보고 A를 기록한 뒤 가짜 GitHub이 B를 원격 main에만 올림(tracking ref는 그대로, `contractPush`처럼) → 다음 admission은 fetch 뒤 보류하고 표식을 비우며, A를 다시 발행한 뒤에야 Task가 시작한다. admission의 fetch가 실패하면 그 Tick에 보류하고, prepare 때 fetch가 성공해도 B를 base로 시작하지 않는다.
  - `TestGoalDesignPublication`(직접 push): 표식이 등록 hash와 같아도 원격 main의 최근 `Design-Hash`가 다르면(tracking ref는 오래된 값) admission과 Goal review 시작은 fetch 뒤 보류하고 표식을 비워 다시 발행한다. 슬롯이 없어 기다리기만 하는 Tick에는 fetch하지 않는다.
  - `TestConfigParsing`: `landing` 생략·`"push"`·`"pr"`은 통과하고, 그 밖의 값과 null은 오류다.
  - `TestEngineParent`의 `hostingGitCases`
    - `"pr"`에 upstream이 없거나, 인증이 실패하거나, `GitHubRepo`가 실패하면 `errRunLandingHosting`이고 `runConfigurationError`가 참이다.
    - `"pr"`과 정상 hosting, 그리고 기본값은 통과한다.
- 허용 경로: `core/engine/goal_branch.go`, `core/engine/scheduler.go`, `core/engine/goal_review.go`, `core/engine/contract_pull_landing_test.go`, `core/engine/contracts_test.go`, `core/config/config.go`, `core/config/contracts_test.go`, `cmd/theora/run.go`, `cmd/theora/command_git.go`, `cmd/theora/git_read_contract_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`

읽을 DESIGN: §4.3-1, §4.9(Goal review 시작), §9.4·§9.5, §11.1·§11.6, §15.1의 참가 실패.
