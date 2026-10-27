# main 착륙을 upstream push 하나로 줄인다 (simplify-landing)

Task 병합, 설계 발행, 위키 게시는 모두 같은 길로 main에 들어간다. 그 길은 merge 잠금 아래 fetch → (Task는 필요하면 병합 tree gate) → upstream non-force push다. upstream이 없는 프로젝트는 엔진이 만든 로컬 bare origin을 upstream으로 쓴다. hosting은 push 대상이 GitHub 저장소로 확인될 때만 켠다. issue 사본은 지금처럼 gh 기본 저장소에 쓴다.

## 0. 결과

**사용자 요청(2026-10-27, 클라우드 세션).** 사용자는 "workflow가 쓸데없이 복잡하다, 같이 단순화하자"고 했다. 착륙 방식은 "upstream push 하나만" 남기기로 했다. PR 착륙을 넣은 이유를 확인한 뒤에는 "일단 제거하자"고 했다. upstream이 없는 경우에 대해서는 "꼭 필요하면 만들면 되는 것 아닌가"라고 했다. 이 내용의 초안이 issue #946이고, 전체 계획은 우산 issue #945다.

**PC 설계 대화에서 정한 것(2026-10-27).**
- issue #946 초안을 현재 main 기준으로 검토한 결과를 이 설계에 반영했다.
- 사용자 결정 1: PR이 사라지므로 '처음 설정'의 gh 단계 문구를 `GitHub 작업(issue 사본)에 gh (선택)`으로 바꾼다.
- 사용자 결정 2: 주소는 GitHub인데 조회 주소와 push 주소가 다른 upstream은 hosting을 끈다. 이유는 `not_github`다. 이런 프로젝트는 지금은 issue 사본이 켜지지만 이 Goal 뒤에는 꺼진다.
- 사용자 결정 3(설계 리뷰 r1 지적 1에 대한 결정): issue 사본은 지금처럼 gh 기본 저장소에 쓴다. `GitHubRepo`는 hosting을 켜고 끄는 판정에만 쓴다. Goal·retro 카드가 issue 번호만 저장하기 때문이다(1-13). 대상 저장소를 바꾸면 저장된 번호가 다른 저장소의 issue를 가리킬 수 있다.

**PR 착륙을 넣은 이유와 지금 상태.** 근거는 `docs/design/pr-landing.md` §0이다.
- 보호된 main(PR 필수·필수 검사) 때문에 직접 push가 거부되는 저장소를 위해 넣은 opt-in 기능이다.
- 실제로 막힌 저장소 기록은 없고, 착륙 뒤 운영 관찰도 "미실행"이다.
- 기본값은 `push`였다.
- gh-default(G-416)는 done이다. 그 Goal이 넣은 hosting 이유(`no_upstream`·`gh_missing`·`gh_login`)와 재참가 경로는 그대로 쓴다. `landing: "pr"` 참가 실패 경로만 이 Goal이 지운다.

**결과(착륙 뒤 참이어야 하는 것).**

1. **main에 들어가는 길이 하나다.**
   - 대상은 Task 병합, 설계 발행(`Design <goal>`), 위키 게시(`Wiki <run>`)다.
   - 길은 merge 잠금 아래 fetch → (Task는 필요하면 병합 tree gate) → `PushCommit` non-force push → 결과 저장이다.
   - 엔진은 PR을 열지 않고, PR을 기다리지 않고, auto-merge를 걸지 않는다.
   - 엔진이 main 게시에 쓰는 ref는 upstream의 `refs/heads/<branch>`와 그 remote-tracking ref뿐이다. `refs/theora/<branch>`는 첫 origin 생성 때 한 번 읽는 것 말고는 읽지도 쓰지도 않는다.
2. **엔진에 참가한 프로젝트는 늘 완전한 upstream을 갖는다.**
   - `project add`·`project path`와 엔진 참가는 같은 함수 `ensureUpstream`을 부른다.
   - `project.branch`에 원격 설정(`branch.<b>.remote`)이 없으면 엔진이 `<project>/.theora/origin.git` bare 저장소와 원격 `theora-local`을 만들고, 첫 head를 push한 뒤 upstream을 설정한다.
     - `branch.<b>.remote`는 초기화의 마지막 쓰기다. 어느 단계에서 끊겨도 다음 호출이 이어서 끝낸다.
     - 첫 head는 `refs/theora/<branch>`가 commit을 가리키면 그 commit이다. 지금까지 로컬 모드의 통합 head였기 때문이다. 없으면 로컬 branch head다.
   - 원격 설정이 이미 있으면 엔진은 그 설정을 바꾸지 않는다. 대신 `Upstream`으로 추적 설정이 완전한지 확인한다.
     - 완전하지 않으면 엔진 참가는 고정 오류로 실패한다.
     - `project add`는 지금처럼 진행하고, 끝에 upstream 설정 안내 한 줄을 출력한다.
   - `project add`는 origin을 먼저 준비한 뒤, 원격이 있는 저장소의 기존 절차를 그대로 따른다. 그래서 add가 만든 commit도 그 첫 head 위에서 upstream에 들어간다. 첫 commit이 없는(unborn) 저장소도 add할 수 있다.
3. **hosting은 push 대상이 GitHub 저장소로 확인될 때만 켠다.** 판정 순서와 결과는 다음과 같다.
   - upstream이 없으면 `no_upstream`이다.
   - `GitHubRepo(upstream)`이 실패하면 `not_github`다. 로컬 경로이거나 조회 주소와 push 주소가 다른 경우이며, 이때는 gh를 확인하지 않는다.
   - gh를 못 찾으면 `gh_missing`, 인증 확인이 실패하면 `gh_login`이다.
   - 모두 통과하면 켜짐이다.
   - 켜진 hosting은 지금처럼 Repo 없는 `gitops.GitHub{ProjectPath}`, 즉 gh 기본 저장소를 쓴다. 엔진의 issue 연결, `goal add` 등록의 issue 사본, retro 카드 동기화 모두 대상 저장소가 바뀌지 않는다. 그래서 저장된 issue 번호가 그대로 맞다.
   - `not_github`는 '처음 설정'에 gh 단계를 띄우지 않고, 갱신마다 다시 판정하지도 않는다. `no_upstream`과 같다.
4. **PR 모드 흔적은 남지 않는다.**
   - 다음이 사라진다.
     - `project.landing` 설정
     - 원격 필수 검사 실패 round
     - merge stage의 `needs_input`(저장소 거부 질문)과 그 답 재진입
     - 정지 확인·교체 대기의 auto-merge 끄기
     - `merge_validated`의 `pull`·`code`
     - `JoinCommit`·`RemoteBranchHead`·`FetchPullHead`
     - gh PR 호출, `Deps.Pulls`·`Pulls` 인터페이스, `hostingSetupError`, `errRunLandingHosting`
     - `local_main_diverged` 상태
   - 남은 설정 파일의 `project.landing`은 모르는 키처럼 경로를 모아 버린다(§11.1의 기존 규칙).
   - 저장된 `merge_validated`에 `pull`이 있어도 그 필드는 읽지 않고, 조상 판정으로 게시 여부를 본다.
5. **사용자 checkout 따라가기는 그대로다.** checkout된 `project.branch`를 ff-only로 전진시키는 best-effort(§4.3-6)는 upstream 모드의 규칙만 남는다.
6. **'처음 설정' gh 단계의 문구가 `GitHub 작업(issue 사본)에 gh (선택)`이다.** 영어·일본어·중국어 번역도 PR을 빼고 맞춘다.

**확인.**

- **리뷰 전 필수 검사:** 각 Task의 `checks`다. PC 설계 대화가 Windows에서 아래 Task별 명령을 그대로 실행했고, 모두 `ok`·exit 0이었다.
  - engine·gitops·config 명령은 `7089e7e`에서 실행했다. 그 뒤 main `7770213`까지 이 패키지들은 바뀌지 않았다.
  - cmd/theora 명령 두 개는 `7770213`에서 다시 실행했다.
- **전체 검사:** gate가 한다.
- **착륙 뒤 운영 관찰(운영자, 미실행):**
  - upstream이 없는 임시 저장소 하나를 `project add`로 추가하고 다음을 확인한다.
    - `.theora/origin.git`이 생긴다.
    - `git -C <project> rev-parse --abbrev-ref <branch>@{upstream}`이 `theora-local/<branch>`다.
    - 엔진 시작 로그에 `hosting_reason: not_github`가 남는다.
    - gh가 없는 PC에서도 '처음 설정'에 gh 단계가 보이지 않는다.
    - 작은 Goal 하나가 done까지 가고, 로컬 checkout이 ff로 따라온다.
  - `git init`만 한 빈 폴더를 `project add`하면, 첫 commit 뒤 upstream이 `theora-local/<branch>`다.
  - 기존 로컬 모드 프로젝트가 있으면, 엔진 재참가 뒤 `theora-local/<branch>` head가 이전 `refs/theora/<branch>` head와 같은지 확인한다.
  - Theora 저장소(GitHub origin)에서 hosting이 켜지고, 다음 Goal 등록의 issue 사본이 이전과 같은 저장소에 생기는지 확인한다.
  - 콘솔 화면 검수([REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)): gh가 없거나 로그인 전인 GitHub 프로젝트에서 '처음 설정'의 gh 단계 문구가 `GitHub 작업(issue 사본)에 gh (선택)`이고, 한국어 외 언어도 PR 없이 보이는지 본다. 화면 모양은 [UI 디자인 기준](../../docs/core/ui-design-standard.md), 문구·동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) §6을 따른다.
  - 증거는 `.theora/evidence/simplify-landing/`에 둔다.

## 1. 부족한 것

main `7770213`에서 직접 확인했다. 아래 인용 파일은 `7089e7e`와 같다.

1-1. **Task 병합에 PR 경로가 있다.**
- `core/engine/merge.go:36-37`은 `Deps.Pulls`나 기록된 PR 의도가 있으면 `mergePull`(141~)로 간다. 그 구현이 `core/engine/pull_landing.go` 전체다.
- `core/engine/main_merge.go:69-70`의 `publishMerge`도 `Deps.Pulls`가 있으면 `publishPull`로 간다.

1-2. **설계 발행과 위키 게시에 PR 분기가 있다.**
- `core/engine/goal_branch.go:193-194`와 `216-255`의 `publishDesignPull`
- `core/engine/wiki_publish.go:77`과 `96~`의 `publishWikiPull`
- 테스트 fixture `wikiPublishHost`는 `contract_wiki_publish_pull_test.go:35`에 정의되어 있고, `contract_wiki_publish_gc_test.go:42-81`과 `contract_wiki_publish_test.go:235`가 그것과 `Deps.Pulls`를 쓴다.

1-3. **PR 전용 실패와 질문이 있다.**
- 원격 필수 검사 실패 round: `core/engine/merge_gate.go:104-197`의 `pullCheckFailure`·`waitingPullChecks`·`remoteGate`·`remoteGateText`
- 저장소 거부를 merge `needs_input`으로 바꾸는 곳: `merge.go:155-161`, `mergeResult.Question`(`merge.go:23`)
- merge stage 답 재진입: `core/engine/answer.go:27`의 `last.Stage != "merge"` 조건

1-4. **정지 확인이 PR auto-merge를 끈다.** `core/engine/task_stop.go:182`의 `disableAttemptPulls`, `195-199`의 PR 의도 재fetch가 그렇다. 교체 대기 중 PR 대기 merge의 끄기·`held`는 `contract_rebuild_pending_test.go:177-178` 사례가 덮는다.

1-5. **게시 의도가 PR 필드를 갖는다.** `core/engine/main_merge.go:15-25`의 `pullIntent`와 `mergeValidated.Pull`·`Code`, `merge_gate.go:156-157`의 `v.Code` 사용이다.

1-6. **PR용 Git·gh 호출이 있다.**
- `core/gitops/push.go:73-121`: `RemoteBranchHead`·`FetchPullHead`·`JoinCommit`
- `core/gitops/hosting.go`: PR 목록·생성·auto-merge·병합·필수 검사·실패 로그 호출
- `core/engine/types.go:89-91`의 Git 인터페이스 세 메서드, `133-144`의 `Pulls` 인터페이스, `222`의 `Deps.Pulls`

1-7. **설정과 참가에 PR 모드가 있다.**
- `core/config/config.go:43`의 `Landing`, `123`·`302-303`·`346-347`의 기본값과 저장 생략, `396-397`의 검사
- `cmd/theora/run.go:36`의 `errRunLandingHosting`, `39`의 설정 오류 분류, `52-58`의 `hostingSetupError`, `73-82`의 `runHosting` PR 분기
- `cmd/theora/engine_host.go:257-263`: 참가 실패 오류에서 `hostingSetupError`의 이유를 꺼낸다.
- `cmd/theora/project.go:392`: `Landing` 원문을 보존한다.
- `cmd/theora/project_contract_test.go:126`: settings 보존을 `Landing`으로 확인한다.

1-8. **upstream이 없으면 엔진 소유 ref로 게시한다.**
- `core/engine/goal_branch.go`의 `goalHead`(15-24), `mainRemote`(26-41: upstream 없음을 빈 remote로 캐시), `localRef`(43), `resetMain`(45~), `refreshMain`의 로컬 분기(62~), `catchUpMain`(96~), `publishMain`의 CAS 분기(111~). 엔진 production의 `refs/theora` 사용은 이 파일뿐이다.
- `core/engine/main_merge.go`의 `refreshMergeMain`(58~)과 `advanceLocal`(120-129)의 로컬 따라잡기
- `core/engine/run_state.go:53`·`60`·`74`·`188-192`의 `LocalMainDiverged`와 `cmd/theora/state.go:102`의 `local_main_diverged` 키
- `core/gitops/integration.go:166-215`의 `CasRef`·`ErrSymbolicTheoraRef`·`RefHead`
- `core/gitops/goal_branch.go:21-24`: `IntegrationHead`의 엔진 ref 분기
- `cmd/theora/run.go:90-94`: 시작 때 엔진 ref 검사. `39`가 `ErrSymbolicTheoraRef`를 설정 오류로 분류한다.

이 때문에 게시·따라잡기·갈라짐·경합 규칙이 upstream 모드와 별도로 한 벌씩 더 있다.

1-9. **upstream을 만들어 줄 곳이 없다.**
- `project add`와 `project path`는 같은 `projectInstall`(`cmd/theora/project.go:326-356`, `153-155`)을 쓴다.
  - 저장소는 `projectTargetFor`(`cmd/theora/command_git.go:66~`)가 `gitops.InspectProject`(`core/gitops/repo.go:91-111`)로 연다. 이 함수는 branch head를 요구하지 않아 unborn 저장소도 연다.
  - 원격 판정은 `projectRemote`(`command_git.go:297-322`)다. 원격이 있으면 fetch한 추적 head와 로컬 head가 같을 때만 진행하고, 다르면 쓰기 전에 exit 2다. 원격이 없으면 `projectCommit`(`command_git.go:385-409`)이 로컬 CAS만 한다. unborn이면 첫 commit을 만든다(`371-383`).
- 엔진 참가의 `gitops.Open`(`repo.go:62-89`)은 `Head`(85)를 요구하므로 첫 commit이 없는 저장소는 열지 않는다. 이 계약은 바꾸지 않는다.
- DESIGN §10.2(10-cli.md:117)도 "원격이 없으면 로컬 CAS만 한다"고 적는다.
- 엔진 참가도 upstream이 없으면 로컬 모드로 간다(`run.go:90-94`).

1-10. **hosting 판정이 "upstream이 있으면 GitHub"이라고 가정한다.**
- `cmd/theora/run.go:99-117`의 `hostingEnabled`는 upstream 존재와 gh 확인만 본다.
- 1-9를 고쳐 로컬 origin을 만들면 upstream이 생긴다. 그러면 gh가 없는 PC에서 GitHub와 상관없는 프로젝트가 `gh_missing`이 된다. '처음 설정' gh 단계(`cmd/theora/console/console.js.d/24-inbox.js:25`)와 갱신마다 하는 재판정(`engine_host.go:248-249`)의 대상이 되어 버린다.
- 같은 판정을 쓰는 곳은 세 군데다.
  - `runHosting`
  - `retryHosting`(`run.go:143-155`): `engine.Git`을 넘기는데, 이 인터페이스에는 `GitHubRepo`가 없다(`core/engine/types.go:59-121`).
  - `goalIssues.hosting`(`cmd/theora/goal_issue.go:45-62`): `hostingRepository`는 `Upstream`만 갖는다(`cmd/theora/command_git.go:25-27`).
- `GitHubRepo`(`core/gitops/push.go:12-31`)는 조회 주소와 push 주소가 하나로 같아야 성공한다. `githubURL`(61-71)은 호스트를 보지 않는다.

1-11. **원격 설정이 있어도 upstream이 완전하지 않을 수 있다.**
- `Remote`(`push.go:150-166`)는 `branch.<b>.remote` 키 하나만 본다.
- `Upstream`(`push.go:122-147`)은 `%(upstream:remotename)`이 비면(예: `branch.<b>.merge`가 없음) 오류 없이 (`""`, false, nil)을 돌려준다(140-141). 추적 ref가 없으면 오류다(143-144).
- 지금은 false가 `no_upstream`·로컬 모드로 이어진다(`run.go:100-105`, `goal_branch.go:36-38`). 로컬 모드를 지우면 이 상태로 참가한 프로젝트는 게시할 원격이 없다.

1-12. **'처음 설정' gh 단계 문구에 PR이 있다.** 문구는 `24-inbox.js:25`의 `GitHub 작업(issue 사본·PR)에 gh (선택)`이고, 번역은 `core/lang/{en,ja,zh-Hans,zh-Hant}/notice.json:2`, 시나리오는 `cmd/theora/console_route_inbox_test.mjs:144`다.

1-13. **issue 연결은 저장소 없이 번호만 저장한다(바꾸지 않는 사실).**
- Goal의 연결은 `core/graph/model.go:13`의 `Issue int`다.
- 그 번호는 현재 Hosting으로 닫히거나 편집된다. 엔진은 `core/engine/goal_issue.go:87`, retro 카드는 `core/engine/retro_cards.go:230`·`262`·`267`, CLI 동기화는 `cmd/theora/goal_issue.go:134`·`266`이다.
- 켜진 hosting은 Repo 없이 gh 기본 저장소를 따른다(`run.go:86-89`, `goal_issue.go:39`). 그래서 이 Goal은 대상 저장소를 바꾸지 않는다(결정 3).

1-14. **DESIGN이 위 동작을 현재 규칙으로 적고 있다.**
- §2.1 `core/gitops` 행(02-dependencies.md:16)
- §4.3-1의 엔진 ref base(04-execution.md:57), 설계 발행 PR(61), 로컬 모드 fetch 생략(63)
- §4.3-6의 로컬 모드 따라잡기·CAS·갈라짐(131, 143, 149, 155)과 §4.3-6-6 PR 착륙 전체(157-181)
- §4.4 `needs_input`의 PR 문장(203), §4.7 재진입 표의 저장소 거부 행(280), §4.8 원격 필수 검사 round(326), §4.10 PR 정지 확인(397)
- §9.4의 엔진 ref·CAS(71, 75, 77), PR 브랜치·`JoinCommit`(79), 설계·위키 PR(85, 93)
- §9.5 hosting 판정(103), PR 참가(117)
- §10.2 project add(10-cli.md:117)
- §11.1 `project.landing`(11-config.md:34)
- §13.1 gh 호출 목록(13-security.md:13)
- §15.1 hosting·로컬 모드(15-engine.md:23), §15.4 판정 head(82)와 교체 대기 PR(107), §15.6 run.state 키(129)
- §18.4 '처음 설정' gh 단계(18-console.md:97), §18.11 로컬 main 갈라짐(411)
- `docs/core/TESTS.md`의 ConfigParsing·ConfigWrites(76, 79), TaskMerge·PullLanding(101-102), WikiPublish(125), LocalMain(129), Rebuild(154), RefPublication(183), HostingCommands(189), EngineParent(326)
- `docs/core/OPERATOR-BRIEF.md:20`·`38`의 엔진 소유 통합 ref 문장

**재사용할 것.**
- `PushCommit`(push.go:188), `Upstream`(122), `Remote`(150), `GitHubRepo`(12), `AdvanceBranch`(integration.go:100)
- `project add`의 저장소 열기 `InspectProject`와 원격 절차 `projectRemote`·`projectCommit`
- merge 4회 경합 루프 `publishDirect`(merge.go:69), `finishPublished`(main_merge.go:28)의 조상 판정, `finishDirectMerge`(merge.go:110)
- 설계 발행의 `designCommit`, 위키의 `CherryPickWiki`
- gh-default의 hosting 이유·재판정·재참가 경로

## 2. 게시 한 길

- `publishMain(ctx, remote, next)`는 `PushCommit(remote, next, branch)` 하나다. remote는 늘 비어 있지 않다. 참가가 완전한 upstream을 요구하기 때문이다(3절). 쓰지 않게 되는 old 인자는 뺀다.
- `merge`는 `mergeLocked` 하나다. `publishDirect`의 4회 루프, `finishPublished`의 조상 판정, `finishDirectMerge`의 게시 불명확 처리는 그대로 둔다.
- `refreshMain(remote)`는 fetch 하나다. `refreshMergeMain`의 CAS 경합 분기가 없어지므로 호출자는 `refreshMain`을 직접 부른다.
- 설계 발행은 `designCommit` → `publishMain`, 위키 게시는 `CherryPickWiki` → `publishMain`만 남는다. 열린 PR 때문에 1분 뒤 다시 보던 경로가 사라진다. 위키 충돌 `wiki_dropped` 규칙과 원본 ref `refs/theora-wiki/<run>`의 수명 규칙은 그대로다.
- 정지 확인(`checkStoppedPublication`)은 기록된 `merge_validated`의 조상 판정만 한다. 교체 대기의 merge는 mutex 대기 `held`만 남는다.
- merge stage는 질문을 만들지 않는다. `mergeResult.Question`과 answer 재진입의 merge 분기가 사라진다. DESIGN §4.4는 "`needs_input`은 implementer의 `ask_user`에서만 생긴다"로 바뀐다.

## 3. upstream 보장

### 3.1 `ensureUpstream`의 판정

- `cmd/theora`에 `ensureUpstream(ctx, repo upstreamRepository, project, branch string) (bool, error)`를 둔다. 첫 반환값은 upstream이 완전한지다.
- `upstreamRepository`는 `Remote`·`Upstream`·`AttachLocalOrigin` 세 메서드의 지역 인터페이스다(`command_git.go`).
  - `gitops.Open`의 `*gitops.Repo`와 `InspectProject`의 `*gitops.Repo` 모두 이를 만족한다. 세 메서드는 branch를 인자로 받으므로, branch 없이 연 `InspectProject` 저장소에서도 같게 동작한다.
  - `projectRepository`는 이 인터페이스를 포함하도록 넓힌다. 그래서 테스트 stub(`project_clone_contract_test.go`의 `projectStub`)도 같은 주입 경계로 이 세 메서드를 갖는다.
  - `engine.Git`은 넓히지 않는다.
- 판정은 두 갈래다.
  - **`branch.<b>.remote` 키가 있으면** 아무것도 쓰지 않고 `Upstream(branch)`의 존재 여부를 돌려준다. 사용자가 정한 원격이든, 엔진이 끝낸 초기화든 같다.
    - 키는 있는데 merge 설정이 없어 `Upstream`이 false를 주면 false다.
    - 추적 ref가 없어 `Upstream`이 오류를 주면 그 오류다.
    - 사용자 설정은 보정하거나 덮어쓰지 않는다(5-8).
  - **키가 없으면** `gitops`의 새 메서드 `AttachLocalOrigin(ctx, path, branch)`로 로컬 origin을 만든다(3.2). 그 결과를 돌려준다.

### 3.2 로컬 origin 초기화

`AttachLocalOrigin`은 아래 순서로 한다. 각 단계는 다시 실행해도 같은 결과다. 그래서 어느 단계에서 끊겨도 다음 호출이 처음부터 다시 해서 끝낸다. git config 쓰기는 키마다 git의 잠금 파일로 원자적이다.

1. `<project>/.theora/origin.git`이 없으면 `git init --bare`로 만든다. 있으면 bare 저장소인지 확인하고, 아니면 오류다.
2. 원격 `theora-local`이 없으면 그 절대 경로로 더한다. 같은 이름이 다른 주소를 가리키면 오류이고 원격을 바꾸지 않는다. 사용자의 다른 원격은 건드리지 않는다.
3. 첫 head를 고른다. `refs/theora/<branch>`가 commit을 가리키면 그것을 쓰고, 아니면 로컬 branch head를 쓴다. 둘 다 없으면(unborn) 여기서 멈추고 false를 돌려준다. 원격 키를 쓰지 않았으므로 다음 호출이 다시 한다.
4. `PushCommit(theora-local, head, branch)`. 앞선 중단으로 origin에 그 branch가 이미 있으면 non-force이므로, 같거나 후손일 때만 통과한다. 거부되면 오류이고 branch 설정을 쓰지 않는다.
5. `theora-local`을 fetch한다.
6. `branch.<b>.merge=refs/heads/<b>`를 쓴다.
7. 마지막으로 `branch.<b>.remote=theora-local`을 쓴다. 이 쓰기가 성공해야 true다.

- 완성되면 INFO `upstream: theora-local (created)`를 남긴다.
- 남은 `refs/theora/<branch>`는 지우지 않는다. 사용자 데이터를 지우지 않는다는 원칙 때문이다.
- `.theora/`는 `project add`가 `.gitignore`에 넣는 경로다(`cmd/theora/project.go:283`·`595`). 그래서 origin 저장소가 작업 tree에 잡히지 않는다.
- 새 Git 명령(`init --bare`, `remote add`, `config branch.*`)은 §9.1의 명령 경계·잠금·환경 규칙을 그대로 따른다.

### 3.3 호출 위치

- **엔진 참가:** `assembleProjectDeps`가 `gitops.Open`으로 연 저장소로, `runHosting` 앞에서 부른다. 지금 엔진 ref를 검사하던 자리(`run.go:90-94`)다. `Open`의 head 필수 계약은 그대로다.
  - 오류이거나 false면 그 프로젝트는 참가하지 못한다.
  - false는 고정 오류 `errRunUpstreamIncomplete`(`project.branch의 upstream이 완전하지 않다: branch.<b>.remote·merge와 추적 ref를 맞춘다`)로 기존 시작 검사 실패처럼 상태 행에 남는다. 다음 갱신이 다시 시도한다.
  - 그래서 참가한 엔진의 `mainRemote`는 늘 비어 있지 않다.
- **`project add`·`project path`(같은 `projectInstall`):** `projectTargetFor`가 `InspectProject`로 연 `target.repo`를 그대로 넘긴다. 첫 commit이 없어도 열린다.
  1. `projectRemote` 판정과 프로젝트 파일 쓰기보다 먼저 한 번 부른다. 원격 키가 없으면 여기서 origin이 생기고, add는 원격이 있는 저장소의 기존 절차를 그대로 탄다.
     - `theora-local`을 fetch하고, 추적 head(= 첫 head)와 로컬 head를 비교한다.
     - 다르면 프로젝트 파일·설정·목록을 쓰지 않고 exit 2다("원격과 맞춘 뒤 다시 실행"). 예를 들어 엔진 ref가 로컬 main보다 앞선 경우다. 사용자가 `git merge --ff-only theora-local/<b>`로 맞춘 뒤 다시 실행한다. 이미 만든 origin은 엔진 소유 `.theora/` 아래에 남고, 다음 add나 참가가 그대로 쓴다.
     - 같으면 add의 commit을 `theora-local`에 `PushCommit`한 뒤 로컬 CAS를 한다. 그래서 엔진 ref T 위에 add가 만든 commit A가 upstream head가 된다.
     - 이 호출의 오류는 프로젝트 파일을 쓰기 전이므로 add는 exit 1이고 프로젝트 파일·설정·목록을 쓰지 않는다.
  2. 첫 호출이 false였으면 add의 commit 뒤에 한 번 더 부른다.
     - unborn 저장소는 add가 만든 첫 commit을 origin에 올리고 true가 된다.
     - 사용자 원격의 추적 설정이 빠진 저장소는 여전히 false다. add는 지금처럼 성공한다(이미 원격 게시까지 끝났다). 끝에 `upstream이 완전하지 않아 엔진이 참가하지 못한다: git branch --set-upstream-to=<remote>/<b> <b>` 안내 한 줄을 출력한다.
     - 두 번째 호출의 오류는 그 내용을 출력하고 exit 1이다.

## 4. hosting 판정

- `hostingEnabled(ctx, repo, cfg, checkGh)`의 반환은 지금과 같은 (remote, reason, err)다. `hostingRepository`는 `Upstream`과 `GitHubRepo`를 갖는다. 판정 순서는 다음과 같다.
  1. upstream이 없으면 `no_upstream`이다. 참가한 프로젝트에서는 3.3 때문에 생기지 않고, 참가 전 프로젝트의 `goal add` 사본 판정에서만 나온다.
  2. `GitHubRepo(remote)`가 실패하면 `not_github`이고, 이때는 gh를 확인하지 않는다.
  3. gh 확인 실패는 지금처럼 `gh_missing`·`gh_login`이다.
  4. 모두 통과하면 켜짐(빈 이유)이다.
- **issue 대상 저장소는 바꾸지 않는다(결정 3).** `GitHubRepo`의 값은 판정에만 쓰고 host에 넘기지 않는다.
  - 켜진 host는 지금처럼 Repo 없는 `gitops.GitHub{ProjectPath}`다(`run.go:86-89`, `goal_issue.go:39`).
  - 저장된 Goal·retro 카드의 issue 번호(1-13)는 같은 gh 기본 저장소로 계속 닫히고 편집된다. 전환 절차가 필요 없다.
- 소비자 셋이 같은 판정을 쓴다.
  - `runHosting`
  - `retryHosting`은 `p.deps.Git` 대신 `gitops.Open`으로 연 저장소를 넘긴다. 참가한 프로젝트라 head가 있다.
  - `goalIssues.hosting`은 기존 `open`이 돌려주는 `gitops.Repo`를 그대로 넘긴다.
- 시작 INFO 형식 `upstream: <remote>|none; hosting: on|off; hosting_reason: <이유>`는 그대로다.
- 호스트의 재판정 대상은 지금처럼 `gh_missing`·`gh_login`뿐이다. '처음 설정'도 그 둘에만 gh 단계를 보인다. 그래서 `not_github`는 안내도 재확인도 없다.

## 5. 하지 않는 것

5-1. 보호된 main·PR 필수 저장소 지원. 그런 저장소는 push가 거부되어 `merge_raced`로 끝난다. 필요해지면 새 Goal로 다룬다.
5-2. 남은 `refs/theora/<branch>`, PR 브랜치, 열린 PR의 정리.
5-3. 로컬 origin을 다른 위치나 이름으로 바꾸는 설정.
5-4. `theora.budget.json`과 Budget commit(`budgetCodeCommit`). 단순화 설계안의 `no-run-limits` Goal이 다룬다. 이 Goal은 PR 경로의 `v.Code`만 지운다.
5-5. issue 사본의 내용·시점 변경(§19.7).
5-6. GitHub가 아닌 https 호스트의 구분. `githubURL`은 호스트를 보지 않으므로 `https://gitlab.com/o/r` 같은 주소는 `GitHubRepo`를 통과한다. 그런 프로젝트는 지금처럼 hosting이 켜지고 gh 호출 실패가 WARN으로 드러난다.
5-7. gh-default·pr-landing 설계 파일의 문장 수정. 설계 파일은 그 Goal의 기록이다.
5-8. 사용자가 정한 원격 설정의 보정. `branch.<b>.remote`는 있지만 merge 설정·추적 ref가 빠진 저장소는 엔진 참가가 `errRunUpstreamIncomplete`로 실패하고, 사람이 고친다. 엔진은 그 설정을 쓰지 않는다.
5-9. issue 사본을 push 대상 저장소에 고정하는 일과, 그 전제인 issue 연결에 저장소를 함께 기록하는 일. 저장된 번호의 전환 절차가 필요하므로 따로 다룬다(결정 3).
5-10. 엔진 참가의 `gitops.Open` head 필수 계약 완화. 첫 commit 없는 프로젝트는 지금처럼 참가하지 못하고, `project add`가 첫 commit을 만든다.

## 6. Task

Task는 차례로 의존한다. 각 Task 뒤에도 엔진이 빌드되고 돈다.
- `drop-pr-publish` 뒤: PR 모드에서도 설계·위키는 직접 게시된다.
- `drop-pr-merge` 뒤: `landing` 키는 버려지고 모든 프로젝트가 직접 게시한다. 로컬 모드도 이때까지는 그대로다.
- `local-origin`: 엔진 ref 제거와 origin 생성이 한 번에 바뀌어야 하므로 한 Task로 둔다.

Task가 셋이므로 등록 때 `goal-review`가 붙는다. 금지어 검사: Task id와 새 이름(`drop-pr-publish`·`drop-pr-merge`·`local-origin`·`ensureUpstream`·`upstreamRepository`·`AttachLocalOrigin`·`errRunUpstreamIncomplete`·`not_github`·`NoUpstreamCreatesLocalOrigin`)은 DESIGN §3.2 금지어를 포함하지 않는다.

1. **`drop-pr-publish` — 설계·위키 게시의 PR 분기를 없앤다** (~−150)
   - 읽을 것: 이 설계 §0·§2·§5, DESIGN §4.3-1, §9.4, §15.4, §3
   - Gaps: 1-2, 1-14(§4.3-1 설계 발행 PR 문장, §9.4 설계·위키 PR 문장, §15.4 위키 PR 대기 문장, TESTS.md WikiPublish·PullLanding의 설계 PR 부분)
   - 완료 조건 테스트:
     - `TestGoalDesignPublication`: `Deps.Pulls`가 있어도 설계가 직접 push로 main에 들어가고 PR 호출이 0회다.
     - `TestWikiPublish`: 같은 조건에서 위키가 직접 cherry-pick·push되고 PR 호출이 0회다. `wikiPublishGC`는 PR 모드(`BEHIND`·`DIRTY`) 사례를 지우고, direct 사례로 reflog 만료·GC 뒤에도 같은 원본으로 게시됨을 확인한다.
     - `contract_design_landing_test.go`의 PR 사례와 `contract_wiki_publish_pull_test.go`를 지운다. 그 파일의 `wikiPublishHost`를 쓰던 곳(`contract_wiki_publish_gc_test.go`·`contract_wiki_publish_test.go`)도 함께 고친다.
   - Allowed paths: `core/engine/`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`
   - touches: `core/engine/goal_branch.go`, `core/engine/wiki_publish.go`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`
   - deps: none
   - checks:
     - `["go","test","./core/engine","-run","^(TestGoalDesignPublication|TestWikiPublish)$","-count=1"]`

   brief — why: 설계·위키 게시가 PR 대기 때문에 main 반영을 1분 단위로 미룬다. what: 두 게시가 Task 병합과 같은 `publishMain` 한 길을 쓴다. how: 기존 `designCommit`·`CherryPickWiki` → `publishMain` 경로만 남긴다.

2. **`drop-pr-merge` — Task 병합의 PR 착륙과 PR 모드 설정을 없앤다** (~−950)
   - 읽을 것: 이 설계 §0·§2·§5, DESIGN §4.3-6, §4.4, §4.7, §4.8, §4.10, §9.4, §9.5, §11.1, §13.1, §15.1, §15.4, §18.4, §3. 화면 문구는 [UI 디자인 기준](../../docs/core/ui-design-standard.md) §8과 [UI/UX 원칙](../../docs/core/uiux-principles.md) §6을 따른다.
   - Gaps: 1-1, 1-3, 1-4, 1-5, 1-6, 1-7, 1-12, 1-14(§4.3-6-6, §4.4, §4.7 재진입 표의 저장소 거부 행, §4.8 원격 필수 검사, §4.10 PR 정지 확인, §9.4 PR 브랜치·`JoinCommit`, §9.5 PR 참가, §11.1, §13.1, §15.1의 `landing: pr` 참가 실패 문장, §15.4 교체 대기 PR, §18.4 gh 단계 문구, TESTS.md ConfigParsing·ConfigWrites·PullLanding·Rebuild·RefPublication·HostingCommands·EngineParent의 PR 부분)
   - 언어 영역: 기존 키가 있는 `notice.json`
   - 완료 조건 테스트:
     - `TestTaskMerge`: 기존 직접 게시 사례가 그대로 통과한다. `TestPullLanding`(`contract_pull_landing_test.go`)과 `pull_fixture_test.go`는 지운다.
     - `TestTaskStop`: merge 중 정지 확인이 PR 호출 없이 조상 판정만으로 done 또는 미게시를 정한다.
     - `TestAnswerContinuation`: implement 질문의 답 재진입은 그대로다. merge stage `needs_input` run에 답을 붙여도 재진입하지 않는다.
     - `TestRebuild`: `RebuildWaitingPull`·`RebuildPullLandsDuringStop`을 지운다. mutex 대기 merge의 `held`와 같은 candidate 재진입 사례는 그대로 통과한다.
     - `TestConfigParsing`: `{"project":{"branch":"main","landing":"pr"}}`이 오류 없이 로드되고 `cfg.Unknown`에 `project.landing` 경로가 하나 남는다. Config에는 landing 필드가 없다.
     - `TestEngineParent/hostingGitCases`: `pr-*` 사례를 지우고, 나머지 upstream·gh 인증 판정 사례는 그대로 통과한다.
     - `TestProjectAdd`: settings 보존 사례가 `landing` 대신 남는 다른 프로젝트 설정(`harness_contract`)으로 보존을 확인한다.
     - `TestConsoleNavigation`의 inbox 시나리오: gh 단계 문구가 `GitHub 작업(issue 사본)에 gh (선택)`이다.
     - `TestLanguageTables`: 새 키가 네 언어의 `notice.json`에 있고 옛 키는 없다.
     - `TestHostingCommands`: issue 호출 사례만 남는다.
     - `TestRefPublication`·`TestGitSafety`: `JoinCommit`·`RemoteBranchHead`·`FetchPullHead` 사례를 지운다.
   - Allowed paths: `core/engine/`, `core/gitops/hosting.go`, `core/gitops/push.go`, `core/gitops/command_contract_test.go`, `core/gitops/safety_contract_test.go`, `core/config/config.go`, `core/config/contracts_test.go`, `cmd/theora/run.go`, `cmd/theora/engine_host.go`, `cmd/theora/project.go`, `cmd/theora/project_contract_test.go`, `cmd/theora/git_read_contract_test.go`, `cmd/theora/engine_host_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console/console.js.d/24-inbox.js`, `cmd/theora/console_route_inbox_test.mjs`, `core/lang/`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/11-config.md`, `docs/core/design/13-security.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`
   - touches: `core/engine/pull_landing.go`, `core/engine/merge.go`, `core/engine/main_merge.go`, `core/engine/merge_gate.go`, `core/engine/task_stop.go`, `core/engine/answer.go`, `core/engine/types.go`, `core/gitops/hosting.go`, `core/gitops/push.go`, `core/config/config.go`, `cmd/theora/run.go`, `cmd/theora/engine_host.go`, `cmd/theora/project.go`, `cmd/theora/console/console.js.d/24-inbox.js`, `core/lang/en/notice.json`, `core/lang/ja/notice.json`, `core/lang/zh-Hans/notice.json`, `core/lang/zh-Hant/notice.json`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/11-config.md`, `docs/core/design/13-security.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`
   - deps: `drop-pr-publish`
   - checks:
     - `["go","test","./core/engine","-run","^(TestTaskMerge|TestTaskStop|TestAnswerContinuation|TestFakeGitContract|TestRebuild)$","-count=1"]`
     - `["go","test","./core/gitops","-run","^(TestHostingCommands|TestRefPublication|TestGitSafety)$","-count=1"]`
     - `["go","test","./core/config","-run","^TestConfigParsing$","-count=1"]`
     - `["go","test","./cmd/theora","-run","^(TestEngineParent|TestProjectAdd|TestConsoleNavigation|TestLanguageTables)$","-count=1"]`

   brief — why: 쓰이지 않고 검증된 적도 없는 opt-in PR 착륙이 병합·정지·질문·재진입·교체 대기 규칙마다 두 번째 경로를 만든다. what: Task 병합은 `mergeLocked` 하나이고, PR 관련 설정·호출·기록·화면 문구가 없다. how: 기존 직접 게시 루프와 조상 판정을 그대로 쓰고, PR 분기·인터페이스·`hostingSetupError`를 지운다.

3. **`local-origin` — 엔진 소유 ref 대신 로컬 bare origin을 쓴다** (~+220 / −250)
   - 읽을 것: 이 설계 §0·§3·§4·§5, DESIGN §2.1, §4.3-1, §4.3-6, §9.1, §9.4, §9.5, §10.2, §15.1, §15.4, §15.6, §18.4, §18.11, §19.7, §3
   - Gaps: 1-8, 1-9, 1-10, 1-11, 1-13(바꾸지 않음을 테스트로 고정), 1-14(§2.1, §4.3-1 엔진 ref base·로컬 fetch 생략, §4.3-6 로컬 모드 문장, §9.4 엔진 ref·CAS, §9.5 hosting 판정, §10.2, §15.1, §15.4 판정 head, §15.6 run.state 키, §18.4 안내하지 않는 이유, §18.11 로컬 main 갈라짐, TESTS.md TaskMerge·LocalMain·RefPublication·EngineParent의 엔진 ref 부분, OPERATOR-BRIEF의 엔진 소유 통합 ref 문장)
   - 언어 영역: 새 키(`errRunUpstreamIncomplete`, add 안내 한 줄)는 기존 project add·시작 검사 문구가 있는 `cli.json`
   - 완료 조건 테스트:
     - `TestProjectAdd`의 새 사례 `NoUpstreamCreatesLocalOrigin`:
       - 원격 없는 저장소를 add하면 `.theora/origin.git`이 bare이고, upstream이 `theora-local/<branch>`이며, 그 head가 add의 commit과 같다.
       - 같은 저장소를 다시 add하면 원격·설정이 바뀌지 않는다.
       - `branch.<b>.remote`가 이미 있는 저장소에는 `theora-local`을 만들지 않는다.
       - `refs/theora/main`=T=로컬 main인 저장소에서 add가 `.gitignore`·gate commit A를 만들면, `theora-local/main`이 A이고 A의 부모가 T다.
       - `refs/theora/main`=T가 로컬 main보다 앞서고 add가 commit을 만들어야 하면, exit 2이고 프로젝트 파일·설정·목록을 쓰지 않는다. `theora-local/main`은 T다.
       - `git init`만 한 unborn 저장소(실제 `InspectProject` 경로)를 add하면 첫 commit 뒤 upstream이 `theora-local/<branch>`다.
       - `branch.main.remote=origin`만 있고 merge 설정이 없는 저장소를 add하면, 지금처럼 성공하고 안내 한 줄이 출력된다. `branch.main.*` 설정은 바뀌지 않는다.
     - `TestEngineParent/hostingGitCases`의 새 사례:
       - (a) upstream이 없고 `refs/theora/main`이 로컬 main보다 앞선 프로젝트가 참가하면, `theora-local/main` head가 그 엔진 ref head와 같고 이유가 `not_github`다. gh 확인은 호출되지 않는다.
       - (b) `theora-local`이 다른 주소를 가리키면 참가가 실패하고 원격이 바뀌지 않는다.
       - (c) GitHub 주소 upstream이고 gh가 성공하면 hosting이 켜지고, 넘긴 host의 `Repo`가 비어 있다(gh 기본 저장소).
       - (d) 조회 주소와 push 주소가 다른 GitHub upstream은 `not_github`이고 gh 확인이 호출되지 않는다.
       - (e) 중단된 초기화: origin push와 `branch.main.merge`까지 쓰였고 `branch.main.remote`가 없는 프로젝트가 참가하면 초기화를 끝내고 upstream이 `theora-local/main`이며 head가 바뀌지 않는다.
       - (f) origin의 branch가 첫 head의 조상이 아니면 참가가 실패하고 `branch.main.remote`·`merge`를 쓰지 않는다.
       - (g) `branch.main.remote=origin`만 있고 merge 설정이 없는 프로젝트가 참가하면 `errRunUpstreamIncomplete`로 실패한다. `branch.main.*`와 원격 목록이 바뀌지 않고 `theora-local`도 생기지 않는다.
     - `TestGoalCommands`의 issue hosting 사례: 켜진 판정의 host는 주입한 host 그대로이고 저장소를 바꾸지 않는다. `not_github` upstream이면 사본을 만들지 않는다.
     - `TestEngineHost`: `not_github` 참가 프로젝트는 갱신마다 다시 판정하지 않는다. `gh_login` 재판정은 `gitops.Open`으로 연 저장소로 켜짐을 알아내 재참가한다.
     - `TestLanguageTables`: 새 키가 네 언어의 `cli.json`에 있다.
     - `TestLocalMain`: `MergeLandsOnTheoraRefWithoutUpstream`·`LocalModeDivergedMainWarns`를 지운다. `LocalModeDirtyCheckoutDelaysAdvance`·`LocalMainAncestryRetry`는 upstream fixture로 옮겨 같은 전진 규칙을 확인한다.
     - `TestRefPublication`: `CasRef`·`RefHead` 사례를 지우고, `IntegrationHead`가 upstream이 없을 때 로컬 branch head를 돌려주는지 확인한다.
   - Allowed paths: `core/engine/`, `core/gitops/`, `core/lang/`, `cmd/theora/run.go`, `cmd/theora/project.go`, `cmd/theora/state.go`, `cmd/theora/command_git.go`, `cmd/theora/goal_issue.go`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/project_clone_contract_test.go`, `cmd/theora/git_read_contract_test.go`, `cmd/theora/git_command_contract_test.go`, `cmd/theora/goal_issue_contract_test.go`, `cmd/theora/engine_host_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/02-dependencies.md`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `docs/core/OPERATOR-BRIEF.md`
   - touches: `core/engine/goal_branch.go`, `core/engine/main_merge.go`, `core/engine/run_state.go`, `core/engine/types.go`, `core/gitops/integration.go`, `core/gitops/goal_branch.go`, `core/gitops/push.go`, `cmd/theora/run.go`, `cmd/theora/project.go`, `cmd/theora/state.go`, `cmd/theora/command_git.go`, `core/lang/en/cli.json`, `core/lang/ja/cli.json`, `core/lang/zh-Hans/cli.json`, `core/lang/zh-Hant/cli.json`, `docs/core/design/02-dependencies.md`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `docs/core/OPERATOR-BRIEF.md`
   - deps: `drop-pr-merge`
   - checks:
     - `["go","test","./core/engine","-run","^(TestTaskMerge|TestLocalMain|TestGoalDesignPublication|TestWikiPublish|TestFakeGitContract|TestRebuild)$","-count=1"]`
     - `["go","test","./core/gitops","-run","^(TestRefPublication|TestGitSafety)$","-count=1"]`
     - `["go","test","./cmd/theora","-run","^(TestProjectAdd|TestEngineParent|TestGoalCommands|TestEngineHost|TestLanguageTables)$","-count=1"]`

   brief — why: upstream이 없을 때만 쓰는 엔진 ref CAS가 게시·따라잡기·갈라짐·경합 규칙을 한 벌 더 만든다. 그리고 upstream을 만들면 "upstream이 있으면 GitHub"이라는 가정 때문에 GitHub 없는 프로젝트에 gh 안내가 뜬다. what: 엔진에 참가한 모든 프로젝트가 완전한 upstream으로 push 한 길을 쓴다. upstream이 없으면 엔진이 만든 로컬 bare origin이 upstream이다. hosting은 push 대상이 GitHub 저장소로 확인될 때만 켜고, issue 대상 저장소는 바꾸지 않는다. how: `project add`(`InspectProject` 저장소)와 엔진 참가(`Open` 저장소)가 같은 `ensureUpstream`을 부른다. 원격 키가 있으면 쓰지 않고 `Upstream`의 완전성만 본다. 키가 없으면 엔진 ref head를 이어받는 origin을 만들고, `branch.<b>.remote`를 마지막에 써서 완료 표식으로 삼는다. 세 hosting 소비자는 `GitHubRepo`를 gh 확인보다 먼저 보는 한 판정을 쓴다.
