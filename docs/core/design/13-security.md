## 13. 보안 경계

### 13.1 신뢰하는 저장소와 실행 권한

Theora는 신뢰하는 저장소에만 쓴다. 파일 도구의 루트 경계와 attempt worktree·엔진 병합은 모델의 파일 접근 및 후보 통합을 제한하지만, Task 명령은 사용자 계정의 OS 권한으로 실행한다. 직접 위험 Git·gh·theora 호출의 고정 거부는 사고 예방이지 sandbox가 아니다. 실행 파일 이름 변경·별칭·스크립트 내부 호출을 추적하지 않으며 SSH나 로컬 bare 원격으로의 push도 놓칠 수 있다. 공유 ref 변화의 행위자를 추정하거나 자동 원복하지 않는다. Task 명령에 OS sandbox·계정 분리는 없다.

파일 도구는 자기 worktree를 기준으로 절대 경로·상위 이동·경계 밖 링크·Git 메타데이터·Theora 실행 상태 접근을 막는다. implementer의 `{tmp}`는 run마다 따로 만들고 끝에 지우는 같은 루트 경계의 임시 영역이다. 구체적 경로 문법·tool_denied 누적·도구 권한은 [§7.3](07-agent.md)이 소유한다. run은 셸이 아닌 argv로 실행하고 cwd·프로세스 종료는 [§6](06-gate.md), 환경 allowlist는 [§6.6](06-gate.md#66-자식-환경과-임시-자료)을 따른다. 이 제한을 파일 격리 이상의 프로세스 보안으로 해석하지 않는다.

개발 보조물 저장은 모델이 선택한 파일 루트나 홈에 직접 쓰는 권한이 아니다. 엔진이 Task·attempt·작성 run별 후보 위치를 정하고 부모와 lane의 소유를 분리한다. skill과 도구 묶음의 입력·경로를 검증하고 완성된 후보만 digest와 함께 공개하며 저장 실패에서 부분 후보를 공개하지 않는다. 공용 게시도 독립 검토의 candidate·manifest와 durable done을 확인하고 고정 snapshot의 실제 digest를 대조한다. 홈 잠금 아래 임시 파일 또는 디렉터리를 완성한 뒤 rename하며 같은 내용만 멱등 성공으로 인정하고 다른 내용은 덮어쓰거나 자동 개명하지 않는다. 자기 후보와 홈 공용 도구의 제한된 읽기 별칭은 일반 파일 tool의 `.theora` 접근이나 후보·홈 쓰기 권한을 열지 않는다. 도구 argv 확장도 기존 명령 보호와 역할 권한을 따른다(§7.3).

Theora는 사용자의 작업 tree를 임의 수정하지 않는다. 예외는 checkout된 main의 ff-only 전진([§4.3-6-5](04-execution.md))과 project add가 대상 파일의 index를 맞추는 동작·대상 파일 commit의 원격 게시([§10](10-cli.md))이다. git stderr 원문은 오류에 싣지 않고 고정 문구와 대조한 원인 이름(config_unreadable·permission_denied·worktree_incomplete·lock_held·object_missing·not_repository·unknown, 네트워크는 auth_failed·repository_not_found·network_unreachable)만 붙인다. clone 주소도 오류에 싣지 않는다. git 실행 경계의 정본은 [§9](09-git.md)이다.

**비서의 PC 승인.** 대화의 PC 행동은 Task 구현 명령과 별도의 정책·사람 결정 경계를 따른다 (§12.6). 착륙 확인의 명령 허용 목록도 별도로 유지한다 (§12.10).

**외부 도구.** 자동 엔진의 호스팅 CLI는 `gh`(auth status, issue create·edit·comment·close)다. upstream과 `GitHubRepo` 주소 판정을 먼저 통과한 뒤 gh 탐색·인증이 성공해야 연결되며, issue 사본은 gh 기본 저장소에 쓴다(§9.5). 조회·push 주소가 다른 원격이나 로컬 origin 등 `not_github`는 gh를 확인하지 않는다. Git과 gh는 `gitops.Executable`로 탐색하며, 실행 파일이 없으면 `RefreshPath`가 레지스트리 시스템·사용자 Path에서 기존 PATH에 없는 폴더만 뒤에 더한 뒤 다시 찾는다. 실행 중 설치된 도구를 찾되 기존 명령 우선순위는 바꾸지 않는다. `gh_missing`·`gh_login`인 참가 프로젝트에만 설치·`gh auth login` 안내와 다시 확인을 제공하며, `no_upstream`·`not_github`는 안내하거나 갱신마다 재판정하지 않는다. Theora가 설치하거나 로그인을 대신하지 않는다. force push는 허용하지 않는다. 모델 CLI는 로그인에 사용하지 않는다. MCP를 설정하면 아래의 사용자 지정 command/https 연결도 있다. Task 직접 명령과 비서의 PC 행동은 위의 별도 실행 경계다.

근거 구현: [도구 경계](../../../core/agent/tools.go), [파일 루트](../../../core/agent/paths.go), [git 오류 분류](../../../core/gitops/git_class.go), [호스팅 CLI](../../../core/gitops/hosting.go).

### 13.2 자격과 비밀 제거

토큰·API 키 원문은 자체 자격 파일(0600, temp+rename)과 메모리에서만 취급하고 로그·events/DB·오류·stdout·UI 응답에 넣지 않는다. 자격 경로는 프로젝트와 무관한 홈 `~/.theora/config/` 아래다. 홈은 `config.HomeDir()`가 정하며 로그인·로그아웃도 프로젝트 파일을 요구하지 않는다.

- provider의 `<provider>-auth.json`·번호 auth 파일과 API 키 필드·갱신은 [§8.1](08-providers.md)을 따른다.
- `Portal`의 쿠키와 선택 `SessionKey`(`session_key`)도 비밀이다. OpenAI 세션 키는 `CodexBalance`의 Bearer 인증에만 쓰고 모델 API 키·ChatGPT OAuth와 섞지 않는다. Hive·Claude 쿠키 요청에는 세션 키를 보내지 않으며 OpenAI 잔액 요청에는 쿠키를 보내거나 응답 쿠키를 채택하지 않는다. Codex 브라우저 수집은 전용 프로필의 페이지 하나에서 정확한 잔액 GET과 2xx 응답에 연결된 조직·Bearer만 읽고, 전체 헤더·CDP 원문을 보관하거나 출력하지 않는다. `Portal`에 플랫폼 쿠키를 옮기거나 storage를 탐색하지 않는다. 포털 오류는 보낸 자격과 응답 쿠키 값을 함께 가린다(§8.5).
- Web Push의 VAPID 개인 키와 구독 endpoint는 자격 자료다. 로그·오류·공개 응답에 넣지 않으며 전송 실패에는 endpoint나 서비스 응답 본문을 싣지 않는다. 공개 키만 브라우저에 전달한다(§19.9).
- TypeSafe 키는 typesafe-auth.json의 api_key다. 판정 호출마다 다시 읽고 theora.json·DB·로그에는 넣지 않는다. 키는 1–1,024바이트의 공백 없는 출력 가능한 ASCII만 받아 `GET https://api.typesafe.ai/v1/models`(Bearer, 10초, redirect 금지)로 확인한다. 연결 실패·비200이면 저장하지 않고 상태 코드만 안내하며 200이면 저장한다. judge.url을 지정해도 이 키의 확인은 TypeSafe에 한다. 판정 요청에는 url이 없는 Jev 방식에서만 TypeSafe 키를 보내며 로컬 서버 url과 채팅 provider에는 보내지 않는다. 설정 응답의 judge는 키 유무·enabled·mode·provider·model·로컬 서버 url·ready·unused(판정을 쓰지 않는 기능 id)·TypeSafe 콘솔 링크(console_url)를 준다. 키·토큰 원문은 어느 방식에서도 싣지 않는다. 삭제는 파일이 없어도 성공이며 다음 판정부터 반영한다.
- MCP 서버 토큰·환경 값은 mcp.json 자격 파일에 둔다. 화면은 token 유무·환경 키 이름을 보이고 원문을 돌려주지 않는다.

provider 오류 본문은 구조화 비밀 필드(access/refresh/id token·api_key·x-api-key·session_key 등), 문자열 패턴(같은 필드·Bearer·sk-ant-…), 알려진 자격 값으로 scrub한다. 요청을 보낼 때의 secrets와 다시 읽은 현재 자격 secrets를 함께 써서 갱신 도중 옛 키로 보낸 요청의 오류도 가린다. broken stream의 reader 오류도 이 경로로 가린 뒤 로그에 넣는다. 원문을 가리는 것은 비밀을 자유 서술 자료에 넣어도 된다는 보증이 아니다.

근거 구현: [provider scrub](../../../core/codex/redact.go), [전송 시점 자격](../../../core/codex/auth.go), [오류 본문](../../../core/codex/client.go), [TypeSafe 키 확인](../../../cmd/theora/console_judge.go), [MCP 표시](../../../cmd/theora/console_mcp.go).

### 13.3 로컬 콘솔과 callback

로그인 callback은 127.0.0.1에만 바인드하고 로그인 동안만 산다. UI도 127.0.0.1에만 바인드한다. 세션·쿠키·별도 로그인 토큰으로 원격 접근을 허용하는 서버가 아니다.

UI의 쓰기는 [§18](18-console.md)의 등록된 POST 경로만 받는다. Host는 실행 포트의 `127.0.0.1:<port>`·`localhost:<port>` 또는 `.ts.net`으로 끝나는 포트 없는 이름이며, POST의 Origin이 있으면 Host와 무관하게 로컬 두 Host의 http origin을 허용하고, `.ts.net` Host에는 추가로 그 `https://<Host>`를 허용한다. `.ts.net` 이름은 Tailscale이 관리하는 DNS라 rebinding으로 loopback에 닿게 할 수 없다(§18.2). serve가 공개 인터넷 요청에만 붙이는 `Tailscale-Funnel-Request` 헤더가 있는 요청은 Host와 무관하게 403이다. 다른 origin·null·복수 Origin은 403이며 Origin이 없는 요청은 허용한다(Host 검사는 별개다). 콘솔 JSON 쓰기는 object·엄격한 필드 검사·기본 64KiB 상한을 쓴다(`/design/send`·`/design/queue/edit`·`/design/choice/answer`·`/inbox/dismiss`는 16MiB). `/settings/assistant/avatar`는 JSON 대신 이미지 원문을 받으며 상한은 1MiB다. `/settings/*`, `/design/*`, `/mcp/add`, `/mcp/delete`, `/compare/add`, `/run/goal`, `/retro/run`, `/execution`, `/execution/priority`, `/project/prefix`, `/project/folder`는 Sec-Fetch-Site가 있으면 same-origin/none만 받는다. 모든 POST가 이 추가 헤더 검사를 하는 것은 아니다. 쓰기 형식·경로별 계약은 §18·[§20](20-design-chat.md)·§19를 따른다. 한 프로젝트의 DB·엔진을 바꾸는 쓰기(§18.11의 대상 경로)는 `?project=<출처 id>`가 가리키는 등록 프로젝트에만 쓴다. 출처를 받지 않는 쓰기에 다른 출처를 지정하거나 모르는·반복 출처를 보내면 400이고, 지정이 없거나 현재 출처면 콘솔을 시작한 프로젝트다.

공통 transport는 Host·Funnel → POST Origin → 메서드·Allow → 알려진 경로 순서를 소유한다. 그 뒤 제어를 보유한 요청을 먼저 처리하고 출처 Store와 본문·실행기로 들어간다. 기능 선언의 순수 조회를 앞서 하더라도 이 거부 순서를 바꾸지 않는다. GET·POST 모두 각 기능 파일의 비공개 경로 계약으로 주소 문법·메서드·오류 형식·Fetch-Site·명시 출처 허용·본문 정책·실행기를 함께 정하며, `console_routes.go`가 단일 catalog의 고정 합성과 중복 검사를 맡는다(§18.2). shell도 기능 선언을 소비하고 static은 기존 FS 존재 검사로 판정한다. 중앙 transport에 endpoint별 경로·메서드·출처·본문 목록을 두지 않으며 선택한 선언을 실제 요청에 전달하여 form 필드와 특수 본문도 같은 정책을 소비한다. 공통 decode와 거부 규칙은 유지하며 일반 JSON의 중복 키·null을 실행 명령의 엄격한 규칙으로 일괄 강화하지 않는다. 출처와 읽기 전용 Store의 공통 실행 경계는 그대로 소비하며 기능 선언이 공통 Host·Origin 검사나 Push의 추가 origin 검사를 대체하지 않는다.

민감 GET `/api/settings`, `/api/settings/models`, `/api/settings/cache`, `/api/design`와 유효한 상세·stream·첨부 경로, `/api/assistant/avatar`, `/api/mcp`, `/api/project/inspect`, `/api/project/folders`, `/api/push`, `/api/notices`도 Sec-Fetch-Site가 있으면 same-origin/none만 허용한다. 다른 값은 403이다. 응답의 기본값은 Cache-Control: no-store, CSP `default-src 'self'`다. 아바타 응답은 Cache-Control: no-cache로 덮고, `/visual`은 대화에서 만든 시각화의 격리를 위해 CSP를 `sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:`로 덮는다. 콘솔 정적 자산은 외부 script·폰트·스타일에 의존하지 않는다. 브라우저에 외부 자격을 싣지 않고, 네트워크 조회는 서버가 한다.

Push 경로의 외부 앱 origin은 공통 Host·Funnel 검사를 통과한 포트 없는 `.ts.net` Host를 소문자로 정규화한 HTTPS origin이다. backend TLS·요청 URL scheme·전달 헤더·본문은 origin의 근거가 아니다. Origin이 있으면 이 HTTPS origin과 정확히 같아야 하므로 공통 POST 경계의 로컬 Origin 예외로 다른 origin의 구독에 접근할 수 없다. 로컬 HTTP에서는 push 상태만 미지원으로 조회하고 나머지 push 경로는 부작용 없이 409다. 기기 id는 접근 권한을 넓히지 않는다(§19.10).

폴더 목록과 새 폴더 API는 콘솔에 닿는 로컬·같은 tailnet 사용자에게 PC 폴더 이름을 보여 주고 임의의 기존 폴더 바로 아래에 빈 폴더를 만들게 한다. 기존 프로젝트 추가·경로 상태 확인과 같은 OS 사용자 권한 범위이며 별도 파일 격리 경계가 아니다.

근거 구현: [Host·Origin·CSP](../../../cmd/theora/ui.go), [경로 계약 합성](../../../cmd/theora/console_routes.go), [GET 출처](../../../cmd/theora/console_api.go), [쓰기 검사](../../../cmd/theora/console_write.go), [출처별 쓰기](../../../cmd/theora/console_project_detail.go).

### 13.4 네트워크로 나가는 것

아래는 기본 내장 연결 대상이다. 앱 수준의 고정 host 방화벽을 뜻하지는 않는다. Task 명령·비서 PC 행동, 설정한 git remote·judge.url·MCP 서버에는 별도 목적지가 있을 수 있다. HTTP provider 클라이언트는 환경 proxy를 사용한다.

| 용도 | 대상과 조건 |
| --- | --- |
| Codex | OAuth 계정은 chatgpt.com의 Responses·모델 카탈로그·wham/usage, auth.openai.com OAuth. 키 계정은 api.openai.com의 Responses(`/v1/responses`)·모델 목록과 API 키 확인·키 조직 조회(`/v1/models`), Bearer API 키. 포털 로그인 창과 같은 프로필의 headless 페이지는 platform.openai.com의 `/settings/organization/billing/overview`를 연다. `Portal.CodexBalance`는 api.openai.com의 `/v1/dashboard/billing/credit_grants`에 Bearer 브라우저 세션 키와 OpenAI-Organization만 보내며 쿠키·모델 자격은 보내지 않음 |
| Claude | api.anthropic.com의 Messages·모델 목록·API 키 확인·키 조직 조회(`/v1/models?limit=100`)·구독 usage·프로필(`/api/oauth/profile`), platform.claude.com token·브라우저 성공 페이지·포털 로그인(`/login`)·키 조직 잔액(`/api/organizations/{org}/prepaid/credits`, 포털 세션 쿠키), claude.com 브라우저 승인 |
| xAI | api.x.ai Responses·모델 목록, auth.x.ai device/token, cli-chat-proxy.grok.com billing·프로필(`/v1/user?include=subscription`), accounts.x.ai 브라우저 승인 |
| Coral | inference.coralbricks.ai Responses(`/v1/responses`)·모델 목록(`/v1/models`)·잔액(`/v1/quota`), Bearer API 키 |
| Hive | api-cdn.thehive.ai Chat Completions(`/api/v3/chat/completions`)·모델 목록과 API 키 확인(`/api/v3/models`), Bearer API 키. 포털 세션 파일이 있으면 포털 세션 쿠키로 portal-customer-api.thehive.ai의 조직·잔액 |
| CLI UA 버전 | api.github.com의 releases/latest, §8.1의 로그인·계정별 첫 요청/24시간 검사 |
| Web Push | HTTPS 기본 포트의 fcm.googleapis.com·updates.push.services.mozilla.com·push.apple.com 및 그 하위 host만, redirect 없이 발송. DNS 결과의 로컬·사설 주소를 거부하고 검사한 주소로 직접 연결한다 (§19.9). |
| Git 게시 | 참가 프로젝트의 upstream remote에 git fetch·non-force push. 로컬 bare origin이면 네트워크 대신 로컬 저장소다 (§9.4) |
| GitHub issue 사본 | upstream 주소 판정과 gh 인증을 통과하면 연결된 gh의 기본 저장소 API (§9.5) |
| 프로젝트 clone | `project add --clone <주소>`·`project path --clone <주소>`가 받아 오는 사용자 지정 git 주소. 진행 중 취소는 호출자 context로 끊긴다 |
| 판정 | Jev는 활성일 때 api.typesafe.ai/v1/systemone, 로컬은 키 없이 judge.url, 채팅은 선택 provider의 위 모델 endpoint. 키 확인은 api.typesafe.ai/v1/models |
| MCP | 사용자가 등록한 https URL 또는 command가 연결하는 서비스 |

한도·잔액 조회는 provider 모두 UI가 아니라 엔진이 한다. 수동 새로고침(사용현황 패널 열기 포함), 사용량 거절 뒤 필요할 때의 즉시 조회(계정당 1분당 한 번), 포털 세션이 있는 키 계정(Codex·Hive·Claude)의 30초 잔액 조회가 있다. 예외로 포털 로그인의 확인 요청(Hive 조직 찾기, Claude·Codex 키 조직 조회와 첫 잔액 한 번)은 UI의 로그인 goroutine이 한다. 모델 후보와 API 키 확인, Claude·xAI 프로필도 콘솔의 provider 요청이다. UI는 토큰 refresh를 하지 않는다. 각각의 endpoint·시간 제한·저장 규칙은 §8이 소유한다.

**포털 세션 파일.** 포털 세션 쿠키와 브라우저 세션 키는 비밀이다. 세션 파일은 `writeConfigJSON`으로 0600 임시 파일에 쓴 뒤 rename하고, 값은 파일과 메모리에만 두며 로그·events·오류·UI 응답에 넣지 않는다. 포털 오류 본문은 `Portal`이 보낸 쿠키 또는 세션 키와 응답 쿠키 값을 가린다. 명령 계층의 세션 거부 문구는 고정 한국어 문장(`포털 로그인 필요`)이며 자격·응답 본문을 담지 않는다. Codex는 키 조직과 브라우저 조직의 일치 및 첫 잔액 성공을 확인한 뒤에만 저장하고, 불일치·실패·취소에는 이전 세션을 유지한다. 세션 파일의 쓰기는 §8.1의 파일 잠금 하나가 프로세스 사이에서 지킨다.

**포털 계정 브라우저 프로필.** 로그인 창의 전용 프로필 폴더(`<자격 파일 stem>.browser/`)도 같은 비밀로 다룬다. 브라우저가 그 안에 사이트 세션·쿠키를 두므로 파일을 복사·공유하지 않고, 경로·디렉터리 목록·오류에도 그 내용을 내보내지 않는다. 오류 문구는 고정 한국어 문장이며 프로필 경로나 응답 본문을 담지 않고, 띄운 브라우저는 어느 반환 경로에서도 남기지 않는다(§8.1). CDP 연결은 loopback으로만 하며 Codex의 새 페이지 WebSocket도 같은 loopback 포트의 page 경로인지 확인한다. 연결·읽기는 10초, frame은 1MiB 제한이며 취소에는 연결을 닫는다. 프로필을 지우는 것은 계정 삭제 경로다(§8.4).

**판정 자료.** 고른 판정 방식이 활성일 때 관련 파일·교훈·skill 선택은 현재 Task id/title, Goal title, Task spec, touches/allowed, 최신 유효 finding의 번호·file·summary·reason과 출처 run/attempt를 총 6,000 rune state(머리·잘림 표시 포함)로 보낸다. 관련 파일 질문에는 base tree의 경로·선언 머리만, 교훈 선택 질문에는 유형별 When 조건을, skill 선택 질문에는 후보 이름과 description만 보낸다. Goal 전체 spec·다른 Task 상세·skill 본문·도구 소스·결정 원문·초기값·literal·diff·log·worktree 내용은 보내지 않는다. 자유 서술 필드가 새롭게 비밀 없음으로 보증되는 것은 아니다. 관련 파일 이름 신호가 0–20개면 파일 판정을 보내지 않고 20개 초과일 때 이름 붙은 후보만 최대 600문항 보낸다(교훈 선택 전송과는 별개). 이 파일·교훈 선택과 별개로, 주입 판별 `detectAssistant`는 Jev(`typesafe`, url 없음) 방식에서만 패턴에 걸리지 않아 판별기를 호출하는 도구 출력 원문을 TypeSafe로 보낸다. 이 자료에는 읽은 파일·명령 출력·MCP 결과 내용이 들어갈 수 있으며 위의 파일·교훈 선택용 state 제한은 적용하지 않는다. Jev 키와 토글을 켜 두는 것은 이 원문 전송에 대한 동의다. 로컬 서버·채팅 방식은 주입 판별 원문·비서 행동 검토·화면 판정 이미지를 받지 않으며 주입 감지는 패턴 검사만 한다(§12.9). 활성·월 상한은 [§11](11-config.md), 선택·fail-open은 [§12](12-roles.md)을 따른다.

### 13.5 MCP와 대화의 PC 경계

MCP는 mcp.json의 서버 선언을 명시적으로 신뢰하는 연결이다. command transport는 셸 없이 지정 argv를 실행하며 사용자 환경 전체에 설정 env를 더한다. gate·serve와 같은 프로세스 그룹으로 띄워 세션을 닫을 때 launcher가 먼저 끝나도 후손까지 종료하고 Windows에서는 소유 엔진이 끝나도 job이 종료된다. Task 직접 명령 정책을 서버 실행의 sandbox로 쓰지 않는다. HTTP transport는 자격정보 없는 절대 https URL에만 연결하고 Bearer token을 보내며 redirect를 따르지 않는다. 연결·도구 목록은 30초 제한이다. 연결 가능한 서버의 전체 도구를 대화에 노출하고 읽기 도구는 바로 호출하며 나머지는 send 규칙·행동 판정·승인을 따른다. implementer·reviewer Task run에는 `{worktree}`가 있는 command 서버의 읽기 선언 도구만 노출하여 MCP 쓰기가 allowed·lane 파일 경계를 우회하지 않게 한다. checker는 `{serve}` command 서버의 읽기·쓰기 도구를 승인 없이 실행하며 브라우저 조작은 이번 임시 serve만 대상으로 하도록 역할에 지시한다. 서버 옵션의 `--allowed-origins`와 이 지시는 보안 경계가 아니고 Theora가 다른 origin으로의 이동을 막지도 않는다. 사용자 로그인이 없는 격리 브라우저 프로필을 권한다. 서버의 읽기 선언은 OS 격리나 외부 서비스의 무해함을 증명하지 않는다. 역할별 노출·턴 수명은 §7을 따른다.

MCP 반환값은 신뢰하지 않는 외부 자료다. 알려진 token·env 값은 서버 결과·오류에서 가리고 비밀이 이름·schema에 섞인 도구는 노출하지 않는다. 엔진이 생성한 증거 식별자는 서버 자료가 아니므로 비밀과 글자가 겹쳐도 원문으로 유지하며, 비밀이 서버 글과 증거 식별자에 걸치면 서버 글 부분을 가린다. 대화에서 주입 패턴에 걸리거나 판별기 점수가 기준 이상인 결과는 버리지 않고 머리말과 JSON 문자열로 이스케이프해 자료로 넘기며 `assistant_blocked` note에 원문의 앞 16,000 rune을 남긴다(§7.4). 비서의 MCP 쓰기·외부 실행은 assistant 규칙과 행동 판정·사람 결정 경로를 따르며 Task 파일 도구와 같은 권한이라고 가정하지 않는다. 행동 판정 입력은 이번 턴 사용자 글과 실행하려는 행동만 담고 도구 결과·읽은 파일·모델이 쓴 reason은 담지 않는다. 대화 mode·폴더와 설정 임계값·규칙은 §11.5, 실행·주입 감지·승인은 §7·§12를 따른다.

근거 구현: [MCP 형식 검증](../../../core/config/mcp.go), [연결·노출·비밀 제거](../../../core/agent/mcp.go), [비서 외부 도구](../../../core/agent/assistant_run.go), [판정 질문 자료](../../../core/engine/judge_input.go), [주입·행동 판정 전송](../../../core/engine/assistant_ask.go).
