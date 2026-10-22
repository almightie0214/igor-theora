# Claude 키 계정의 크레딧 잔액을 콘솔에 보인다 (claude-balance)

설정 화면의 Claude 키 계정에서 `포털 로그인`을 누르면 Hive와 같은 브라우저 창이 platform.claude.com을 연다. 운영자가 로그인하고 창을 닫으면 Theora가 Console 세션 쿠키를 보관하고, 엔진이 Hive 세션 계정과 같은 30초 조회로 그 키 조직의 선불 크레딧 잔액을 읽어 계정 행과 사용현황 패널에 `잔액 $x.xx`로 보인다.

## 0. 결과

**요청 (운영자, 2026-10-23).**
- "claude 의 api key 가 정상작동 하는걸 확인했어. 화면에는 크레딧 표시가 되고있지 않은데, 이걸 해결할 방법이 있는지 확인해봐."
- "https://platform.claude.com/api/organizations/9f4ca9b1-…/prepaid/credits 그런데 웹에선 이걸 치고있어."
- "Hive 포털처럼 platform.claude.com 로그인 세션으로 Claude 키 조직 잔액을 표시하는 Goal 초안을 만들어줘."

**정한 것.**
- 잔액은 Console 웹 세션으로만 읽힌다(외부 사실). 그래서 Hive 포털 로그인과 같은 길(브라우저 창 → 세션 쿠키 보관 → 엔진 조회)을 쓴다. 새 로그인·조회 구조를 만들지 않고, Hive로 고정된 자리를 provider 표 하나로 넓힌다.
- 조회 대상 조직은 그 키의 조직이다. 키 요청 응답의 `anthropic-organization-id`로 정하므로, 로그인한 계정이 여러 조직에 속해도 키와 다른 조직의 잔액을 보이지 않는다.
- 조회 간격·중단·잠금·저장 규칙은 Hive 세션 계정과 같다(DESIGN §8.5 조회 시점, §8.1 세션 파일).

**결과.**
- Claude 키 계정 행에 `포털 로그인` 버튼이 있다. 누르면 Chrome 또는 Edge 창이 platform.claude.com을 연다. 운영자가 로그인하고 창을 닫으면 계정 행과 사용현황 패널이 `잔액 $x.xx`를 보인다.
- 엔진이 도는 동안 잔액은 30초마다 갱신된다. 크레딧 소진은 지금처럼 모델 요청의 400 `credit balance is too low`로 다음 대상에 넘어간다.
- 세션은 로그인부터 7일이다(조회가 연장하지 않는다). 끊기면 계정 행에 `포털 로그인 필요`와 버튼이 보인다. 모델 호출은 API 키로 계속 된다.
- 로그인한 계정이 키 조직에 접근하지 못하면 `Claude 키 조직에 로그인되지 않았습니다`가 뜨고 세션을 저장하지 않는다.
- `키 삭제`는 세션 파일과 전용 브라우저 프로필도 지운다. 세션이 없는 Claude 키 계정은 지금처럼 `API 크레딧`이다.

**확인.**
- 리뷰 전 필수: 각 Task의 완료 조건 테스트다. 가짜 Console 서버(httptest)와 기존 가짜 브라우저 주입으로 잔액·조직·쿠키 갱신·401/403·로그인 경로를 검사한다. gate 원문이 증거다.
- 착륙 뒤 운영 관찰(운영자, 실제 Claude Console 계정, 운영 프로젝트):
  1. claude-auth-5(…PgAA) 행의 `포털 로그인`으로 platform.claude.com에 Google 계정으로 로그인된다.
  2. 창을 닫으면 계정 행에 잔액이 보이고 Console 결제 화면(`Settings → Billing`)의 잔액과 같다.
  3. 모델 요청을 몇 번 보낸 뒤 30초 안에 잔액이 줄어 보인다.
  4. 화면과 세션 파일의 존재·mtime(값은 읽지 않는다)을 `.theora/evidence/claude-balance/`에 남긴다.

**외부 사실 (세션 확인, 2026-10-23, 키 조직 9f4ca9b1 "Individual Org").**
- Console 결제 화면은 `GET https://platform.claude.com/api/organizations/{org}/prepaid/credits`를 부른다(운영자 관찰). 인증 없이 보내면 Cloudflare 화면이 아니라 JSON 403 `account_session_invalid`이다.
- 같은 주소에 API 키를 보내면(워크스페이스 범위 키, 또는 조직 범위 키 + `anthropic-workspace-id`) 403 `account_session_invalid`, OAuth 토큰은 403 `oauth_token_not_accepted`이다. api.anthropic.com host도 같다. 웹 세션만 받는다.
- Admin API(`cost_report`·`spend_limits`·`workspaces`)는 조직 범위 키로도 403 `Missing permissions`이다. 문서상 Admin API는 개인 조직에 없고 Spend Limits API는 Claude Enterprise 전용이다. 잔액 대신 쓸 수 있는 API 경로가 없다.
- `GET https://api.anthropic.com/v1/models`(키, 무료)는 200이고 응답 헤더에 `anthropic-organization-id: 9f4ca9b1-…`와 `anthropic-workspace-id`가 있다. 잔액 헤더는 없다.
- 구독 OAuth의 `/api/oauth/organizations/:org/prepaid/credits`는 path의 조직을 무시하고 구독 조직(75cdb51f) 값을 돌려준다. 키 조직 잔액의 출처가 아니다.

**등록 전 probe (2026-10-23, Edge, `.theora/evidence/claude-balance/probe.md`).** Hive probe와 같은 방법(새 프로필 Edge 창 → 운영자 로그인 → 창 닫힘 → headless + CDP `Storage.getCookies`, 값은 출력하지 않음)이다.
- 자동화 플래그 없는 창에서 `https://platform.claude.com/login` 로그인이 되었다. 프로필 `lockfile`이 생겼다가 창을 닫자 사라졌다.
- 세션 쿠키는 `sessionKey`(Domain `.platform.claude.com`, Path `/`, HttpOnly, 로그인 +7일)이다. Go `net/http` 요청에 이 쿠키 하나와 `Accept: application/json`만 실어도 `prepaid/credits`가 200이다. Cloudflare 화면은 없다.
- 응답은 `{amount:9974, currency:"USD", balance:{credits:{amount_minor:9974, exponent:2}}, promo_tranches:[…], …}`이다. 잔액은 `amount`(USD 센트) $99.74이며 Console 결제 화면 값이다. 이 조직의 잔액은 구독이 준 promo API 크레딧이다.
- 응답의 `Set-Cookie`는 `__cf_bm`뿐이고 `sessionKey`는 회전·연장되지 않는다. 세션은 로그인부터 7일이다.
- 접근할 수 없는 조직 id → 404 `not_found_error`. 세션 없음 → 403 `account_session_invalid`.

## 1. 부족한 것

1-1. **Claude 잔액을 읽는 코드가 없다.**
- `core/claude/options.go`의 `Options`는 키 계정에서 QuotaURL을 비운다. 키 요청 헤더에는 잔액이 없다.
- 쿠키 요청·`Set-Cookie` 갱신·쿠키 가림은 `core/codex/hive_portal.go`의 `HivePortal`에 있지만 경로·응답 해석·오류 문구가 Hive로 고정되어 있다.

1-2. **키의 조직 id를 읽는 곳이 없다.**
- `Client.CheckAccess`(`core/codex/query.go`)는 `ModelsURL` 200만 보고 응답 헤더를 버린다.

1-3. **세션 파일·조회가 Hive로 고정되어 있다.**
- `portalSessionPath`(`cmd/theora/hive_portal_file.go`)는 provider가 `hive`가 아니면 경로가 없다. `portalRound`도 `hive`와 `codex.HivePortalBase`·`HivePortal.Balance`를 고정한다.
- `childSignals.pollSessions`(`cmd/theora/child_signals.go`)는 `accountFiles(dir, "hive")`의 모든 계정을 `queryAccount`에 넘긴다. Hive는 QuotaURL이 없어 `queryAccount`가 세션 없는 계정을 건너뛰지만, 이 순회를 `claude`로 넓히면 QuotaURL이 있는 Claude OAuth 계정이 30초마다 구독 usage를 조회하게 된다. 30초 차례의 대상(세션 파일이 있는 키 계정)을 고르는 규칙이 한 곳에 없다.
- `queryAccount`의 세션 판정(QuotaURL이 비면 세션 파일을 본다)과 콘솔 `tracked`(`consoleAccount`)는 이미 provider 중립이다. Claude 키는 QuotaURL이 비어 있어 세션 파일만 있으면 그대로 맞는다.
- `fileProvider.quota`는 `portalRound`를 먼저 부르므로, 세션 경로가 생기는 계정은 수동 조회에서도 포털로 간다. 세션 경로를 키 계정에만 두어야 OAuth 계정이 이 경로를 타지 않는다.

1-4. **로그인·삭제·버튼이 Hive로 고정된다(선행 설계의 약속, 현재 코드 아님).**
- 미착륙 `hive-balance/portal-login`의 설계(docs/design/hive-balance.md §2.4)는 Hive 키 계정만 받는 `/provider/portal`, Hive 포털 주소, `thehive.ai` 쿠키 Domain 거르기, `FindOrg`, Hive 계정 삭제, 계정 행의 Hive 키 버튼을 만든다.
- 그 설계의 조직 조회는 포털 요청이라 2.1의 15초 상한을 받는다. Claude 키 조직 조회는 `Client.get`을 쓰는데, `Client.get`·`CheckAccess`는 받은 ctx만 쓰고 스스로 상한을 걸지 않는다. 로그인 goroutine의 `c.ctx`로 부르면 응답이 끝나지 않을 때 pending과 포털 잠금이 남는다.

1-5. **이름이 Hive로 되어 있다.** 두 provider가 쓰게 되는 파일·형·contract가 `hive_*`, `HivePortal`, `HivePortalBrowser`(그리고 선행 설계의 `HivePortalLogin`)다.

## 2. 설계

### 2.0 이름 (각 Task 안에서)

두 provider가 쓰게 되는 Hive 이름은 그 코드를 바꾸는 Task가 같은 diff에서 바꾼다. 별도 commit·절차를 두지 않으므로 이름 변경도 gate·독립 리뷰·엔진 병합을 그대로 거친다. 동작은 바꾸지 않는다.
- `claude-credits`: `core/codex/hive_portal.go` → `portal.go`, 형 `HivePortal` → `Portal`, Hive 전용 메서드 `FindOrg`·`Balance` → `HiveOrg`·`HiveBalance`(`HivePortalBase`는 그대로), 내부 영어 오류 문구 `hive portal …` → `portal …`. 컴파일에 필요한 호출처(`cmd/theora`의 세션 파일·로그인·실행 설정 코드와 그 테스트)와 이 형을 이름으로 적은 DESIGN 문장(§8.1 세션 파일, §8.5 Quota·조회 시점, §13 세션 파일)을 함께 고친다.
- `claude-portal`: `cmd/theora/hive_portal_file.go` → `portal_file.go`, `hive_login.go` → `portal_login.go`, `hive_browser.go` → `portal_browser.go`와 각 `_contract_test.go`, contract `HivePortalLogin` → `PortalLogin`, `HivePortalBrowser` → `PortalBrowser`(테스트 함수·`contracts_test.go`·TESTS.md 줄). DESIGN의 파일 이름과 "Hive 포털 로그인" 문단 제목(→ `포털 로그인`)도 같은 Task가 바꾼다.
- 사용자에게 보이는 한국어 문구는 바꾸지 않는다.

### 2.1 Claude 잔액과 키 조직 (Task `claude-credits`)

**잔액.** `core/codex/portal.go`에 `func (p *Portal) ClaudeBalance(ctx, client, base string, now time.Time) (Quota, error)`를 더한다. 요청은 Hive와 같은 `p.get`(쿠키 싣기·redirect 금지·15초·64KiB·`Set-Cookie` 반영·쿠키 가림·401/403 → `ErrPortalLogin`)이다.
- 경로: `GET {base}/api/organizations/{p.Org}/prepaid/credits`. `ClaudeConsoleBase = "https://platform.claude.com"`.
- 해석: 정수 `amount`(USD 센트)를 Coral·Hive와 같은 `$<소수 둘째 자리>` Credits로 바꾸고, 양수면 `usable`·0이면 `none`이다. `amount`가 없거나 정수가 아니거나 음수(구독 조직 응답의 `-1`)거나 `currency`가 `USD`가 아니면 `ErrQuotaFormat`이다. 다른 필드(promo 내역 등)는 읽지 않는다.
- 404는 그 세션의 계정이 키 조직에 접근하지 못한다는 뜻이므로 403과 같이 `ErrPortalLogin`이다. 다른 계정으로 다시 로그인해야 풀린다.
- 더 싣는 헤더는 없다(probe).

**키 조직.** `core/codex/query.go`에 `func (c *Client) Organization(ctx) (string, error)`를 더한다. `CheckAccess`와 같은 인증·`ModelsURL` 요청을 보내고 200 응답의 `anthropic-organization-id`를 돌려준다. 헤더가 없으면 오류 `조직 id가 없음`이다. 그 밖의 응답은 `CheckAccess`와 같은 오류다. Claude 키에만 쓴다.
- **시간 상한은 포털 요청과 같은 규칙이다.** `Organization`은 받은 ctx 안에서 스스로 포털 요청과 같은 15초 상한(`portalTimeout`)을 건다. 로그인 경로의 요청은 조직 조회·잔액 모두 호출자의 상한에 기대지 않으므로, 응답이 끝나지 않아도 로그인이 끝나고 pending·포털 잠금이 풀린다.

### 2.2 provider 표 (Task `claude-portal`)

`cmd/theora/portal_file.go`에 포털을 쓰는 provider의 표 하나를 둔다. Hive 고정 자리는 모두 이 표를 읽는다. 행이 없는 provider는 지금처럼 세션 경로가 없다.

```go
type portalSpec struct {
	base    string                                   // 잔액 host (테스트는 fileProvider.portalBase로 바꿈)
	login   string                                   // 로그인 창 주소
	host    string                                   // 쿠키 Domain 거르기 기준 host
	balance func(p *codex.Portal, ctx context.Context, client *http.Client, base string, now time.Time) (codex.Quota, error)
	org     func(ctx context.Context, project, key string, portal *codex.Portal) error
}
```

| provider | base | login | host | 조직 |
|---|---|---|---|---|
| hive | `HivePortalBase` | `https://portal.thehive.ai/` | `portal-customer-api.thehive.ai` | 세션으로 `HiveOrg` |
| claude | `ClaudeConsoleBase` | `https://platform.claude.com/login` | `platform.claude.com` | 키로 `Client.Organization` |

- **포털 계정 판정은 `portalSessionPath` 하나가 한다.** 표에 provider가 있고 그 자격 파일이 키 계정(`IsAPIKey`)일 때만 `<자격 파일 stem>.portal.json` 경로가 있다. 그래서 OAuth 계정은 세션 파일이 생길 수 없고, 있더라도 `portalRound`·`tracked`·삭제가 보지 않는다. 세션 경로를 쓰는 곳(조회·tracked·로그인·삭제·화면 `portal`)은 모두 이 함수를 거친다.
- **30초 차례의 대상은 세션 파일이 있는 포털 계정뿐이다.** `pollSessions`는 표의 provider마다 `accountFiles`를 돌되, `readPortalSession`이 성공한 계정만 `queryAccount`에 넘긴다. Claude OAuth 계정과 세션 없는 키 계정은 30초 차례에 들어가지 않는다. 수동 조회(`all`)의 대상은 지금과 같다.
- `portalRound`는 key의 provider 행의 `balance`를 쓴다. 중단 표시·잠금·저장·오류 문구는 그대로다.
- 로그인(`portal_login.go`): `/provider/portal`은 표에 있는 provider의 키 계정을 받는다. 창 주소는 `login`, 쿠키는 `host`와 domain-match하는 것만 옮기고, 조직은 `org`로 정한다. Claude는 쿠키를 저장하기 전에 그 조직으로 `ClaudeBalance`를 한 번 불러 `ErrPortalLogin`(세션 없음 403, 키 조직 접근 없음 404)이면 `Claude 키 조직에 로그인되지 않았습니다`로 끝낸다. 로그인 확인과 첫 잔액이 같은 요청이다.
- 삭제: `logoutAccount`의 세션·프로필 삭제는 세션 경로가 있는 계정 전부다.
- 화면: 계정 행 조각(`cmd/theora/console/views.js.d/34-accounts.js`)의 포털 버튼·`pending`·오류 줄은 계정 행에 `portal` 필드가 있는 계정 전부에 그린다(provider 이름으로 고르지 않는다). `consoleAccount`는 `portalSessionPath`가 경로를 주는 계정에만 `portal`을 싣는다.

**세션 유지.** Console 응답은 `sessionKey`를 회전·연장하지 않는다(probe). 세션은 로그인부터 7일 쓰이고, 만료 뒤 403이 `포털 로그인 필요`가 된다. 응답의 다른 `Set-Cookie`(`__cf_bm`)는 Hive와 같은 규칙으로 저장되며 동작에 영향이 없다. 30초 조회는 잔액 갱신을 위해 같은 작업자를 그대로 쓴다.

### 2.3 DESIGN에 쓰는 현재 동작

- `claude-credits`: §8.5 Quota 문단의 포털 조회에 `ClaudeBalance`와 `Client.Organization`.
- `claude-portal`(`docs/core`의 Hive 포털 문장을 grep해 고른 목록이다):
  - §3.2 동시성의 "조회 작업자 하나(30초 Hive 타이머 포함)" → 30초 포털 타이머. 플랫폼 분기의 "Hive 로그인 브라우저"·"Hive 포털 로그인의 기본 브라우저 찾기" → 포털 로그인(`03-budgets.md`).
  - §8.1 세션 파일 문단(Hive 키 계정 → 포털 provider 표의 키 계정), 포털 로그인 문단(provider 표의 로그인 주소·쿠키 host·조직), 범위 문단의 "§13.4의 Hive 행과 포털 host" → Hive·Claude 행.
  - §8.4 키 삭제(포털 계정이면 세션·프로필도 지움).
  - §8.5 Quota 문단의 포털 조회(provider 표), 표 Claude 행(키 계정은 세션이 있으면 30초마다 `prepaid/credits`, 없으면 `API 크레딧`), 조회 시점의 "`hive`는 30초 타이머", "Claude API 키와 세션이 없는 Hive는 건너뛰며", "Hive 세션 계정", 저장 실패 문구의 Hive.
  - §13.4 Claude 행에 `platform.claude.com/api/organizations/{org}/prepaid/credits`(세션 쿠키). §13 조회 문장(`한도·잔액 조회는 … UI가 아니라 엔진이 한다`)에 예외 "포털 로그인의 확인 요청(Hive 조직 찾기, Claude 키 조직 조회와 잔액 한 번)은 UI의 로그인 goroutine이 한다"와 30초 대상 "포털 세션 계정". 세션 파일·브라우저 프로필 문단의 Hive → 포털 계정.
  - §18.9 계정의 "조회가 없는 Claude 키와 세션이 없는 Hive" → 세션이 없는 Claude·Hive 키. §18.10의 같은 문장과 "포털 세션 파일이 있는 Hive 키 계정" → 포털 세션 키 계정.
  - TESTS.md `QuotaRefresh`·`ConsoleAccounts`·`PortalLogin` 줄.

## 3. 하지 않는 것

1. Admin API의 사용액 표시. 개인 조직에서 열리지 않고 잔액이 아니다.
2. 같은 조직의 키 계정끼리 세션 공유. 키 계정마다 로그인한다.
3. Claude OAuth(구독) 계정의 포털 로그인. 구독 조직 잔액은 이 Goal 밖이다.
4. 잔액으로 Claude 키 대상을 미리 건너뛰기. 소진은 지금처럼 400 credit-low로 넘어간다.
5. 브라우저·OS 범위 확장. Hive 포털 로그인과 같다(Chrome·Edge, Windows).

## 4. Task

공통 규칙: 전체 검사는 gate가 한다.

1. **`claude-credits` — Console 세션으로 Claude 키 조직 잔액을 읽는다** (약 60줄과 이름 변경) — 설계 2.0·2.1. 부족한 것: 1-1, 1-2, 1-5.
   - 완료 조건 테스트: `TestProviderQuota`에 행을 더한다. httptest Console로 검사한다.
     - `{"amount":9974,"currency":"USD",…}` → Credits `$99.74`·usable, `amount:0` → none, `amount:-1`·`amount` 없음·소수·`currency:"EUR"` → `ErrQuotaFormat`
     - 401·403·404 → `ErrPortalLogin`, 500 본문의 쿠키 값이 오류 문자열에 없음, Cookie 헤더만 있고 Authorization·x-api-key가 없음
     - 응답 `Set-Cookie`가 같은 이름 쿠키를 바꾼다
     - `Client.Organization`: 200 + `anthropic-organization-id` → 그 값, 헤더 없음 → 오류, 401 → `CheckAccess`와 같은 거부
   - TESTS.md `ProviderQuota` 줄에 "Claude Console 세션 잔액과 키 조직"을 더한다. 이름 변경 뒤에도 기존 Hive 행이 그대로 통과한다.
   - 리뷰 전 필수 검사: `go test ./core/codex -run '^TestProviderQuota$' -count=1`.
   - 읽을 DESIGN 절: §8.5 Quota·표, §8.1 API 키, §13, §3.3.
   - 변경 허용 경로: `core/codex/hive_portal.go`, `core/codex/portal.go`, `core/codex/query.go`, `core/codex/contract_provider_quota_test.go`, `core/codex/provider_fixture_test.go`, `cmd/theora/hive_portal_file.go`, `cmd/theora/hive_login.go`, `cmd/theora/run.go`, `cmd/theora/account_quota_contract_test.go`, `cmd/theora/hive_login_contract_test.go`, `docs/core/TESTS.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`.
   - touches: `core/codex/hive_portal.go`, `core/codex/portal.go`, `core/codex/query.go`, `cmd/theora/hive_portal_file.go`, `cmd/theora/hive_login.go`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`.
   - deps: `hive-balance/portal-login`(Goal 경계 선행).

   brief — 왜: Claude 키 조직의 잔액은 Console 웹 세션으로만 읽히고, 키 요청에는 잔액도 조직 id 저장도 없다. 무엇을: 쿠키 묶음과 조직 id로 `prepaid/credits`를 읽어 Quota로 바꾸는 `Portal.ClaudeBalance`와, 키 응답 헤더로 조직 id를 읽는 `Client.Organization`을 둔다(포털 요청과 같은 15초 상한을 스스로 건다). 두 provider가 쓰게 되는 `HivePortal`과 그 파일은 설계 2.0대로 `Portal`·`portal.go`로 바꾼다. 어떻게: 요청·쿠키 갱신·가림은 기존 `Portal.get`을 쓰고 Credits 형식은 Coral·Hive와 같다. 파일 IO는 하지 않는다. DESIGN §8.5에 현재 동작으로 쓴다.

2. **`claude-portal` — Claude 키 계정도 포털 로그인과 30초 잔액을 쓴다** (약 90줄과 이름 변경) — 설계 2.0·2.2·2.3. 부족한 것: 1-3, 1-4, 1-5.
   - 완료 조건 테스트:
     - `TestQuotaRefresh` 새 case `ClaudePortalPoll`: 세션 파일이 있는 claude 키 계정은 30초마다 가짜 Console로 조회·저장되고, 세션 없는 claude 키·claude OAuth 계정은 30초 조회가 없다. 401 뒤 중단과 세션 교체 뒤 재개가 Hive와 같다.
     - `TestPortalLogin` 새 case: claude 키 계정의 `/provider/portal` → 창 주소가 표의 claude login, `platform.claude.com`과 domain-match하지 않는 쿠키는 저장되지 않음(`.platform.claude.com`·`.claude.com`은 저장), 조직은 가짜 키 응답의 `anthropic-organization-id`, 첫 잔액 403·404 → `Claude 키 조직에 로그인되지 않았습니다`이고 세션 파일 없음. 키 조직 조회가 응답하지 않으면 ctx가 끝날 때 오류로 끝나 pending이 풀리고 포털 잠금이 풀린다(다음 `/provider/portal`이 409가 아님). claude OAuth 계정 → 400. 키 삭제는 세션·프로필을 지운다.
     - `TestConsoleAccounts`: 세션 파일이 있는 claude 키 행이 `tracked:true`·`portal:true`, 세션 없는 claude 키 행은 `tracked:false`·`portal:false`, claude OAuth 행 옆에 `.portal.json`을 두어도 `portal`이 없고 `tracked`가 그대로다.
     - 계정 행 조각: `portal` 필드가 있는 claude 키 행에 `포털 로그인` 버튼, OAuth 행에는 없음.
   - 이름 변경 뒤 기존 Hive case(`HivePortalPoll`, 로그인·브라우저 case)가 그대로 통과한다.
   - TESTS.md `QuotaRefresh`·`ConsoleAccounts`·`PortalLogin` 줄의 Hive를 "포털 세션 키 계정(Hive·Claude)"으로 고친다.
   - 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestQuotaRefresh|TestPortalLogin|TestPortalBrowser|TestConsoleAccounts)$' -count=1`, `go test ./core/policy -run '^TestContractList$' -count=1`.
   - 읽을 DESIGN 절: §8.1 세션 파일·포털 로그인, §8.4 계정 삭제, §8.5 조회 시점·표, §13, §18.9·§18.10, §3.2 동시성·플랫폼 분기, §3.3.
   - 변경 허용 경로: `cmd/theora/hive_portal_file.go`, `cmd/theora/portal_file.go`, `cmd/theora/hive_login.go`, `cmd/theora/portal_login.go`, `cmd/theora/hive_browser.go`, `cmd/theora/portal_browser.go`, `cmd/theora/hive_browser_contract_test.go`, `cmd/theora/portal_browser_contract_test.go`, `cmd/theora/hive_login_contract_test.go`, `cmd/theora/child_signals.go`, `cmd/theora/console_accounts.go`, `cmd/theora/account_login.go`, `cmd/theora/console/views.js.d/34-accounts.js`, `cmd/theora/account_quota_contract_test.go`, `cmd/theora/portal_login_contract_test.go`, `cmd/theora/console_account_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/hive_portal_file.go`, `cmd/theora/portal_file.go`, `cmd/theora/hive_login.go`, `cmd/theora/portal_login.go`, `cmd/theora/hive_browser.go`, `cmd/theora/portal_browser.go`, `cmd/theora/child_signals.go`, `cmd/theora/console_accounts.go`, `cmd/theora/account_login.go`, `cmd/theora/console/views.js.d/34-accounts.js`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`.
   - deps: `claude-credits`.

   brief — 왜: 잔액을 읽을 수 있어도 세션 파일·30초 조회·로그인·삭제·버튼이 Hive로 고정되어 Claude 키 계정은 쓸 수 없다. 무엇을: 포털 provider 표 하나(잔액 host·로그인 주소·쿠키 host·잔액 함수·조직 함수)를 두고 Hive 고정 자리를 모두 그 표로 읽게 하며 claude 행을 더한다. 세션·로그인·브라우저 파일과 contract의 Hive 이름은 설계 2.0대로 바꾼다. 어떻게: 조회 작업자·잠금·중단 표시·저장 규칙은 그대로 쓴다. Claude 조직은 키 응답 헤더로, 로그인 확인은 첫 잔액 요청으로 한다. 화면은 provider 이름이 아니라 계정 행 `portal` 필드로 버튼을 그린다. DESIGN §8.1·§8.4·§8.5·§13·§18.9·§18.10을 현재 동작으로 고친다.
