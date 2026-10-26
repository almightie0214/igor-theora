# GitHub 작업을 gh 하나로 하고 없으면 설치를 안내한다 (gh-default)

GitHub 작업(엔진의 Goal issue 사본·PR 착륙, 비서의 issue·PR 읽기·쓰기)의 기본 경로를 `gh` 하나로 둔다. MCP 서버 없이도 된다. 새 설치의 비서 규칙은 늘 허용할 gh 작업을 나열해 묻지 않고 허용한다. 원격이 있는 프로젝트에서 gh가 없거나 로그인이 안 돼 있으면 "처음 설정" 안내에 gh 설치·로그인 단계가 보이고, 설치·로그인 뒤 다시 확인 한 번으로 원격 작업이 켜진다. 실행 중에 설치한 도구를 비서·implementer 명령이 못 찾는 문제도 같은 PATH 재읽기로 푼다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션): 마지막으로 일반 GitHub 쓰기의 위험(`--body-file`로 로컬 파일 업로드 가능)을 듣고 "A로 가자. issue·PR 생성·댓글·수정·닫기, 리뷰·ready, 실행 재시도·취소, 워크플로 실행도 묻지 않고 허용해." 그 전에, GitHub MCP와 gh의 차이를 확인한 뒤 "그럼 mcp가 없어도 되도록 일단 gh를 기본값으로 만들어놓자. 허용할거 다 허용해놓고. 굳이 mcp를 쓸 필요가 없네." 이어서 "어차피 허용할 권한에 대해서는 굳이 물어보지 않게끔 잘 허용해놓자고." 이 결정으로 MCP 원격 작업 초안(hosting-choice)은 등록하지 않고 접었다. GitLab은 넣지 않는다.

지금의 동작(코드 확인, origin/main `f3e82726`):

- 엔진의 원격 작업은 이미 gh 하나다(`core/gitops/hosting.go`의 `GitHub`, `Executable` 칸이 비면 `"gh"`). `runHosting`·`hostingEnabled`(cmd/theora/run.go)는 upstream이 있고 `ghAuthStatus`(`exec.CommandContext(ctx, "gh", "auth", "status")`)가 성공하면 hosting을 켜고, 아니면 조용히 끈다(시작 로그 `upstream: …; hosting: off` 한 줄). 꺼진 이유는 남지 않는다. `landing: "pr"`은 hosting이 꺼져 있으면 `runHosting`이 오류를 돌려 프로젝트 참가(`enter`)가 실패하고, 호스트 `include`는 `unavailable`과 오류 문자열만 기록하며 다음 갱신에 참가를 다시 시도한다. hosting 소비자는 `runHosting`과 Goal issue 사본의 `goalIssues.hosting`(cmd/theora/goal_issue.go)이다. hosting 계약 검사는 `git_read_contract_test.go`의 `hostingGitCases`(`TestEngineParent`)다.
- gh는 `exec.LookPath`로 찾으므로 설치 전에 뜬 프로세스는 PATH가 옛 값이라 설치 뒤에도 못 찾는다. 비서·implementer의 명령도 같다: 모두 `core/agent`의 `commandExecutor.RunCommand` → `gate.RunCommand`(`exec.CommandContext(argv[0])`, 환경은 `gate.Environment`가 프로세스 PATH를 그대로 넘김)를 지난다. G-414 `git-guide`가 git에 대해 레지스트리 시스템·사용자 Path를 다시 읽어 PATH 앞에 붙이는 탐색(`gitops.Executable`)을 만들었다(done).
- 비서 규칙: 새 설치 기본값(`config.DefaultAssistant`, 검사 `checkAssistantDefaults`는 `TestHarnessConfiguration`의 사례)은 `theora status`·`theora usage` 허용, `theora task` 묻기뿐이다. 규칙 판정(`assistantRuleDecision`)은 deny > ask > allow이고 원래 argv의 앞부분만 비교한다(`argvAllowed`). 그래서 `["gh"]` 전체 허용에 하위 명령 묻기를 덧대면 `gh api -X DELETE …`(API로 저장소 삭제), `gh repo edit --visibility public`, `gh alias set --shell`과 그 별칭, 설치된 확장 명령, 전역 플래그를 앞에 둔 `gh -R x secret …`이 묻지 않고 통과하고, 반대로 `gh auth status`·`gh secret list` 같은 조회까지 묻게 된다. 규칙에 없는 실행은 `review`(판정)이며 G-413 뒤에는 Jev가 아니면 승인 요청이다. 외부 글로 오염된 대화는 allow도 `review`다(`assistantDecision`).
- 비서 명령 환경은 `APPDATA`·`USERPROFILE`·`PATH`를 넘기므로 gh의 로그인 정보를 그대로 쓴다.
- 운영 홈(2026-10-26): gh 2.94.0 설치·로그인됨. 운영자가 결정 직후 넣은 넓은 규칙(`["gh"]` allow + 하위 명령 ask 8개)을, 리뷰 지적(상위 접두 허용은 중간 플래그·별칭·옵션으로 우회됨) 뒤 끝 명령 규칙 90개를 거쳐, 리뷰 지적(끝 명령 뒤 인자로 토큰 출력·임의 실행) 뒤 조회 기준 규칙 54개를 거쳐, 사용자 결정(일반 쓰기도 묻지 않음) 뒤 아래 결과 1의 규칙 84개(프로젝트 안·밖 × 42)로 바꿨다(콘솔 `/settings/assistant/rule`). gh 2.94.0은 하위 명령 앞의 `-R`과 내장 별칭 `pr co`를 받고, `config get oauth_token`은 저장된 토큰을 출력하며, `repo clone`은 `--` 뒤 인자를 git에 넘긴다.
- G-414 `roles-empty`가 inbox 맨 위 "처음 설정" 항목(run.state → snapshot 엔진 행 → inbox)을, `branch-choice`가 "프로젝트 설정이 바뀌면 호스트가 그 프로젝트를 퇴장 후 다시 참가" 경로를 만든다.

결과(착륙 뒤 참이어야 하는 것):

1. 새 설치의 비서 기본 규칙(`DefaultAssistant`)은 두 묶음의 gh 끝 명령만 allow한다(프로젝트 안·밖 둘 다). 상위 그룹(`gh issue` 등)은 나열하지 않으므로 하위 명령 앞 플래그(`gh issue -R o/r delete`)·내장 별칭(`gh pr co`)은 어느 규칙에도 맞지 않는다. 나열하지 않은 gh는 모두 지금의 판정을 거친다(Jev가 켜져 있으면 판정이 정하고, 아니면 G-413대로 승인 요청). 외부 글로 오염된 대화에서는 두 묶음도 지금처럼 판정을 거친다(`assistantDecision`). 묻기 예외 규칙은 없다.
   - **조회 묶음(기준으로 고름, 27개).** 기준: 어떤 인자를 붙여도 GitHub나 외부로 쓰거나 보내지 않고, 사용자 파일을 바꾸지 않고, 인자를 다른 프로그램에 넘기지 않고, 자격 정보를 출력하지 않는 끝 명령. gh 자신의 캐시 기록(`run view --log`의 로그 캐시)과 `--web`의 브라우저 열기는 허용한다(사용자 파일 변경·외부 전송이 아님). 목록: `gh status`; `gh issue list`·`view`·`status`; `gh pr list`·`view`·`status`·`diff`·`checks`; `gh run list`·`view`·`watch`; `gh workflow list`·`view`; `gh search issues`·`prs`·`repos`·`code`·`commits`; `gh repo view`·`list`; `gh release list`·`view`; `gh label list`; `gh extension list`; `gh secret list`(이름만); `gh variable list`(비밀 아닌 변수).
   - **일반 쓰기 묶음(사용자 결정, 15개).** 결정의 항목마다 끝 명령: issue 생성·댓글·수정·닫기 → `gh issue create`·`comment`·`edit`·`close`·`reopen`; PR 생성·댓글·수정·닫기 → `gh pr create`·`comment`·`edit`·`close`·`reopen`; 리뷰·ready → `gh pr review`·`ready`; 실행 재시도·취소 → `gh run rerun`·`cancel`; 워크플로 실행 → `gh workflow run`. 받아들인 위험: 이 명령들의 `--body-file`·`-F` 등으로 로컬 파일 내용을 GitHub에 올릴 수 있고, `gh pr close --delete-branch`로 PR 브랜치(로컬·원격)를 지울 수 있다(앞부분 비교로 옵션을 막을 수 없음, GitHub의 지운 브랜치는 PR 화면에서 되살릴 수 있다). 오염된 대화의 판정은 남는다. `gh pr merge`는 결정 목록에 없어 판정에 남는다.
   - 나열하지 않은 것(판정): `gh pr merge`(`--admin`·`--delete-branch`를 가를 수 없음), 로컬 쓰기(`repo clone`, `run download`, `release download`, `pr checkout`, `issue develop`), 인자 넘김(`repo clone -- --config=core.sshCommand=…`, `gh api`), 자격 출력(`config get oauth_token`, `auth status --show-token`), 삭제·이전(`issue delete`·`transfer`, `run delete`), 그 밖의 관리(alias·extension 설치·실행, 저장소 설정·삭제, secret·variable 변경, ssh·gpg 키).
   - 규칙 표는 하나이며 두 묶음의 기준·결정과 이유를 DESIGN에 적는다. 새 끝 명령은 조회 기준을 만족하거나 사용자가 쓰기 묶음에 넣기로 정했을 때만 더한다. 기존 홈의 rules는 바꾸지 않는다.
2. 실행 중 설치한 도구를 찾는 길은 하나다: G-414의 레지스트리 Path 읽기를 `gitops`의 공개 함수(`RefreshPath`: 레지스트리 시스템·사용자 Path를 읽어 프로세스 PATH에 없는 폴더를 뒤에 더함)로 두고, `gitops.Executable`을 이름을 받는 탐색으로 넓혀(못 찾으면 `RefreshPath` 후 다시 찾기, 이름별 설치 안내 문구) git·gh가 쓰며, `core/agent`의 `commandExecutor.RunCommand`는 실행 파일 없음(`exec.ErrNotFound`)이면 `RefreshPath` 뒤 한 번 다시 실행한다. 그래서 설치 전에 뜬 UI·엔진도 gh를 찾고, 비서·implementer가 실행 중 설치된 도구를 쓸 수 있다.
3. hosting 판정은 이유를 돌려준다: `no_upstream`(upstream 없음, 안내 없음), `gh_missing`(gh를 못 찾음), `gh_login`(`gh auth status` 실패), 켜짐. `ghAuthStatus`·`gitops.GitHub.run`은 2의 탐색으로 gh를 찾는다. 이유는 시작 로그 한 줄과 `landing: "pr"` 시작 오류(이유를 담은 오류 값)에 실린다. 호스트는 등록 프로젝트마다 이 이유를 상태 행에 두며, 참가에 성공한 프로젝트는 판정 결과로, `landing: "pr"`이라 참가에 실패한 프로젝트는 그 오류 값으로 같은 칸을 채운다(`/api/projects` 엔진 행의 프로젝트 관측). `goalIssues.hosting`도 같은 판정을 쓴다.
4. "처음 설정" 항목은 등록 프로젝트 중 이유가 `gh_missing`·`gh_login`인 것이 있으면 선택 단계 하나를 더 보인다: "GitHub 작업(issue 사본·PR)에 gh: `winget install --id GitHub.cli -e --source winget` 뒤 `gh auth login`"과 해당 프로젝트 이름, "다시 확인" 버튼. 이유가 풀리면 이 단계만 사라진다.
5. "다시 확인"은 콘솔 쓰기 `/engine/wake` 하나로, 로그인 뒤 엔진을 깨우는 기존 `connectProjectWake`(`wakeAccountProjects`)를 등록 프로젝트에 부른다(쓰기 경계·Origin 검사는 `/engine/start`와 같다). 호스트는 갱신마다 이유가 `gh_missing`·`gh_login`인 참가 프로젝트만 판정을 다시 해 켜짐이면 G-414의 퇴장·재참가 경로로 새 hosting과 함께 다시 참가시킨다. 참가에 실패한 `landing: "pr"` 프로젝트는 지금처럼 갱신마다 참가를 다시 시도하므로 gh가 생기면 그대로 참가한다. 켜진 프로젝트는 다시 판정하지 않는다.

확인(운영자, 착륙 뒤):

- 새 Windows 사용자(gh 없음)에서 GitHub 원격 저장소를 `landing: "pr"`과 기본 push 두 경우로 추가 → 둘 다 "처음 설정"에 gh 단계와 프로젝트 이름 → winget 설치·`gh auth login` → 다시 확인 → 단계가 사라지고 push 프로젝트는 다음 Goal 등록에 issue 사본이, pr 프로젝트는 참가가 된다.
- 새 홈에서 설계 대화의 비서에게 "열린 PR 목록 보여줘"·"이 issue에 댓글 달아줘" → 승인 없이 gh로 실행되고, `gh api -X DELETE …`·`gh repo edit --visibility public`는 판정(Jev가 아니면 승인 카드)을 거친다.

## 1. 부족한 것

1-1. 새 설치의 비서 규칙에 gh가 없어 조회·일반 쓰기 gh 작업도 판정·승인을 거치고, 앞부분 비교에서는 끝 명령 나열만 권한 경계가 된다.
1-2. 실행 파일을 프로세스 PATH로만 찾아, 실행 중 설치한 gh·도구를 UI·엔진·비서·implementer가 못 찾는다.
1-3. hosting이 꺼진 이유가 남지 않고(참가 실패한 pr 프로젝트 포함), gh 설치·로그인 안내와 다시 확인 경로가 없다.

## 2. 변경

### 2.1 `gh-rules`

- `core/config/assistant.go`의 `DefaultAssistant`에 결과 1의 규칙을 더한다(규칙 표 하나). `checkAssistantDefaults` 기대값을 같은 표로 고친다. DESIGN §11의 assistant 기본값 단락과 §20의 비서 규칙 설명에 gh 기본 규칙과 이유를 적는다.

### 2.2 `gh-guide`

- `core/gitops`: 레지스트리 Path 읽기를 `RefreshPath`로 두고 `Executable`을 이름을 받게 넓힌다(git 호출자 그대로). `GitHub.run`은 `Executable`이 비면 탐색 결과를 쓴다.
- `core/agent/types.go`의 `commandExecutor.RunCommand`: 실행 파일 없음이면 `gitops.RefreshPath` 후 한 번 다시 실행한다(`agent → gitops`는 G-414가 허용).
- `cmd/theora/run.go`: `ghAuthStatus`가 탐색한 gh로 실행하고, `hostingEnabled`가 결과 3의 이유를, `runHosting`이 이유를 담은 오류 값을 돌려준다. `cmd/theora/goal_issue.go`의 `goalIssues.hosting`은 바뀐 서명을 따른다.
- `cmd/theora/engine_host.go`: 상태 행에 hosting 이유(참가 성공은 판정, pr 참가 실패는 오류 값). `update`마다 이유가 `gh_missing`·`gh_login`인 참가 프로젝트만 다시 판정해 켜짐이면 `leave` 후 재참가.
- 콘솔: snapshot 엔진 행의 프로젝트 관측에서 이유를 읽어 "처음 설정" 항목(`24-inbox.js`)에 결과 4의 단계, `/engine/wake` 쓰기(`console_write.go`, 경로 표 §18).

## 3. 하지 않는 것

- MCP 원격 작업 구현·방식 선택(hosting-choice)은 하지 않는다. 비서의 MCP 연결 기능과 운영 홈의 `mcp.json`은 그대로 둔다.
- gh를 Theora가 설치하지 않는다(안내만). GitLab·glab은 넣지 않는다.
- 규칙 비교 방식(argv 앞부분)·플래그·별칭 정규화는 바꾸지 않는다. 끝 명령 나열로 경계를 정한다.
- `gh api`의 method별 허용, 엔진 implementer의 `run_allow`, gate 명령의 PATH는 바꾸지 않는다.
- 기존 홈의 assistant rules를 고치는 전환 코드는 없다(운영 홈은 운영자가 넣었다).
- 켜진 hosting의 주기적 재확인(로그아웃 감지)은 하지 않는다. 지금처럼 요청 실패가 드러낸다.

## 4. Task

`gh-rules`는 독립이다. `gh-guide`는 G-414의 `git-guide`(탐색 함수·`agent → gitops`), `roles-empty`("처음 설정" 항목), `branch-choice`(재참가 경로) 뒤다. 공유 파일(`core/lang/`·`docs/core/TESTS.md`, G-414와 `cmd/theora/run.go`·`engine_host.go`·`24-inbox.js`·`core/gitops/repo.go`)은 다른 항목을 고치며 병합 충돌은 해당 Task의 round가 푼다. Task가 둘이라 등록 때 `goal-review` Task가 붙는다.

1. **`gh-rules` — 새 설치의 비서 규칙이 늘 허용할 gh 작업을 묻지 않는다** (production 약 60줄). 읽기: 이 설계 §0~3, DESIGN §11 assistant, §20 비서 규칙·판정. 코드: `core/config/assistant.go`의 `DefaultAssistant`, `core/config/contracts_test.go`의 `checkAssistantDefaults`, `core/agent/assistant_policy.go`의 `Decide`·`assistantRuleDecision`, `core/agent/tools.go`의 `argvAllowed`. 부족한 것: 1-1. 완료 조건: §0 결과 1이 반영되고, `checkAssistantDefaults`가 새 표와 같으며, `TestAssistantPolicy`에 기본 규칙으로 조회 `gh pr list --json number`·`gh run view 1 --log`·`gh secret list` → allow, 일반 쓰기 `gh issue comment 1 -b x`·`gh pr create --title t --body-file f`·`gh pr close 1 --delete-branch`·`gh workflow run ci` → allow(받아들인 위험 포함), 판정(규칙 없음) — `gh pr merge 1 --admin`, 로컬 쓰기 `gh repo clone o/r`·`gh pr co 1`, 인자 넘김 `gh repo clone o/r d -- --config=core.sshCommand=x`·`gh api -X DELETE repos/o/r`, 자격 출력 `gh config get oauth_token`·`gh auth status --show-token`, 삭제 `gh issue delete 1`, 앞 플래그 `gh issue -R o/r delete 1` — 사례가 프로젝트 안·밖 모두 있고, 오염된 대화에서 일반 쓰기가 판정으로 가는 사례(`assistantDecision`)가 있다. 리뷰 전 필수 검사: `go test ./core/config -run '^TestHarnessConfiguration$' -count=1`, `go test ./core/agent -run '^TestAssistantPolicy$' -count=1`. 변경 허용 경로: `core/config/assistant.go`, `core/config/contracts_test.go`, `core/agent/contract_assistant_policy_test.go`, `core/agent/contracts_test.go`, `docs/core/design/11-config.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
2. **`gh-guide` — gh가 없거나 로그인 전이면 설치를 안내하고 다시 확인한다** (production 약 140줄). 선행: `first-run-setup/git-guide`, `first-run-setup/roles-empty`, `first-run-setup/branch-choice`. 읽기: 이 설계 §0~3, DESIGN §2.2, §3.2 플랫폼 예외(레지스트리 Path 읽기의 용도를 "Git 탐색"에서 "실행 파일 탐색과 실행 중 설치 도구의 PATH 갱신"으로), §7 실행 도구, §9 hosting·원격 게시, §13 외부 도구 단락, §15 프로젝트 시작 검사·참가, §18 inbox·쓰기 경로 표. 코드: `core/gitops/repo.go`의 `Executable`(G-414), `core/gitops/hosting.go`의 `GitHub.run`, `core/agent/types.go`의 `commandExecutor.RunCommand`, `cmd/theora/run.go`의 `runHosting`·`hostingEnabled`·`ghAuthStatus`, `cmd/theora/goal_issue.go`의 `goalIssues.hosting`, `cmd/theora/engine_host.go`의 `update`·`include`·`enter`·`leave`, `cmd/theora/execution_endpoint.go`의 `connectProjectWake`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, `cmd/theora/console/console.js.d/24-inbox.js`. 부족한 것: 1-2, 1-3. 완료 조건: §0 결과 2~5가 반영되고, `TestGitPathSkipsWrapper`에 이름을 받은 탐색이 `RefreshPath` 뒤 주입한 레지스트리 Path에서 gh를 찾는 사례가, `TestRunTool`(`contract_run_tool_test.go`)에 첫 실행이 실행 파일 없음 → `RefreshPath` 뒤 다시 실행해 성공하는 사례(주입한 Path)가, `TestEngineParent`의 `hostingGitCases`에 네 이유·`landing: "pr"` 오류 값의 이유·`goalIssues.hosting`이 같은 판정을 쓰는 사례가, `TestEngineHost`에 `gh_login` 참가 프로젝트가 다음 갱신에서 켜짐 → 재참가, 켜진 프로젝트는 다시 판정하지 않음, pr 참가 실패 프로젝트의 상태 행 이유 사례가, 콘솔 inbox 시나리오(`console_route_inbox_test.mjs`)에 gh 단계의 표시·프로젝트 이름·다시 확인 요청·사라짐 사례가, `TestHTTPBoundary`의 콘솔 쓰기 사례에 `/engine/wake`의 Origin·method 경계 사례가 있다. 리뷰 전 필수 검사: `go test ./core/gitops -run '^(TestGitPathSkipsWrapper|TestHostingCommands)$' -count=1`, `go test ./core/agent -run '^TestRunTool$' -count=1`, `go test ./cmd/theora -run '^(TestEngineParent|TestEngineHost|TestConsoleNavigation|TestHTTPBoundary)$' -count=1`. 변경 허용 경로: `core/gitops/repo.go`, `core/gitops/git_path_windows.go`, `core/gitops/git_path_other.go`, `core/gitops/hosting.go`, `core/gitops/path_contract_test.go`, `core/gitops/command_contract_test.go`, `core/agent/types.go`, `core/agent/contract_run_tool_test.go`, `core/agent/contracts_test.go`, `cmd/theora/run.go`, `cmd/theora/goal_issue.go`, `cmd/theora/git_read_contract_test.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_contract_test.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_api.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console/console.js.d/24-inbox.js`, `cmd/theora/console/views.js.d/`, `cmd/theora/console_route_inbox_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `core/lang/`, `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/07-agent.md`, `docs/core/design/09-git.md`, `docs/core/design/13-security.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
