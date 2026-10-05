# 로컬 운영 UI 서버

Maestro가 실제 개발 세션을 감시하는 정식 기동은
[supervised 개발 runtime](supervised-development-runtime.md)을 사용한다. 아래 `theora-ui` 명령은
독립 host의 사용법이며 Maestro의 process 감시·재시작을 제공하지 않는다.

## 임시 로컬 인증 우회

사용자 요청으로 로컬 개발에서는 다음 명시적 실행 모드를 제공한다.

```powershell
theora-ui --data-dir <existing-data-directory> --api-config <trusted-api-config.json> --port 4173 --local-no-auth
```

이 모드는 bearer, 비공개 pipe, 브라우저별 로그인 없이 동작한다. `POST /api/local-session`이 비밀 없이 Project와 `local-bypass` 상태만 반환하고 UI가 자동으로 프로젝트를 조회하므로 새 브라우저·새 탭·새로고침에서도 다시 인증할 필요가 없다. 연결 버튼은 프로젝트 일반 설정으로 이동한다. 별도 cookie/localStorage/sessionStorage는 사용하지 않는다.

서버는 여전히 IPv4 loopback에만 bind한다. 실제 peer가 loopback인지 확인하고 정확한 Host/Origin, cross-site 거부, Project fence와 owner CAS 검사를 유지한다. 명시적으로 켠 이 모드는 bearer 없이 전체 trusted-local 운영자 계약을 사용하며 다른 로컬 프로세스의 접근을 구분하지 않으므로 외부 공개·reverse proxy·SSH 포워딩에 사용하지 않는다. SSH/외부 챗봇의 인증은 별도 후속 설계다. 기본값은 우회 꺼짐이며 JSON 설정이나 HTTP 요청으로 우회를 켤 수 없다.

정식 로컬 진입점은 Windows PowerShell 5.1 호환 tracked launcher다. Git과 Go가 `PATH`에 있어야 하며, fresh Theora clone의 루트에서 다음을 실행한다.

```powershell
powershell.exe -NoProfile -File .\scripts\start-theora.ps1
```

인자가 없으면 Theora checkout을 자체 프로젝트로 사용한다. 다른 프로젝트를 bootstrap하려면 linked worktree가 아닌 물리적 top-level checkout의 절대 경로와 Project identity를 둘 다 지정한다.

```powershell
powershell.exe -NoProfile -File .\scripts\start-theora.ps1 `
  -ProjectRoot 'C:\absolute\project' -Project 'project-identity'
```

launcher는 설정이 없을 때만 setup을 호출한다. setup은 direct born branch를 가리키는 project `HEAD`를 검사하고, 비밀이 없는 `.theora/config/api-config.json`을 한 번만 생성하고 등록한 원본 Project checkout의 물리 identity와 full `refs/heads/...`를 pin한다. 정상 통합은 이 원본 branch의 작업 트리와 ref까지 반영한다. 바이너리는 `.theora/runtime`, owner DB는 `.theora/data`, Task 자료는 `.theora/worktrees`와 `.theora/scratch`에 두며 필요한 루트는 시작 중 생성한다. 설정이 이미 있으면 일반 시작은 그대로 재사용하지만 setup을 직접 다시 실행하면 중단한다. 설정 없이 target만 남았거나 target identity가 바뀐 경우에도 자동 덮어쓰기·채택·재 pin하지 않으므로, 오류에 표시된 경로를 먼저 점검해 수동 보관하거나 정리한다. 서버 창에서 Ctrl+C로 종료한다. 아래 비공개 인증 전달 절차는 우회를 켜지 않은 모드에만 적용한다.

기본 port는 4173이다. 이미 사용 중이면 `-Port <available-port>`로 현재 실행의 loopback port만 바꾼다. JSON 설정과 저장된 Project 상태는 바꾸지 않는다.

`cmd/theora-ui`는 기존 Bridge의 `StartLocalAPI`를 사용해 UI와 실제 Flow/Crew/Studio API를 같은 loopback origin에서 제공한다. `APIConfig.Development`가 있으면 같은 exclusive runtime에서 기존 [개발 세션](development-session.md)을 시작한다. UI에서 일반 등록한 Task는 저장된 역할·모델 설정과 프로젝트 실행 경로를 사용하며, 실행 범위 승인 뒤 구현·구조 검사·독립 검토·통합으로 진행한다. `Development`가 없는 조회·설정 전용 host는 실행하지 않는다. 기존 scope·Run·미정산 effect를 삭제하거나 완료로 바꾸지 않는다.

## 프로젝트 실행 연결

`LocalAPIConfig.Development`는 신뢰된 host가 한 번 설정하는 `ProjectDevelopmentConfig`다. 개발 작업 등록에는 이 설정의 Git 통합 대상이 필요하다. 조회·설정 전용 host처럼 대상이 미설정이면 preview/publish가 Template 오류를 반환하고 Graph를 만들지 않는다.

일반 프로젝트 실행을 fresh data directory에서 처음 열어 현재 Project의 Crew revision이 없으면 Crew owner가 target `GitRepository`가 아닌 별도의 `RoleContractRepository`에서 production Role 계약을 읽고, 현재 기본 Agent/Tool authority와 함께 revision 1로 멱등 초기화한다. tracked launcher가 생성한 설정에서 이 repository는 Theora checkout이다. provider·account·model·effort·tier나 Role route는 만들지 않으며 사용자가 인증된 catalog에서 역할별로 선택한다. 기존 Crew revision·route·receipt가 있으면 계약 파일을 다시 읽거나 초기화하지 않고 그대로 보존한다.

일반 등록된 Task의 구현·수정·리뷰에는 [토큰 감독과 자동 배분](agent-run-budget.md)이 연결된다. 새 업무는 Crew에 등록한 `budget-conductor`의 계약과 역할 모델 설정이 필요하고 Flow가 해당 프로필을 배정한다. 감독은 최초 필요량과 배정 초과 뒤 잔여량을 평가하고 Flow가 배정 원장을 기록한다. 실행 범위 승인 아래 정상 평가·교정마다 추가 승인을 요청하지 않으며, 명시적 예산과 실제 계정 quota는 계속 적용한다.

- `GitRepository`: physical source checkout. 연결된 Git worktree가 아닌 원본 checkout을 사용한다.
- `RoleContractRepository`: fresh Crew에 사용할 Theora production Role 계약의 절대 경로. target repository와 분리하며 target에 `roles/`가 없어도 된다.
- `WorktreeRoot`, `ScratchRoot`: trusted host가 지정한 allocation/scratch 루트. Bridge는 source checkout과 pinned target을 먼저 검증한 뒤 없는 루트를 멱등 생성하고 실제 physical path를 다시 확인한다. Task별 실제 경로는 Studio가 만들고 Flow가 예약한다.
- `IntegrationGitTarget`: `studio.PinIntegrationGitTarget`으로 얻어 보존한 pin. `RepositoryRefKey`는 Flow의 내부 repository/ref 식별자, `GitRepository`는 등록한 원본 physical checkout (명시적 독립 target은 bare repository), `BranchRef`는 통합 반영 브랜치다. 같은 경로의 디렉터리가 교체돼 identity가 달라지면 시작을 거부하며 자동으로 다시 pin하지 않는다.
- `GoExecutable`: 구조 검사에 사용할 절대 Go 실행 파일 경로.
- 구현·수정 작업의 process 도구는 기본 전체 액세스로 제공하며, 별도 승인이나 유효 기간을 요구하지 않는다.

일반 target은 `roles/` 없이도 bootstrap과 Crew 설정까지 진행할 수 있다. 다만 현재 개발 실행의 mandatory structural gate는 target checkout의 `cmd/structurecheck`를 build하므로, 이 명령이 없는 target은 구현·수정·리뷰 파이프라인을 완료할 수 없다.

Goal/Task ID, 단계별 binding, 역할 prompt, 모델 또는 account ID를 이 설정에 반복 작성하지 않는다. 새 Task의 설명은 일반 입력 폼에서 받고, Flow는 Crew 명부의 Role·output·Skill·Tool facts에서 Agent를 선택하며 현재 모델 경로는 Studio가 resolve한다. 같은 Role의 여러 Agent가 의미상 구별되지 않으면 stable identity 순서를 쓰고 기존 업무의 배정은 유지한다. 같은 source/root의 독립 Task는 Studio가 계획하고 Flow가 예약한 별도 Task 영역에서 병렬 구현한다. 실제 Git/process 공유 효과는 각 실행 구간에만 보호하고 target 후보 검사·독립 리뷰·통합은 순차 진행한다. 세부 수명과 미정산 경계는 [운영 개발 세션](development-session.md)을 따른다.

작업 공간 → 실행 관리에서 실행 상태와 실제 후보의 경로·허용 동작을 확인하고 필요한 권한을 승인한다. 설정 화면에 개발용 JSON 편집기를 다시 추가하지 않는다. 새 Goal의 통합 대상은 host의 pin에서 지정되며 Task 내용이나 HTTP 요청의 경로를 신뢰하지 않는다. 기존 미지정 Graph나 이전 실행의 설정을 자동 보정하지 않는다.

## 기본 인증 모드 실행

```powershell
go build -o <private-runtime>/theora-ui.exe ./cmd/theora-ui
./scripts/start-local-ui.ps1 -Binary <private-runtime>/theora-ui.exe `
  -DataDirectory <existing-data-directory> -APIConfig <trusted-api-config.json> `
  -StateFile <host-state.json>
```

PowerShell 7/Windows용 launcher다. `APIConfig`는 `bridge.LocalAPIConfig` JSON이며 Project, Principal과 AuthorityRevision을 host가 고정한다. 비밀은 포함하지 않는다. 새 세션의 설정은 기존 실행 범위나 계정 권한을 자동 확대하지 않는다. 숫자형 작업 수·token·비용 상한 설정은 받지 않는다. 같은 data directory를 다른 Bridge/UI/개발 process에서 동시에 열 수 없으며 기존 lease가 있으면 시작을 거부한다.

## 비공개 인증 전달

서버는 session/종료용 anonymous pipe의 별도 inherited handle을 받는다. Bearer는 session pipe에만 전달하고 stdout에는 origin만 출력한다. 디스크 파일·stdin/stdout/stderr·console은 credential 전달 채널로 허용하지 않는다.

Launcher의 StateFile에는 Origin, Project, PipeName, HostPID, ServerPID와 mode만 기록한다. Bearer는 기록하지 않는다. `PipeName`은 `PipeOptions.CurrentUserOnly`로 보호한 Windows named pipe로, 같은 OS 사용자의 신뢰된 desktop host가 읽는 인증 전달 경계다. Desktop host는 양방향 pipe에서 한 줄의 Origin/Project/Bearer JSON을 읽고 ACK byte `0x06`을 쓴 뒤 닫는다. 전체 전달/ACK 제한은 5초이며 읽지 않는 peer는 연결을 해제하고 다음 reader를 받는다. 기다리는 동안 서버 종료도 관찰한다. Desktop host는 해당 origin의 프로젝트 연결 양식에 값을 직접 전달하고 자신의 임시 값을 지운다. UI도 입력 직후 password field를 비우고 bearer를 메모리 closure에만 보관한다. 브라우저 storage, URL, 일반 로그, HTTP bootstrap route와 clipboard를 사용하지 않는다. 다른 사용자나 원격 웹사이트에 session을 전달하는 기능이 아니다.

Launcher가 종료되면 lifetime pipe의 EOF로 서버가 HTTP 요청과 owner store/lease 종료를 join한다. 재시작에서는 새 bearer를 받으며 기존 업무·계정·설정 데이터는 그대로 남는다. 계정 OAuth는 사용자가 provider 인증 창에서 직접 수행한다. 이미 인증된 계정은 재로그인 없이 기존 owner metadata를 조회할 수 있다.

## 화면 연결

연결 후 역할별 모델·AI 계정·계정 자동 선택 메뉴를 열면 해당 owner 설정을 조회한다. 저장 버튼은 인증뿐 아니라 조회 성공, revision 일치와 pending·domain validation 조건을 충족해야 활성화된다. Draft와 pending 원본은 메뉴 이동·동일 Project 인증 갱신으로 삭제하지 않는다.

에이전트 화면은 `/api/studio/role/accounts`로 프로젝트 허용 계정의 저장된 최신 catalog를 읽는다. 원격 observation을 직접 갱신하지 않으며, 만료·연결 해제 시 설정 → AI 계정의 로그인/모델·사용량 새로고침을 안내한다. 목록의 모델·effort·Fast를 선택하면 시스템이 exact catalog/protocol/policy를 연결하고 저장 시 owner가 다시 검증한다. Rotation 카드 선택은 정책 초안만 바꾸고 `정책 저장`이 기존 CAS command를 제출한다.

## Task 로그 연결과 종료

선택 Task의 `진척`은 인증된 `POST /api/run/logs/query`로 한 번의
Task/current-Graph snapshot과 durable catch-up을 읽고, 이어서 인증된
`POST /api/run/logs/stream`의 SSE response body를 소비한다. 두 route 모두 다른 LocalAPI
command와 같은 bearer, exact Origin/Host, Project와 session shutdown 검사를 통과해야 한다.
Stream은 `application/json` body의 Project/Goal/Task/scope와 최초 decimal `After` 또는
server-issued `Cursor` 중 하나만 받으며, URL query·GET·cookie·browser storage를 인증이나
cursor 전달 경로로 사용하지 않는다.

Snapshot은 Flow `TaskLineageReceipt`로 선택 Task의 current execution Graph ID 아래 모든
유효 revision의 NodeRun·원 Graph revision·Node identity를 확인한다. Current revision은
현재 stage 표시와 분리한다. Studio cut `S` 뒤 구독 등록과 함께 `H`를 잡고 `(S,H]`를 replay한
후 live delivery를 시작한다. `batch`의 공개 DTO는 `dispatch`, `item`, `call`, `record`
stable target allowlist뿐이다. Raw provider wire, credential, request/history instruction,
private continuation, reasoning, token-assessment body, raw Tool arguments/output/error,
provider·DB diagnostics는 snapshot/replay/live에 포함하지 않는다. 완료 Task를 열어 둔 동안
execution metadata는 갱신할 수 있지만 stage revision만으로 reader를 교체하거나 로그 본문을
polling하지 않으며 늦은 settlement는 해당 target만 갱신한다. Studio Graph metadata 누락은
exact Flow NodeRun binding으로 검증하고, 불일치 candidate만 격리해 owner/cause를 표시한다.

Pre-header 거부는 HTTP status를 유지한다. Header 이후에는 sealed JSON SSE control
`ready`, `scope_reset`, `catch_up_required`, `server_closing`만 사용한다. Cursor는 decimal
position과 scope를 현재 LocalAPI session에 봉인하므로 새 session은 fresh snapshot으로
시작한다. 4 MiB subscriber byte limit은 무제한 retention을 막는 safety cap이다. Slow
reader가 이 queue를 넘거나 2초 write deadline을 넘으면 그
연결만 마지막 완전 cursor에서 durable catch-up하고 provider·Tool·Flow 실행을 취소하지
않는다. 측정한 latency와 throughput은 운영 baseline이며 merge threshold가 아니다.
Heartbeat는 공개 log evidence나 cursor가 아니다.

종료는 새 stream admission 차단 → active stream에 `server_closing` 신호와 cancel → stream
join → `http.Server.Shutdown` → LocalAPI session과 runtime owner close 순서다. Socket write,
JSON encoding, wait와 join 중에는 Store/stream registry lock을 잡지 않는다. UI disconnect와
Task 전환은 reader generation/구독만 폐기하며 Agent 실행 context의 취소 권한이 아니다.

## Project metadata invalidation

`POST /api/project/changes/stream` registers owner subscriptions before `ready`.
`changed` carries only a bounded `Scopes` array: `flow`, `crew`, `studio`,
`accounts`, `rotation`, or `session`. The existing one-slot notification and UI
in-flight queue union pending categories. Reconnect/visibility/focus still reload
canonical snapshots after `ready`; categories never grant query or execution authority.

Flow changes refresh tasks and execution views. Studio execution changes refresh
controls and selected detail/history; account/catalog/quota changes refresh accounts
and visible account-dependent settings; rotation and Crew changes refresh their
settings; Studio selection/usage also refreshes visible rotation history.
Session observation changes refresh only development status: execution controls
and detail read Flow/Studio/Crew/Maestro state, not session observations.
Private claim lease renewals and successful `workspace.read` intent
and receipt writes do not invalidate metadata. Their persistence, lease fences,
receipt replay and public log delivery remain unchanged. Failed reads and workspace
mutations and `source.read` retrieval evidence retain execution invalidation.
Public log fragments use only the log stream. Scoped events preserve pending query
recovery for other projections. Visible account settings and the sidebar share
one account query result per workspace refresh; it is not retained between refreshes.
Flow result observation and business acceptance remain separate invalidations:
acceptance can fail while the durable observed execution state must stay visible.

## 검증

`go test ./cmd/theora-ui -count=1`은 private handoff, authenticated API, stdout 비밀 비노출, 종료 후 lease 반환, 일반 파일/표준 stream 거부와 config 형식을 검사한다. `web/test-shell.mjs`는 메뉴 진입 조회, 카탈로그의 초안 반영, Rotation 카드와 기존 exact retry를 검사한다. 실제 UI→owner persistence는 `web/run-backend-acceptance.mjs`로 검증한다.

Task 로그는 Bridge의 named `TestLocalAPILogSnapshot*`,
`TestLocalAPIRunLogStream*`, `TestLocalAPIBeginCloseJoinsStreamsBeforeSessionClose`,
`TestLocalAPIRunLogCursorSealsSessionAndScope`,
`TestLocalAPIRunLogLoopbackReplayLatency`와 browser의
`node web/test-run-log-stream.mjs`로 국소 검증한다. 이 검증은 전체 suite나 live provider
성공을 뜻하지 않는다.

`scripts/test-local-ui.ps1 -Binary <binary> -Scratch <task-tmp>`는 별도 임시 DB로 상대 경로의 PowerShell/process cwd 불일치, 무응답 peer 이후 재접속, 전달 중 자식 종료를 검사한다. 실행 인자는 PowerShell의 현재 위치 기준 절대 경로로 고정하며 다른 working directory의 같은 이름 파일로 조용히 바뀌지 않는다.

`TestUIActiveMetadata` (with `THEORA_UI_ACCEPTANCE=1`, `BROWSER_PATH`, `TASK_TMP`)
uses isolated stores, real lease/tool/settlement/account owner writes, configured
development session observations, and native browser HTTP
to check sustained invalidation fanout. It does not establish live provider success.
