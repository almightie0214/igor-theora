# Hive 포털 로그인으로 Hive 잔액을 콘솔에 보인다 (hive-balance)

설정 화면의 Hive 키 계정에서 `포털 로그인`을 누르면 Chrome 또는 Edge가 Theora 전용 프로필로 Hive 포털을 연다. 운영자가 그 창에서 로그인하고 닫으면 Theora가 포털 세션 쿠키를 가져와 보관한다. 엔진은 Hive 웹페이지처럼 30초마다 잔액을 읽어 계정 행과 사용현황 패널에 `잔액 $x.xx`로 보이고, 같은 요청으로 세션을 유지한다.

## 0. 결과

**요청 (운영자, 2026-10-22).**
- "설정 화면에서 로그인 창을 열고, 거기서 로그인 하면 생기는 쿠키를 관리하면서 keep-alive 시키면 될것같아."
- "id/pw 외에도 구글이나 애플 아이디로 회원가입이 가능한데. … 그냥 해당 디바이스의 기본 브라우저를 전용 프로필로 열어서 진행하면 되지 않을까?"
- "기본 브라우저가 크롬이면 그거 쓰고, 아니면 edge 열고, 그것도 없으면 안내 띄우지 뭐. 설치하라고."
- "하이브 홈에서는 30초정도에 한번씩 밸런스를 폴링하고 있어."
- "그럼 초안부터 작성해보자."

**정한 것 (운영자와 대화로 정함).**
- 잔액은 포털 로그인 세션으로만 읽힌다. Hive 계정은 ID·비밀번호 외에 Google·Apple 계정으로도 로그인하므로 Theora 자체 로그인 폼은 쓰지 않고 실제 브라우저 창을 연다.
- 브라우저는 기본 브라우저가 Chrome이면 Chrome, 아니면 Edge다. 둘 다 없으면 설치 안내를 띄운다. Brave·Firefox 등은 다루지 않는다.
- 로그인 창은 자동화 플래그(`--remote-debugging-port`, `--enable-automation`) 없이 연다. Google은 자동화된 브라우저의 로그인을 막는다. 쿠키는 창이 닫힌 뒤 같은 프로필을 화면 없이 다시 띄워 CDP로 읽는다.
- 잔액 조회 간격은 Hive 웹페이지와 같은 30초다. 이 요청이 세션 유지(keep-alive)를 겸한다.

**결과.**
- Hive 키 계정 행에 `포털 로그인` 버튼이 있다. 누르면 Chrome 또는 Edge 창이 Hive 포털을 연다. 운영자가 로그인하고 창을 닫으면 계정 행과 사용현황 패널이 `잔액 $x.xx`를 보인다.
- 엔진이 도는 동안 잔액은 30초마다 갱신된다. 잔액 소진은 지금처럼 모델 요청의 405로 다음 대상에 넘어간다.
- 세션이 끊기면(포털 401) 계정 행에 `포털 로그인 필요`와 버튼이 보인다. 모델 호출은 API 키로 계속 된다.
- Chrome·Edge가 모두 없으면 버튼을 누를 때 `Chrome 또는 Edge를 설치하세요`가 뜬다.
- `키 삭제`는 포털 세션 파일과 전용 브라우저 프로필도 지운다.

**확인.**
- 리뷰 전 필수: 각 Task의 완료 조건 테스트다. 가짜 포털 서버(httptest), 가짜 브라우저 실행기, 가짜 DevTools WebSocket 서버로 잔액·쿠키 갱신·401·동시 쓰기·쿠키 읽기·버튼 응답을 검사한다. gate 원문이 증거다.
- 착륙 뒤 운영 관찰(운영자, 실제 Hive 계정, 운영 프로젝트):
  1. `포털 로그인`이 기본 브라우저 규칙대로 Chrome 또는 Edge를 연다. 이 창에서 Google 계정으로 Hive 로그인이 된다.
  2. 창을 닫으면 계정 행에 잔액이 보이고, Hive 웹페이지의 잔액과 같다. 이 PC에서 그 뒤 Edge 프로세스가 남지 않는다.
  3. 엔진을 몇 시간 켜 둔 뒤에도 잔액이 갱신되고 있다(세션 유지). 30초 갱신은 `quotas` 변경으로 사용현황 패널·계정 사용량 칸만 다시 그리며(`console.js:3226`), 펼친 패널의 스크롤·hover가 풀리지 않는지 본다.
  4. 화면과 세션 파일의 존재·mtime(값은 읽지 않는다)을 `.theora/evidence/hive-balance/`에 남긴다.

**외부 사실.**
- 세션이 확인한 것 (2026-10-21~22):
  - 잔액은 `GET https://portal-customer-api.thehive.ai/api/organization/{org}/balance`이다.
  - 인증은 포털 세션 쿠키 `hive-portal-production`(HttpOnly)이다. 쿠키 없이 보내면 Cloudflare 검사 화면이 아니라 JSON 401 `Cookie and authorization header is missing.`이다. API 키를 Bearer·token으로 보내도 같은 401이다.
  - 포털 JS의 잔액 polling 기본 간격은 `3e4`(30초)다.
  - 운영자 PC의 기본 브라우저는 Brave(`UserChoice` ProgId `BraveHTML`)이고 Chrome은 설치되어 있지 않다. Edge는 `HKLM\…\App Paths\msedge.exe`에 있다. 그래서 이 PC에서는 Edge가 열린다.
- 등록 전 probe (2026-10-22, Edge, `.theora/evidence/hive-balance/probe.md`):
  - 새 프로필 Edge 창에서 운영자가 **Google 계정으로** Hive에 로그인했다. 창을 닫은 뒤 headless 재기동 + CDP `Storage.getCookies`로 `hive-portal-production`(Domain `portal-customer-api.thehive.ai`, Path `/`, HttpOnly)을 읽었다.
  - 띄운 `msedge.exe`는 곧바로 다른 브라우저 프로세스로 넘기고 끝난다. headless도 같아서, 띄운 프로세스를 kill해도 브라우저가 남는다. 이전 실행의 `DevToolsActivePort`가 남아 있으면 죽은 포트를 읽는다.
  - Windows Job Object(`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`)에 정지 상태로 띄운 Edge를 넣고 재개하면, 넘겨받은 프로세스까지 job에 남는다. job 핸들을 닫자 Edge 프로세스 13개가 모두 끝나고 `lockfile`이 사라졌다(scratchpad 실험).
  - `GET /api/organization`은 `{data:{results:[{id:<숫자>, default:<bool>, name, …}]}}`이다. 운영자 조직은 하나이고 default가 참이다.
  - 잔액 응답은 `{data:{billing_info:{balance:<문자열>, recurring}}}`이다.
  - 두 응답 모두 `Set-Cookie: hive-portal-production=…; HttpOnly; SameSite=None; Secure; Path=/; Max-Age=604800`이고 Domain 속성이 없다. 요청마다 세션이 7일로 다시 연장된다.

## 1. 부족한 것

1-1. **Hive 잔액을 읽는 코드가 없다.**
- `HiveOptions()`(`core/codex/options.go:67-79`)에는 QuotaURL·Quota가 없다. DESIGN §8.5 표 Hive 행은 "없음. 잔액 조회 API가 없어 `API 크레딧`만 표시"다.
- 공용 조회 `Client.query`(`core/codex/query.go:34-61`)는 계정의 API 키를 인증 헤더로 붙이고 URL이 고정이다. 포털은 쿠키 인증이고 URL에 조직 id가 들어간다.

1-2. **포털 세션을 보관할 곳이 없다.**
- 자격 파일은 `provider`·`api_key` 또는 OAuth 필드뿐이다(`core/codex/auth.go:35-46`, DESIGN §8.1 자격 파일).
- 계정 목록은 `accountNumberFromFile(provider, name, ".json")`(`cmd/theora/account_files.go:112`)으로 파일 이름을 읽는다. 새 파일 이름이 계정으로 세지면 안 된다.
- 설정 디렉터리는 진행 중인 `console-all-projects/shared-settings`가 `config.SettingsDir`로 모은다(`docs/design/console-all-projects.md` §4). 공용 설정이면 여러 프로젝트의 엔진이 같은 자격 파일을 읽는다.

1-3. **주기 조회가 없다.**
- DESIGN §8.5 조회 시점과 §13(`13-security.md:57`)은 "주기 조회는 없다"이다. 조회는 `/quota/refresh`의 runtime quota 신호로만 돈다(`cmd/theora/child_signals.go:108-117`, `:141-171`). TESTS.md `QuotaRefresh`(`docs/core/TESTS.md:259`)도 "명시 새로고침과 제한된 한도 거부 조회만"이다.
- 조회는 신호마다 작업 goroutine을 하나 만들고, 이미 돌고 있으면 신호 파일만 지우고 돌아간다(`child_signals.go:108-117`). 그래서 지금도 수동 조회 중 들어온 수동 신호는 사라진다. 조회를 시작하는 길이 늘면 이 유실이 잦아진다.
- `queryAccount`는 preset에 QuotaURL이 없으면 건너뛴다(`child_signals.go:161`). 콘솔의 `tracked`도 같은 판정이다(`cmd/theora/console_accounts.go:41`). 조회 성공의 메모리 반영은 `fileProvider.quota`의 `keepQueried`다(`child_signals.go:215`).
- 콘솔은 요청 뒤 `observed_at` 또는 `error_at`이 새로 와야 조회 완료로 본다(`cmd/theora/console/console.js:2468`, `:2476`). store는 성공마다 `observed_at`, 실패마다 `error_at`을 바꾼다(`core/store/quotas.go:45`, `:54`).

1-4. **브라우저를 띄우는 코드가 없다.**
- 기존 로그인은 URL을 돌려주고 콘솔이 연다(`cmd/theora/console_provider.go:159-176`, DESIGN §8.1 PKCE "브라우저를 자동 실행하지 않는다").
- 콘솔이 연 창의 thehive.ai HttpOnly 쿠키는 localhost 페이지도 UI 서버도 읽을 수 없다.
- 저장소에 WebSocket 의존이 없다(`go.mod`). DESIGN §2.2는 직접 의존을 `modernc.org/sqlite`·`golang.org/x/sys`·MCP SDK로 제한한다. `golang.org/x/sys/windows`(registry, Job Object)는 쓸 수 있다.
- DESIGN §3.2(`03-budgets.md:35`)는 플랫폼 분기를 프로세스 그룹·pid 생존·파일 잠금 파일에만 허용한다.
- 정지 상태로 띄움 → job 배정 → 재개, 배정 실패 시 Kill·Wait를 하는 프로세스 그룹 실행기는 이미 gate에 있다(`core/gate/process_windows.go:14-57`). 다만 비공개이고 창을 숨기며(`HideWindow:true`), job에 소유자 종료 시 정리(KILL_ON_JOB_CLOSE)가 없다.

1-5. **콘솔에 포털 로그인 경로와 상태가 없다.**
- 쓰기 경로는 `consoleWritePath` 목록과 dispatch(`cmd/theora/console_write.go:68`, `:178`)에 있어야 한다.
- 기존 OAuth 로그인의 진행·오류는 `c.login`·`c.loginError`(`console_provider.go:51-71`, `telegram_settings.go:26`)이고, 콘솔은 새 계정 key나 새 `login_error`로 완료를 안다(`console.js:2027`). 이미 있는 Hive 계정의 포털 로그인은 이 판정에 걸리지 않는다. `login` 변경 신호는 설정 화면을 다시 읽게 한다(`console.js:3236-3237`).
- UI 종료는 ctx를 취소하고 HTTP Shutdown만 기다린다(`cmd/theora/ui_lifecycle.go:60-75`).
- 설정 응답에 UI 메모리 상태를 붙이는 곳은 `consoleSettings` 핸들러(`cmd/theora/telegram_settings.go:22-27`)뿐이다. `consoleAccount`는 파일만 읽는다(`console_accounts.go:15`).
- 계정 삭제 진입점 `disconnect`(`cmd/theora/console_order.go:65-94`)는 OAuth 로그인 중이면 409이고, 그 밖에는 `logoutAccount`를 부른다.

1-6. **계정 삭제가 포털 자료를 모른다.**
- `logoutAccount`(`cmd/theora/account_login.go:291-314`)와 DESIGN §8.4(`08-providers.md:105`)는 자격 파일과 순서만 지운다.

## 2. 설계

### 2.1 포털 잔액과 조직 (Task `portal-balance`)

`core/codex/hive_portal.go`에 둔다.

```go
type PortalCookie struct {
	Name    string    `json:"name"`
	Value   string    `json:"value"`
	Path    string    `json:"path"`
	Expires time.Time `json:"expires"` // zero = 세션 쿠키
}
type HivePortal struct {
	Org     string         `json:"org_id"`
	Cookies []PortalCookie `json:"cookies"`
}
const HivePortalBase = "https://portal-customer-api.thehive.ai"
var ErrPortalLogin = errors.New("hive portal login required")
func (p *HivePortal) FindOrg(ctx context.Context, client *http.Client, base string, now time.Time) error
func (p *HivePortal) Balance(ctx context.Context, client *http.Client, base string, now time.Time) (Quota, error)
```

**쿠키.** `HivePortal`은 API host(`portal-customer-api.thehive.ai`) 하나에 보낼 쿠키만 갖는다. 이름이 쿠키의 열쇠다.
- 요청에는 만료되지 않고 Path가 요청 경로의 접두인 쿠키를 `Cookie` 헤더로 싣고 `Accept: application/json`을 보낸다. 인증 헤더·API 키는 보내지 않는다.
- 응답의 각 `Set-Cookie`(`http.Response.Cookies()`)는 이름이 같은 쿠키를 바꾸고 없으면 더한다. Domain 속성은 무시한다(응답 host의 쿠키다). Path가 비면 `/`다.
  - `MaxAge > 0`이면 Expires = now + MaxAge초다.
  - `MaxAge < 0`(`Max-Age=0` 또는 음수)이거나 Expires가 now 이전이면 그 쿠키를 뺀다.
  - `MaxAge == 0`(속성 없음)이면 Expires 속성을 쓰고, 그것도 없으면 zero(세션 쿠키)다.
- 두 메서드는 `p.Cookies`를 제자리에서 바꾼다. 바뀌었는지는 호출자가 저장 전 JSON을 비교해 안다.

**FindOrg.** `GET {base}/api/organization`의 `data.results`에서 `default`가 참인 조직의 숫자 `id`를, 없으면 조직이 하나일 때 그 id를 10진 문자열로 `p.Org`에 둔다. 여럿인데 기본이 없으면 오류 `Hive 조직을 고를 수 없음`이다.

**Balance.** `GET {base}/api/organization/{p.Org}/balance`의 `data.billing_info.balance` 문자열을 숫자로 읽는다. Credits는 `"$"+소수 둘째 자리`, 양수면 CreditState `usable`, 아니면 `none`이다(Coral과 같은 표시). 필드가 없거나 숫자가 아니면 `ErrQuotaFormat`이다.

**공통 실패.** 두 메서드는 받은 ctx 안에서 요청마다 15초 상한을 스스로 건다. 호출자마다 시간 제한을 따로 정하지 않아도 포털 요청이 멈추지 않는다. 64KiB 상한이다. 401·403은 `ErrPortalLogin`이다. 그 밖의 비 2xx는 `ErrProviderRejected{Status, Body}`이며 Body는 `safeBody`로 쿠키 값을 가린다. 연결 실패는 `ErrProviderUnavailable`이다. 오류 문자열에 쿠키 값이 들어가지 않는다.

### 2.2 세션 파일과 30초 잔액 (Task `portal-poll`)

**세션 파일.**
- 위치는 계정 자격 파일 옆 `<자격 파일 stem>.portal.json`이다. 예: `hive-auth.portal.json`, `hive-auth-2.portal.json`. 디렉터리는 자격 파일과 같은 `config.SettingsDir` 결과다(`shared-settings` 뒤). 내용은 `HivePortal` JSON이며 0600 temp+rename(`writeConfigJSON`)으로 쓴다.
- 계정 목록은 이 파일을 계정으로 세지 않는다. 테스트 행으로 고정한다.
- **수명 원칙.** 세션 파일은 OAuth 자격 파일과 같은 수명 규칙을 따른다. 새 규칙을 사례마다 만들지 않는다.
  - 로그인(UI)이 새로 쓴다.
  - 엔진은 사용 중 갱신만 하며, 잠근 채 다시 읽어 파일이 바뀌었으면 파일 쪽을 따른다(`adoptFileRefresh`).
  - 로그인 중에는 삭제할 수 없다.
  - 이 규칙들은 UI 메모리가 아니라 프로세스 사이에서 함께 보이는 파일 잠금 하나로 지킨다. 로그인·삭제(UI)와 갱신(엔진)은 서로 다른 프로세스이고, 공용 설정이면 엔진과 UI가 여럿일 수 있기 때문이다. Hive 계정의 삭제 진입점은 콘솔 `키 삭제`(`disconnect` → `logoutAccount`) 하나다. CLI `theora logout`은 인자 검증에서 Login provider만 받으므로(`main.go:165`, Hive는 `Login:false` `core/codex/provider.go:16`) Hive에 닿지 않으며, 이 제한은 그대로 둔다.
- **포털 잠금 하나.** `<자격 파일 stem>.portal.lock`을 `codex.LockFile`로 쥔다. OS 잠금이라 쥔 프로세스가 죽으면 풀린다.
  - 로그인(UI)은 시작부터 끝(세션 저장 또는 실패)까지 쥔다. 1초 안에 얻지 못하면 다른 로그인이 진행 중이므로 409 `이미 로그인 창이 열려 있습니다`다. UI가 둘이어도 같다.
  - 삭제(`logoutAccount`)는 1초 안에 얻어야 자격 파일·세션 파일·프로필을 지운다. 못 얻으면 아무것도 지우지 않고 오류 `포털 로그인이 진행 중이다`다. 콘솔은 409로 보인다.
  - 엔진의 쿠키 갱신은 1초 안에 얻을 때만 쓴다. 못 얻으면 이번 쓰기를 건너뛴다. 진행 중인 로그인이 새 세션을 쓸 것이기 때문이다.
  - 엔진은 요청 전에 읽은 파일 bytes를 기억한다. 잠금 안에서 다시 읽어 파일이 없거나 bytes가 다르면 쓰지 않는다(파일 쪽이 이김). 인증 refresh의 `adoptFileRefresh`(`core/codex/auth.go:300-324`)와 같은 규칙이다.

**조회 작업자 하나.** 조회를 시작하는 길(수동 신호, 30초)이 둘이 되므로, 조회는 `childSignals`가 소유하는 작업자 goroutine 하나로 모은다. 신호마다 작업 goroutine을 만들고 busy면 신호를 버리던 지금 구조(`child_signals.go:108-117`, `:119-129`)를 이것으로 바꾼다.
- 작업자는 mutex 아래 요청 표시 둘을 읽는다. `all`은 runtime `quota` 신호가 세우고, `hive`는 30초 타이머가 세운다. `all`은 Hive 세션 계정을 포함한다.
- `check`는 신호 파일을 지운 뒤 `all`을 세우고 작업자를 깨우기만 한다. 작업이 돌고 있어도 표시는 남으므로 신호가 사라지지 않는다. 이는 Hive와 무관하게 지금 있는 "수동 조회 중 들어온 수동 신호 유실"도 없앤다.
- 작업자는 표시를 가져와 지우고 한 차례를 돈다. 돈 뒤 표시가 다시 서 있으면 곧바로 다음 차례를 돈다. `all`과 `hive`가 함께 서 있으면 `all` 한 차례로 처리한다.
- 타이머는 작업자 안의 `select`가 소유한다(주입한 시계의 30초 채널). goroutine 수는 지금과 같은 하나다. 실행 ctx 취소로 끝나고 `close`에서 join한다. tick과 무관하다.
- 계정마다의 시간 제한은 지금처럼 15초 ctx다. 포털 요청 자체의 상한은 2.1이 건다.
- 로그인 직후 조회는 UI가 쓰는 runtime `quota` 신호(2.4)가 이 경로로 처리한다. 별도 경로가 없다.
- 결과는 성공·실패 모두 지금처럼 `saveQueried`로 저장한다. 그래서 `observed_at`·`error_at`과 콘솔의 조회 완료 판정이 그대로다. 성공은 `keepQueried`로 메모리에도 반영한다.
- `ErrPortalLogin`이면 오류 `포털 로그인 필요`를 저장한다. 그 계정의 주기 조회는 세션 파일 bytes가 바뀔 때까지 멈춘다. 수동 조회(`/quota/refresh`)는 멈춘 계정도 한 번 조회하므로 완료 판정이 끝난다.
- `queryAccount`의 건너뛰기 판정과 콘솔 `tracked`는 "preset에 QuotaURL이 있거나 세션 파일이 있다"로 바꾼다. 세션이 없는 Hive 키 계정은 지금처럼 `API 크레딧`이고 `tracked:false`다.
- 공용 설정을 함께 쓰는 엔진이 여럿이면 각 엔진이 자기 quotas 표를 위해 따로 조회한다. 세션 파일 쓰기는 위 수명 원칙으로 하나씩 반영된다.

**엔진이 꺼져 있을 때.** 조회도 세션 유지도 없다. 세션은 마지막 요청부터 7일 유효하므로(probe) 7일 안에 엔진이 다시 돌면 이어진다. 그보다 길면 다음 조회의 401로 `포털 로그인 필요`가 된다. 클라우드 상시 세션은 이 Goal에 넣지 않는다(§3).

### 2.3 브라우저와 쿠키 읽기 (Task `portal-browser`)

고르기·대기·CDP는 플랫폼 중립 `cmd/theora/hive_browser.go`에 둔다. 레지스트리 읽기만 `cmd/theora/browser_windows.go`에 두고, `browser_other.go`는 `Windows에서만 지원` 오류를 낸다. 프로세스 실행은 `gate.StartDesktop`이다. 테스트는 레지스트리 읽기와 실행을 함수 값으로 바꿔 OS와 무관하게 돈다. 바깥에 내는 함수는 둘이다.

```go
// openLogin은 로그인 창을 띄워 창이 닫히거나 ctx가 끝날 때까지 기다린다.
func openLogin(ctx context.Context, profile, url string) error
// readCookies는 같은 프로필을 화면 없이 띄워 CDP로 쿠키를 읽고 브라우저를 끝낸다.
func readCookies(ctx context.Context, profile string) ([]cdpCookie, error)
```

**브라우저 고르기.**
- `HKCU\Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`의 `ProgId`가 `ChromeHTML`이면 `App Paths\chrome.exe`(HKCU 다음 HKLM)의 기본값 경로를 쓴다.
- 아니면 `App Paths\msedge.exe`를 쓴다.
- 경로가 없거나 파일이 없으면 오류 `Chrome 또는 Edge를 설치하세요`다.

**실행과 정리.** 프로세스 그룹 실행은 새로 만들지 않고 gate 실행기를 쓴다. gate의 `startProcess`(`core/gate/process_windows.go:14-57`, `process_unix.go:13`)는 이미 정지 상태로 띄움 → job 배정 → 재개, 배정 실패 시 Kill·Wait, job 종료를 한다.
- `core/gate`에 `StartDesktop(ctx context.Context, path string, args []string) (stop func() error, err error)`를 낸다. 명령은 gate 실행기의 기존 계약대로 `exec.CommandContext(ctx, path, args...)`로 스스로 만들어 `startProcess`에 `desktop` 인자를 더해 부른다. `startProcess`는 `cmd.Cancel`을 그룹 종료로 정하므로(`process_windows.go:39`, `process_unix.go:28`) `CommandContext`여야 하며, ctx가 끝나면 Go가 그룹 종료를 부른다. 그래서 ctx 취소·`stop`·정상 종료가 같은 그룹 종료와 회수 경로를 탄다.
- **회수까지 실행기가 소유한다.** gate는 시작은 `startProcess`, 회수는 호출자 `commandProgress.wait`(`gate.go:142`)의 `cmd.Wait`와 그룹 정리로 나눠 했다. `StartDesktop`은 둘을 함께 소유한다. 반환한 `stop`은 그룹 종료 → `cmd.Wait`(launcher 회수) → job 핸들 닫기를 한 번만 하고, 두 번째 호출은 아무것도 하지 않는다. 호출자는 `stop`만 부르면 된다.
- `desktop`이면 Windows에서 두 가지가 다르다.
  - `HideWindow`를 끈다. 로그인 창은 보여야 한다.
  - job에 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`를 건다. UI가 비정상 종료해 `stop`을 못 불러도 브라우저가 남지 않는다. 남은 headless 브라우저가 프로필을 잡으면 다음 로그인이 그 보이지 않는 인스턴스로 넘어가기 때문이다.
- unix 실행기는 `desktop`을 무시한다. 브라우저 로그인은 Windows 전용이다(레지스트리 단계에서 오류).
- 기존 gate 호출(`gate.go:313`)은 `desktop=false`이고 동작이 같다.
- 브라우저 실행의 모든 반환 경로가 `defer stop()`을 부른다. 성공·오류·ctx 취소·시간 초과가 모두 해당한다. 브라우저가 넘겨받은 프로세스도 job 안에 남는다(probe).
- **로그인 창.**
  - 인자는 `--user-data-dir=<프로필> --no-first-run --no-default-browser-check --new-window <url>`이다. 디버깅·자동화 플래그는 넣지 않는다.
  - 프로필의 `lockfile`이 나타났다가 사라지면 창이 닫힌 것이다(probe에서 확인한 브라우저 수명 표시). 1초마다 본다. 10초 안에 나타나지 않으면 `브라우저를 띄우지 못함`이다.
  - 상한은 15분이며 넘으면 오류 `로그인 시간 초과`다.
- **쿠키 읽기.**
  - 프로필의 `DevToolsActivePort`를 먼저 지운다.
  - `--headless=new --user-data-dir=<프로필> --remote-debugging-port=0 about:blank`로 띄운다.
  - `DevToolsActivePort`(첫 줄 포트, 둘째 줄 browser WebSocket 경로)를 100ms 간격 최대 10초 기다린다.
  - 표준 라이브러리 `net/http` Upgrade(101 응답의 Body를 ReadWriteCloser로 씀)로 `ws://127.0.0.1:<포트><경로>`에 연결한다. 연결·읽기 전체에 10초 deadline을 둔다.
  - 마스킹한 text frame으로 `{"id":1,"method":"Storage.getCookies"}`를 보내고 `id`가 1인 응답 frame을 읽는다. 단일 frame, 최대 1MiB다. 분할 frame·제어 frame 외 opcode는 오류다.
  - 결과는 `name`·`value`·`domain`·`path`·`expires`(초, -1 = 세션)다. WebSocket 의존은 더하지 않는다.

**DESIGN §3.2.**
- 플랫폼 분기 예외에 "Hive 포털 로그인의 기본 브라우저 찾기(`cmd/theora/browser_windows.go`·`browser_other.go`). 표준 라이브러리에 레지스트리가 없기 때문이다"를 더한다.
- 프로세스 그룹 문장에 "Hive 로그인 브라우저도 같은 실행기(`StartDesktop`)를 쓰며, Windows에서는 창을 보이고 job을 가진 프로세스가 끝나면 그룹도 끝난다"를 더한다.

### 2.4 콘솔 포털 로그인 (Task `portal-login`)

**경로.**
- `POST /provider/portal {provider:"hive", key}`를 `consoleWritePath`와 dispatch에 더한다.
- **로그인 수명은 포털 잠금 하나가 감싼다.** 핸들러는 먼저 포털 잠금(2.2)을 1초 안에 얻는다. 못 얻으면 409 `이미 로그인 창이 열려 있습니다`다.
- 계정 확인은 그 잠금 안에서 한다. 그 key의 자격 파일이 Hive 키 계정이 아니면 잠금을 풀고 400이다. 그래서 확인과 프로필 생성 사이에 삭제가 끼어들 수 없다. 삭제도 같은 잠금을 쥐어야 하기 때문이다.
- 얻은 잠금은 goroutine에 넘기고, goroutine이 끝날 때 푼다. 계정 확인부터 프로필 생성·브라우저·세션 저장까지가 한 잠금 구간이다.
- 화면 표시용 진행 상태는 `consoleControl.mu` 아래 key별 map이다. 이 map은 표시만 하며 삭제·중복 판단에는 쓰지 않는다.
- 그 밖에는 진행 표시를 두고 `login` 변경 신호를 보낸 뒤 202다. 브라우저 없음도 goroutine 안에서 오류로 끝나 같은 상태 경로로 보인다.

**진행.** `consoleControl`에 key별 상태 map(`pending`·마지막 오류)과 `sync.WaitGroup`을 둔다. goroutine은 `c.ctx`를 쓰며 다음을 차례로 한다.
1. 프로필 `<설정 디렉터리>/<자격 파일 stem>.browser/`로 `openLogin(…, "https://portal.thehive.ai/")`을 연다.
2. `readCookies`로 쿠키를 읽어 Domain이 API host와 domain-match(`portal-customer-api.thehive.ai` 또는 `.thehive.ai`)하는 것만 `PortalCookie`로 옮긴다.
3. `FindOrg`로 조직을 찾는다(요청 상한은 2.1). `ErrPortalLogin`이면 오류 `Hive에 로그인되지 않았습니다`, 시간 초과·연결 실패는 `Hive 포털에 연결하지 못함`이다.
4. ctx가 살아 있을 때만 세션 파일을 쓴다. 잠금 구간 안이므로 계정이 그사이 지워졌을 수 없다.
5. 진행 표시를 지우고 오류를 남기거나 지운다. `login` 변경 신호와 엔진 wake를 보낸다.

저장에 성공하고 엔진이 돌고 있으면 `/quota/refresh`와 같이 runtime `quota` 신호를 쓰고 wake한다(`console_settings.go:230`의 `writeRuntimeSignal`). 그래서 자식의 기존 수동 조회 경로가 30초를 기다리지 않고 새 세션 계정을 바로 조회한다. 자식 코드는 바꾸지 않는다. UI 종료는 `cancel()` 뒤 Shutdown 전에 이 WaitGroup을 join한다. 취소된 goroutine은 job을 닫고 바로 끝난다.

**계정 행.**
- `consoleAccount`(파일만 읽음)는 Hive 키 계정 행에 `portal:true|false`(세션 파일 유무)를 싣는다.
- 설정 응답은 `login_error`처럼 `consoleSettings` 핸들러(`telegram_settings.go:22-27`)에서 `portal_logins:{<key>:{pending:bool, error:string}}`를 `c.mu` 아래에서 덧붙인다.
- 세션 만료는 따로 상태를 만들지 않는다. 세션 계정은 `tracked:true`라 저장된 조회 오류 `포털 로그인 필요`가 사용량 칸의 기존 오류 줄에 이미 보인다.
- 오류 문구는 고정 한국어 문장이며 쿠키·응답 본문을 담지 않는다.
- views.js는 Hive 키 계정의 동작 칸에 버튼을 그린다. 세션이 없으면 `포털 로그인`, 있으면 `다시 로그인`이다. `pending`이면 `브라우저에서 로그인 중…`(disabled)이고, `portal_logins[key].error`가 있으면 계정 칸 오류 줄에 보인다.
- console.js는 버튼을 `/provider/portal`에 보낸다. 이후 표시는 `login` 신호의 설정 다시 읽기가 맡으며, 별도 완료 대기는 두지 않는다.

**계정 삭제.**
- `logoutAccount`는 Hive 계정이면 포털 잠금을 쥔 채 자격 파일, `<stem>.portal.json`, `<stem>.browser/`를 지운다. 없는 파일은 오류가 아니다. 잠금을 못 얻으면 2.2대로 아무것도 지우지 않는다. 그래서 살아 있는 로그인 브라우저의 프로필을 지우지 않고, 로그인이 삭제 뒤 세션을 다시 만들지 않는다.
- `disconnect`는 이 오류를 409로 바꾼다(`console_order.go:65-94`).

**비밀.** 쿠키 값은 세션 파일(0600)과 메모리에만 둔다. 로그·events·오류·UI 응답에 넣지 않는다. 브라우저 프로필 폴더도 같은 비밀로 다룬다(DESIGN §13).

### 2.5 DESIGN에 쓰는 현재 동작 (Task별)

- `portal-balance`: §8.5 Quota 문단에 Hive 포털 조회 함수를 쓴다. 표 Hive 행은 `portal-poll`이 바꾼다.
- `portal-poll`:
  - §8.5 표 Hive 행 → `세션 파일이 있으면 30초마다 GET …/organization/{org}/balance`
  - §8.5 조회 시점의 "주기 조회는 없다" → Hive 세션 계정만 30초 조회하며 세션을 유지함
  - §8.1 자격 파일에 세션 파일과 잠금을 더함
  - §13 표 Hive 행(`13-security.md:50`)과 `:57`의 주기 조회 문장, 세션 파일의 비밀 취급
  - §18.9·§18.10의 "조회가 없는 Claude 키·Hive"(`18-console.md:228`, `:264`) → 세션 없는 Hive
  - TESTS.md `QuotaRefresh` 줄
- `portal-browser`: §3.2 플랫폼 예외, §8.1 "Hive 포털 로그인" 문단(브라우저 고르기·Job·두 단계 실행·CDP), PKCE 문단의 "브라우저를 자동 실행하지 않는다"가 OAuth에 한정됨, §13 브라우저 프로필 폴더.
- `portal-login`: §8.4 계정 삭제(`08-providers.md:105`, Hive 키 삭제는 세션·프로필도 지우고 포털 로그인 중이면 409), §18.9 계정의 포털 로그인 버튼과 상태, §18.11 쓰기 경로 `/provider/portal`, §3.2 UI goroutine 예외의 "비동기 로그인"에 포털 로그인 포함.

## 3. 하지 않는 것

1. 클라우드 상시 세션. 엔진이 7일 넘게 꺼져 있으면 다시 로그인한다.
2. Chrome·Edge 외 브라우저(Brave·Firefox 등)와 Windows 외 OS의 로그인 창.
3. 포털 로그인 API(`/api/csrf`·`/api/login`) 직접 호출과 ID·비밀번호 입력칸.
4. 여러 조직 중 고르기. 기본 조직(또는 유일한 조직)만 쓴다.
5. 잔액으로 Hive 대상을 미리 건너뛰기. 소진은 지금처럼 405로 다음 대상에 넘어간다.
6. 값이 같을 때 저장 생략. 30초마다 Hive 행 하나가 저장·push된다.

## 4. Task

공통 규칙: 전체 검사는 gate가 한다.

1. **`portal-balance` — 쿠키로 Hive 잔액과 조직을 읽는다** (약 120줄) — 설계 2.1. 부족한 것: 1-1.
   - 완료 조건 테스트: `TestProviderQuota`에 행을 더한다. httptest 포털로 검사한다.
     - 잔액 `"12.345"` → Credits `$12.35`·usable, `"0"` → none, `billing_info` 없음 → `ErrQuotaFormat`
     - 401 → `ErrPortalLogin`, 500 본문에 쿠키 값이 있어도 오류 문자열에 없음
     - Cookie 헤더에 만료·Path 밖 쿠키가 없고 Authorization이 없음
     - Domain 없는 `Set-Cookie` `Max-Age=604800` → 같은 이름 값 교체·Expires=now+7일, `Max-Age=0` → 빠짐, 속성 없음 → 세션 쿠키
     - `FindOrg` 기본 조직·유일 조직·여럿 중 기본 없음, 그 응답의 `Set-Cookie`도 반영
   - TESTS.md `core/codex`의 `ProviderQuota` 줄에 "Hive 포털 쿠키 잔액·조직과 Set-Cookie 갱신"을 더한다.
   - 리뷰 전 필수 검사: `go test ./core/codex -run '^TestProviderQuota$' -count=1`.
   - 읽을 DESIGN 절: §8.5 Quota·표, §13, §3.3.
   - 변경 허용 경로: `core/codex/hive_portal.go`, `core/codex/contract_provider_quota_test.go`, `core/codex/provider_fixture_test.go`, `docs/core/TESTS.md`, `docs/core/design/08-providers.md`.
   - touches: `core/codex/hive_portal.go`, `docs/core/design/08-providers.md`.
   - deps: 없음.

   brief — 왜: Hive 잔액은 포털 세션 쿠키로만 읽히고, 공용 조회는 API 키 헤더와 고정 URL만 안다. 무엇을: 쿠키 묶음과 조직 id로 잔액을 읽어 Quota로 바꾸고, 조직을 찾고, 응답 `Set-Cookie`로 쿠키를 갱신하며, 401을 `ErrPortalLogin`으로 알린다. 어떻게: Coral 잔액 표시와 같은 Credits 형식, `safeBody` 가림, 64KiB 상한을 쓴다. 파일 IO는 하지 않는다. DESIGN §8.5 Quota 문단에 Hive 포털 조회를 현재 동작으로 쓴다.

2. **`portal-poll` — 세션이 있는 Hive 계정 잔액을 30초마다 읽는다** (약 110줄) — 설계 2.2·2.5. 부족한 것: 1-2, 1-3.
   - 완료 조건 테스트:
     - `TestQuotaRefresh` 새 case `HivePortalPoll`: 가짜 시계와 가짜 포털로 다음을 검사한다.
       - 세션 파일이 있는 hive 계정은 30초마다 조회되고 매번 저장된다. 세션 없는 hive 계정은 조회되지 않는다.
       - 쿠키가 바뀌면 세션 파일이 갱신된다. 요청 중 세션 파일이 바뀌거나 지워지면 쓰지 않는다(지운 파일이 되살아나지 않음). 포털 잠금을 다른 쪽이 쥐고 있으면 쓰기를 건너뛴다.
       - 401 뒤 주기 조회가 멈추고 세션 파일이 바뀌면 다시 돈다. 멈춘 계정도 수동 신호에는 한 번 조회되어 `error_at`이 바뀐다.
       - 조회가 도는 중(수동 전체든 30초 Hive든)에 들어온 수동 신호는 사라지지 않고, 그 차례가 끝난 뒤 전체 계정(가짜 coral 계정 포함) 조회가 한 번 더 돈다.
       - 옛 세션으로 수동 조회 중 → 세션 파일 교체 + 수동 신호 → 기존 조회가 401로 끝남 → 시계를 진행하지 않아도 새 세션으로 조회·저장된다.
       - 30초 표시와 수동 표시가 함께 서 있으면 전체 조회 한 차례로 처리된다.
       - 작업자는 goroutine 하나이고 실행 ctx 취소 뒤 `close`가 join한다.
     - `TestConsoleAccounts`: 세션 파일이 있는 hive 키 계정 행이 `tracked:true`이고 `.portal.json`이 계정으로 세지지 않는다.
   - TESTS.md `QuotaRefresh` 줄을 "명시 새로고침, 제한된 한도 거부 조회, Hive 포털 세션 계정의 30초 조회"로 고친다.
   - 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestQuotaRefresh|TestConsoleAccounts)$' -count=1`.
   - 읽을 DESIGN 절: §8.5 조회 시점, §8.1 자격 파일, §13, §18.9 계정, §18.10, §3.2 동시성, §3.3.
   - 변경 허용 경로: `cmd/theora/child_signals.go`, `cmd/theora/hive_portal_file.go`, `cmd/theora/console_accounts.go`, `cmd/theora/account_quota_contract_test.go`, `cmd/theora/console_account_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/child_signals.go`, `cmd/theora/hive_portal_file.go`, `cmd/theora/console_accounts.go`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - deps: `portal-balance`, `console-all-projects/shared-settings`(Goal 경계 선행).

   brief — 왜: 잔액을 읽을 수 있어도 조회는 수동 신호뿐이고, 세션은 요청이 끊기면 만료된다. 조회를 시작하는 길이 둘(수동·30초)이 되면, 신호마다 작업을 만들고 busy면 신호를 버리는 지금 구조로는 요청이 사라진다. 무엇을: 세션 파일 읽기·잠근 쓰기, 그리고 요청 표시(`all`·`hive`)를 읽는 조회 작업자 하나와 그 안의 30초 타이머를 둔다. 결과는 지금처럼 저장하고, 401이면 다시 로그인할 때까지 주기 조회를 멈춘다. 어떻게: 작업자는 실행 ctx로 끝나고 `close`가 join하며 tick에 묶지 않는다. 세션 파일 경로는 `config.SettingsDir`의 자격 파일 옆이다. 쓰기는 `codex.LockFile` 안에서 다시 읽어 비교한다. DESIGN §8.1·§8.5·§13·§18.9·§18.10과 §3.2의 자식 goroutine 예외("한도 새로고침 조회 하나" → "조회 작업자 하나, 30초 Hive 타이머 포함")를 현재 동작으로 고친다.

3. **`portal-browser` — Chrome 또는 Edge로 로그인 창을 열고 쿠키를 읽는다** (약 160줄) — 설계 2.3. 부족한 것: 1-4.
   - 완료 조건 테스트:
     - `TestGateProcess`(core/gate)에 행: `StartDesktop`으로 띄운 helper가 손자 프로세스를 띄우고 먼저 끝나도 `stop`이 손자까지 끝내고 launcher를 회수한다(stop 뒤 helper의 종료가 관측됨, 두 번째 `stop`은 오류 없음). 기존 gate 실행의 창 숨김이 그대로다.
     - 새 contract `TestHivePortalBrowser`(cmd/theora). 레지스트리 읽기와 실행은 함수 값으로 주입해 OS 무관하게 검사한다.
     - 브라우저 고르기: ChromeHTML + chrome 경로 → chrome, 그 밖 → msedge, 둘 다 없음 → 설치 안내
     - 로그인 대기: 프로필 `lockfile`이 생겼다 지워지면 반환, 10초 안에 안 생기면 `브라우저를 띄우지 못함`, 15분(가짜 시계) → 시간 초과, ctx 취소 → 즉시 반환. 모든 경우 `stop`이 한 번 불림
     - 쿠키 읽기: 남은 `DevToolsActivePort`가 지워진 뒤 기동되고, 가짜 DevTools WebSocket(httptest Hijack)에 `Storage.getCookies` frame이 간다. 응답 쿠키가 그대로 돌아오고 `stop`이 불린다. Upgrade 거부·분할 frame·10초 무응답에서도 `stop`이 불린다
     - 로그인 창 인자에 `--remote-debugging-port`·`--enable-automation`이 없다
   - TESTS.md `cmd/theora`에 `HivePortalBrowser — Hive 포털 로그인은 기본 브라우저가 Chrome이면 Chrome, 아니면 Edge를 자동화 플래그 없이 전용 프로필로 열고, 창이 닫힌 뒤 같은 프로필의 쿠키를 CDP로 읽으며, 어느 경로로 끝나도 띄운 브라우저를 남기지 않는다. — DESIGN §8.1`을 더한다.
   - 리뷰 전 필수 검사: `go test ./core/gate -run '^TestGateProcess$' -count=1`, `go test ./cmd/theora -run '^TestHivePortalBrowser$' -count=1`, `go test ./core/policy -run '^TestContractList$' -count=1`. 실제 브라우저 창과 UI 비정상 종료 때 브라우저 정리(KILL_ON_JOB_CLOSE)는 착륙 뒤 운영 관찰이다.
   - 읽을 DESIGN 절: §8.1, §3.2 플랫폼 분기·동시성, §6 gate 실행기, §2.2, §13, §3.3.
   - 변경 허용 경로: `core/gate/process_windows.go`, `core/gate/process_unix.go`, `core/gate/gate.go`, `core/gate/process_test.go`, `cmd/theora/browser_windows.go`, `cmd/theora/browser_other.go`, `cmd/theora/hive_browser.go`, `cmd/theora/hive_browser_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`.
   - touches: `core/gate/process_windows.go`, `core/gate/process_unix.go`, `core/gate/gate.go`, `cmd/theora/browser_windows.go`, `cmd/theora/browser_other.go`, `cmd/theora/hive_browser.go`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/TESTS.md`.
   - deps: `portal-poll`(같은 DESIGN 장).

   brief — 왜: 콘솔이 연 창의 HttpOnly 쿠키는 Theora가 읽을 수 없고, Hive는 Google·Apple 로그인도 받아 Theora 폼으로는 로그인할 수 없다. Edge·Chrome은 실행 뒤 다른 프로세스로 넘기므로 표준 실행 정리로는 끝나지 않는다. 무엇을: 브라우저 고르기, 로그인 창과 창 닫힘 대기, headless 재기동과 CDP 쿠키 읽기를 둔다. 콘솔 연결은 하지 않는다. 어떻게: 프로세스 그룹은 새로 만들지 않고 gate 실행기를 `StartDesktop`으로 내어 쓴다(정지 띄움·job 배정·배정 실패 Kill이 이미 있다). desktop 실행만 창을 보이고 job을 소유자와 함께 끝낸다. 레지스트리는 `golang.org/x/sys/windows/registry`, WebSocket은 `net/http` Upgrade 한 요청으로 새 의존 없이 한다. 모든 반환 경로가 `stop`을 부른다. DESIGN §3.2 플랫폼 예외와 §8.1 Hive 포털 로그인 문단, §13 브라우저 프로필을 현재 동작으로 쓴다.

4. **`portal-login` — 설정에서 포털 로그인 버튼으로 세션을 저장한다** (약 120줄) — 설계 2.4. 부족한 것: 1-5, 1-6.
   - 완료 조건 테스트: 새 contract `TestHivePortalLogin`(cmd/theora). `openLogin`·`readCookies`는 함수 값으로 주입한다.
     - `/provider/portal` 202 → 설정 응답 `portal_logins[key].pending` 참 → 가짜 쿠키·가짜 포털 조직 → 세션 파일(0600), 계정 행 `portal:true`, pending 거짓, `login` 신호 두 번(시작·끝), 엔진 wake
     - 엔진이 돌고 있으면 저장 뒤 runtime `quota` 신호 파일이 생긴다
     - 중복 409, Hive 아닌 key 400, 로그인 안 된 쿠키 → `portal_logins[key].error` `Hive에 로그인되지 않았습니다`, 조직 조회 무응답(가짜 시계·ctx) → `Hive 포털에 연결하지 못함`이고 pending 해제, 브라우저 없음 → `portal_logins[key].error` 설치 안내
     - 오류 문구·응답에 쿠키 값이 없다
     - UI 취소 → goroutine이 끝나고 WaitGroup join이 돌아온다
     - 포털 로그인 진행 중(포털 잠금 보유) `/provider/disconnect` → 409이고 자격 파일·세션·프로필이 모두 남는다. 다른 보유자가 잠금을 쥔 경우도 같다. 테스트는 같은 경로를 `codex.LockFile`로 따로 열어 쥔다. OS 잠금은 핸들 단위라 같은 프로세스 안의 다른 핸들도 다른 보유자로 막힌다(`core/codex/contract_authentication_test.go:436`의 기존 검사와 같은 방식). 실제 다른 프로세스는 띄우지 않는다(DESIGN §3.3의 실제 실행 허용 파일 밖). 로그인이 끝난 뒤 `키 삭제`는 셋을 모두 지운다
     - 다른 보유자가 포털 잠금을 쥐고 있으면 `/provider/portal`이 409다
     - 잠금을 먼저 쥔 삭제가 끝난 뒤 들어온 `/provider/portal`은 400이고 `.browser/` 폴더가 생기지 않는다
     - views.js: 계정 렌더 행에서 hive 키 계정의 `포털 로그인`/`다시 로그인` 버튼, `pending` 문구, `portal_logins` 오류 줄
   - TESTS.md `cmd/theora`에 `HivePortalLogin — 설정의 포털 로그인은 Hive 키 계정마다 하나만 진행하며, 결과를 계정 행 상태와 login 신호로 알리고, 키 삭제는 포털 세션과 프로필을 함께 지운다. — DESIGN §18.9`를 더한다.
   - 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestHivePortalLogin|TestConsoleAccounts)$' -count=1`, `go test ./core/policy -run '^TestContractList$' -count=1`.
   - 읽을 DESIGN 절: §8.4 계정 추가·삭제, §18.9 계정, §18.11 쓰기, §3.2 UI goroutine 예외, §13, §3.3.
   - 변경 허용 경로: `cmd/theora/hive_login.go`, `cmd/theora/hive_login_contract_test.go`, `cmd/theora/console_write.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_order.go`, `cmd/theora/telegram_settings.go`, `cmd/theora/console_accounts.go`, `cmd/theora/account_login.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console_account_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/hive_login.go`, `cmd/theora/console_write.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_order.go`, `cmd/theora/telegram_settings.go`, `cmd/theora/console_accounts.go`, `cmd/theora/account_login.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - deps: `portal-poll`, `portal-browser`, `console-all-projects/shared-settings`(Goal 경계 선행).

   brief — 왜: 브라우저 로그인과 잔액 조회가 있어도 운영자가 설정에서 시작할 방법이 없고, 기존 로그인 완료 판정은 이미 있는 계정의 포털 로그인을 알지 못한다. 무엇을: `/provider/portal` 경로, key별 진행 상태와 오류(설정 응답 `portal_logins`), 계정 행 `portal` 필드와 버튼, 진행 중 삭제 409, 세션 저장, 계정 삭제 때 세션·프로필 삭제, UI 종료 때 join을 둔다. 어떻게: 기존 비동기 로그인처럼 `c.ctx` goroutine과 `login` 변경 신호를 쓰고, 표시는 설정 다시 읽기에 맡긴다. 세션 파일은 `portal-poll`의 잠금 쓰기를 쓴다. DESIGN §8.4·§18.9·§18.11·§3.2 UI 예외를 현재 동작으로 고친다.
