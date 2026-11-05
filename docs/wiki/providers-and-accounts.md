---
description: 지원 provider(Token Harbor 포함)와 인증, 거부된 구독 계정의 같은 key 다시 로그인, 계정 순서·모델 사슬, 자격 거절과 요청 거부의 구분, 요청 재시도·실패 분류, Chat Completions 본문, 사용량 관측, 응답 모델 기록을 설명한다
---

# Provider와 계정

정본은 `docs/core/design/08-providers.md`(§8)다. 프로토콜은 `core/codex/`와 `core/claude/`, 계정 전환과 provider 조립은 `cmd/theora/account_*.go`의 `fileProvider`가 맡는다. 엔진은 `core/agent.Provider` 경계만 알고 전송 프로토콜·자격을 소유하지 않는다 ([[roles-and-agent-loop]]).

## provider 종류와 인증

| provider | 방식 | 인증 |
| --- | --- | --- |
| `codex` | ChatGPT Responses(OAuth 계정) 또는 OpenAI Responses(API 키 계정) | Theora가 직접 OAuth 로그인·갱신, API 키 가능 |
| `claude` | Messages | 직접 OAuth 로그인·갱신, API 키 가능 |
| `xai` | Responses | 직접 로그인 (출력된 URL + 코드) |
| `coral` | Coral Bricks Responses | API 키만 |
| `hive` | Hive Chat Completions | API 키만 |
| `tokenharbor` | Token Harbor Responses | API 키만 |

외부 모델 CLI의 설치나 자격 파일에 의존하지 않는다. CLI와 refresh token을 공유해 서로의 토큰을 회전시키는 일을 피하기 위해서다. `core/codex`의 순서 있는 `Providers` 표가 로그인 가능 여부·API 키 가능 여부·키 헤더를 소유하고, auth 파일 목록·CLI/콘솔 허용은 거기서 파생된다. 새 키 provider는 Options 함수 + 표 항목 + `cmd/theora`의 `providerPresets` 한 줄 + 설정 이름으로 추가한다 (`core/codex/provider.go`, `options.go`).

자격은 홈 `~/.theora/config/<provider>-auth.json`, 추가 계정은 `<provider>-auth-<n>.json`(0600, `fileio.WriteFile`의 임시 파일 + rename, [[file-replacement]])이다. 같은 자격 파일의 자동 갱신은 `codex.LockFile`의 OS 파일 잠금으로 프로세스 간 직렬화한다. 토큰은 로그·DB·콘솔 응답에 나오지 않는다 (`core/codex/redact.go`, [[config-and-home]]).

## OpenAI(`codex`) API 키 계정

키 계정은 별도 `openai` provider가 아니라 기존 `codex` 계정 목록에 들어간다. Claude와 같은 방식이며, 계정 순서가 OAuth → 키이면 OAuth 계정이 사용량·크레딧 소진으로 막힐 때 같은 요청이 키 계정으로 넘어간다. 비용 한도는 OpenAI 대시보드에 맡기고 Theora는 지출 상한이나 금액 추정을 두지 않는다 (`docs/design/openai-api-key.md`).

- **표와 자격.** `codex.Providers`의 codex 항목이 `Key: true`이고 `KeyOnly`는 아니라 OAuth 로그인이 그대로 남는다. 자격 파일 검증·콘솔 `/provider/key` 허용은 이 표에서 파생된다 (`core/codex/provider.go`). 프로젝트·조직 ID는 받지 않는다. 인증은 `Authorization: Bearer <키>` 하나이며 workspace 필드는 Claude만 쓴다 (`cmd/theora/console_provider.go`의 `providerKey`).
- **요청 갈래.** `CodexOptions(auth)`는 `auth.IsAPIKey()`로 갈라진다 (`core/codex/options.go`). 키 분기는 `POST https://api.openai.com/v1/responses`, `ModelsURL`은 `https://api.openai.com/v1/models`, 추가 헤더 없음, 본문·디코더는 OAuth와 같고 `QuotaURL`·`Quota`·`QuotaFromHeaders`는 없다. 그래서 `ChatGPT-Account-ID`·`OpenAI-Beta`·`Originator`·`session_id` 같은 ChatGPT 전용 헤더와 `wham/usage` 조회·`x-codex-*` 해석은 OAuth 계정에만 있다. 콘솔 계정 행은 `api_key` 종류와 플랜 `API 크레딧`으로 나오며 포털 세션이 있으면 tracked다 (`cmd/theora/console_accounts.go`; 아래 포털 절). OAuth 분기의 URL·헤더는 바뀌지 않았다. `cmd/theora/providers.go`의 `providerPresets`가 `codex.CodexOptions`를 `codex` 항목에 연결한다.
- **크레딧 소진.** 키 분기의 `Limit`인 `codexKeyLimit`(`core/codex/limit.go`)은 429 본문의 `error.type`이 `insufficient_quota`이거나 `error.code`가 `credit_balance_exhausted`·`organization_spend_limit_exceeded`·`project_spend_limit_exceeded`·`organization_usage_limit_exceeded`이면 `ErrCreditExhausted{Status:429}`로 끝내고 재시도하지 않는다. 그 계정은 한 시간 소진 상태가 되어 다음 계정·항목으로 넘어간다. `rate_limit_exceeded` 같은 다른 429는 기존 재시도를 따른다. OAuth의 `codexAccountLimit`은 `usage_limit_reached`·`usage_not_included`만 본다.
- **모델 없음.** 키 분기의 `Reject`는 HTTP 404의 원문 `error.code`가 `model_not_found`일 때만 `ErrModelUnsupported{Status:404}`로 바꾼다(ChatGPT 전용 모델 등). 다른 404와 OAuth의 404는 공용 거부다. `model_not_found` 코드는 공식 오류 문서에 없고 설계 시점에 공개 API 응답을 확인하지 못했다. 다른 404 코드가 오면 공용 요청 거부(`ErrRequestRejected`)로 드러난다. 미지원이 계정 전체를 한 시간 소진시키는 기존 규칙은 그대로이므로 ChatGPT 전용 모델로 소진된 키 계정은 다른 모델에도 한 시간 쓰이지 않는다.
- **모델 목록.** `Client.CatalogModels`는 `CatalogURL`이 비고 `ModelsURL`이 있으면 `ListedModels`(`data[].id`, 창 0)를 읽고, 그렇지 않으면 ChatGPT 카탈로그를 읽는다 (`core/codex/catalog.go`). 그래서 첫 계정이 키 계정이어도 명령 계층의 `provider == "codex"` 분기 하나가 자격 종류에 맞는 목록을 얻고, `Catalog`가 양수 창만 남기므로 키 목록의 창은 비어 역할 창은 저장 능력·코드 표로 정해진다.
- **키 확인 문구.** 등록 때 `checkProviderKey`가 `Client.CheckAccess`(`/v1/models` GET 한 번)를 보내고 200이면 저장한다. 식별된 거부가 아닌 실패는 `providerKeyRejection(name, …)`이 표의 provider 이름으로 `<Name> 키 확인 실패 (HTTP <n>)`을 만든다(`cmd/theora/console_key_error.go`). 예전에는 provider와 무관하게 `Claude 키 확인 실패`로 나왔다. 401·403은 "키가 거부됐습니다"로, workspace 문구는 Claude 전용이다. 번역 문구는 `core/lang/*/api.json`에 있다.
- **보안 정본.** 외부 전송 대상 표(`docs/core/design/13-security.md` §13.4)의 Codex 행은 OAuth 목적지(chatgpt.com·auth.openai.com)와 키 계정 목적지(api.openai.com의 `/v1/responses`·`/v1/models`, Bearer API 키)를 구분해 적는다.
- **범위와 확인 한계.** 모델 요청에는 `OpenAI-Organization`·`OpenAI-Project` 헤더를 추가하지 않는다. 별도 `openai` provider, (계정, 모델) 단위 소진, SSE `response.failed`의 `insufficient_quota` 처리도 없다. 잔액 조회는 아래 포털 경로로 분리된다. OpenAI API 키 설계 시점에는 OAuth Codex 본문(`include`·`store:false`·`prompt_cache_key`·`tool_choice`)의 공개 API 수용을 실행해 보지 않았다. 이후 64자 캐시 키의 별도 API probe 범위와 변경된 Theora 호출의 확인 한계는 아래 전송 캐시 식별자 절에 있다.

## Token Harbor(`tokenharbor`)

`tokenharbor-provider` Goal의 결과다(설계 문서 `docs/design/tokenharbor-provider.md`는 저장소에서 지워졌다). 콘솔에서 Token Harbor API 키를 넣으면 여섯 번째 provider 계정이 생긴다. Coral과 같은 Responses 키 provider이며 새 훅이나 로그 장치 없이 기존 문법(등록 표 세 곳, preset 함수 하나, `Reject`·`Limit`)만 쓴다.

- **등록 세 곳.** `core/codex/provider.go`의 `Providers`(`{ID: "tokenharbor", Name: "Token Harbor", Key: true, KeyOnly: true}`), `core/config/context.go`의 `Providers`(역할 설정이 받는 이름), `cmd/theora/providers.go`의 `providerPresets`(`codex.TokenHarborOptions()` 연결)다. 자격 파일 검증·콘솔 계정·키 확인·모델 목록은 표에서 따라온다. 콘솔 점 색은 `console.css.d/01-parts.css`의 `--p-provider-tokenharbor-icon`, `22-providers.css`의 `.provider-tokenharbor`, `theme.js`의 provider 목록 두 곳에 있다.
- **요청.** `TokenHarborOptions()`(`core/codex/options.go`)는 `POST https://tokenharbor.ai/v1/responses`, 모델 목록 `https://tokenharbor.ai/v1/models`, 인증 `Authorization: Bearer <키>`를 쓴다. 본문은 `responsesBody(req, false)`, 디코더는 Coral과 함께 쓰는 `decodeWithoutReasoning`(reasoning 항목은 진행 표시에만 쓰고 기록에서 뺀다)이다. 모든 요청에 `x-th-confirm-spend: true`를 보낸다. 이 헤더가 없으면 잔액 절반을 넘을 듯한 호출이 400 `spend_confirmation_required`로 멈추므로, 폴백 provider로서 쓸 만큼 쓰게 하자는 운영자 결정이다. 지출 상한이나 금액 추정은 두지 않는다.
- **멈춤은 vendor code가 아니라 status로 가른다.** 멈춤 응답이 문서에 없고 한 번 시험해도 같은 응답이라는 근거가 없어서다. `Reject`는 401·403이면 nil이어서 기존 `ErrProviderRejected`(인증 대기)로 가고, 그 밖의 재시도하지 않는 거부는 모두 `ErrCreditExhausted{Status, Body}`다. `Limit`은 `Retry-After`가 있는 429(rate limit)면 nil로 기존 재시도를 따르고, 없는 429는 `ErrCreditExhausted`다. 408·5xx는 `retryStatus`(`core/codex/client.go`)대로 재시도한다. 잔액 소진을 판별하는 것이 아니라 알 수 없는 비인증 거부에 기존 전환 정책을 적용하는 것이다. 그래서 계정은 `accountOutcome`(`cmd/theora/account_switch.go`)에서 1시간 `exhausted`가 되고 사슬은 다음 대상으로 넘어간다.
- **로그.** 전환이 일어나면 기존 `provider model switch`·`provider account switch` 줄이 `run.log`에 남고 그 `detail`에 `credit: <응답 본문 요약>`(비밀 가림, 200자)이 들어간다. 다음 대상이 없을 때는 콘솔 계정 상태 사유에 같은 요약이 보인다. 새 거부 로그 장치는 없다.
- **하지 않은 것.** `QuotaURL`이 없어 잔액·Pass 사용량을 조회하거나 표시하지 않는다(조회 API가 없다). Chat Completions·Messages 경로, vendor code 목록도 없다. HTTP 200 스트림 안의 `response.failed` 분류는 Coral·Hive와 같이 공용 동작을 따른다.
- **검증.** `core/codex/contract_responses_protocol_test.go`(preset 표의 URL·Bearer·확인 헤더·reasoning 제외, `QuotaURL`·`Quota` 없음), `contract_authentication_test.go`·`provider_fixture_test.go`(키 파일 유효·거부 행), `contract_provider_quota_test.go`(400·402·413 exhausted, 401·403 rejected, 429의 `Retry-After` 유무, 408·503 재시도), `cmd/theora/account_switch_contract_test.go`의 `caseCoralChain`(tokenharbor 402 두 계정이 exhausted를 거쳐 codex로 끝남), `core/config/role_contract_test.go`(역할 수용), `cmd/theora/console_model_*_contract_test.go`(모델 목록 응답 키)에 행이 있다. 이 위키 작업에서 테스트를 실행하지는 않았다.
- **확인하지 못한 것.** 실제 키로 계정 추가·모델 목록·run 완주·`theora usage` 토큰을 본 착륙 뒤 운영 관찰(설계가 `.theora/evidence/tokenharbor-provider/`에 남기도록 한 것)은 확인하지 못했다. 멈춤 응답이 실제로 어떤 status로 오는지도 알지 못한다.

## Codex API 잔액과 공용 포털

`docs/design/codex-api-balance.md`의 선택은 별도 잔액 기능을 만드는 대신 Hive·Claude의 로그인·조회·저장·화면을 재사용하는 것이다. 잔액은 관측값이지 모델 호출을 선차단하거나 계정 소진 상태를 바꾸는 정책이 아니다. 비용 한도는 대시보드 책임이다.

- `cmd/theora/portal_file.go`의 `portalProviders`는 Codex의 로그인 주소·조직 확인·잔액 함수를 연결한다. `portalSessionPath`는 해당 공급자의 유효한 API 키 계정만 허용한다. OAuth 계정과 세션 없는 키는 포털 잔액 조회 대상이 아니다.
- `cmd/theora/portal_browser.go`는 Windows의 Chrome/Edge 전용 프로필에서 사람이 로그인한 창이 닫힌 뒤 headless 프로세스를 연다. `portal_codex_session.go`는 같은 loopback 포트의 page DevTools만 허용하고, 정확한 billing GET의 요청·추가 헤더·2xx 응답을 같은 requestId로 결합한다. 충돌·redirect·실패는 채택하지 않는다. 전체 헤더나 DevTools 원문을 저장하지 않고 세션 키와 조직만 얻는다. Hive·Claude는 기존 쿠키 방식을 쓴다.
- `portal_login.go`의 `codexPortalOrg`는 `Client.Organization`이 키의 모델 목록 응답에서 읽은 `openai-organization`과 브라우저 조직을 비교하고 첫 잔액 조회까지 성공해야 세션을 저장한다. 누락·모호한 조직은 추정하지 않는다 (`core/codex/query.go`, `options.go`). 로그인과 삭제는 계정별 파일 잠금을 공유하고, 늦은 응답은 `savePortalCookies`가 읽었던 파일과 현재 파일이 같을 때만 쓴다 (`cmd/theora/account_login.go`, `portal_file.go`).
- `core/codex/portal_codex.go`의 `CodexBalance`는 브라우저 세션 Bearer와 조직으로 `https://api.openai.com/v1/dashboard/billing/credit_grants`를 조회한다. 모델 API 키나 플랫폼 쿠키는 이 요청에 섞지 않는다. `total_available`은 유한한 0 이상 JSON 숫자여야 하고 `object`가 있으면 `credit_summary`여야 한다. 금액은 달러 소수 둘째 자리로 표시하되 양수 여부는 반올림 전 값으로 판정한다. 누락·실패는 0이 아니다. 공용 요청은 redirect를 따르지 않고 401/403을 로그인 필요로 분류하며 오류에서 세션 비밀을 가린다 (`core/codex/portal.go`).
- **조회는 사용자가 화면을 볼 때만 한다.** 계정 수에 비례하는 상시 주기 조회(예전의 30초 포털 순회)는 없다 (`docs/core/DESIGN.md` §16 "외부 조회"). 한도·잔액 조회는 `cmd/theora/child_signals.go`의 `childSignals` 일꾼 하나가 맡는다. 호스트가 `quota` 런타임 신호 파일을 소비하면(`check`→`mark`) 일꾼이 연결된 계정 전체를 한 바퀴 돌고(`refresh`, 계정당 15초 제한), 돌는 동안 들어온 신호는 표식 하나로 합쳐 다음 바퀴를 도는다. 신호를 쓰는 쪽은 콘솔의 `POST /quota/refresh`(`console_lifecycle.go`, 엔진이 꺼져 있으면 409)와 토큰 갱신 대기(`engineRefreshed`)다. 브라우저는 사용현황 카드를 열 때, 설정 또는 사용량 화면에 들어갈 때, 계정 추가 화면의 새로고침 버튼을 눌렀을 때, 그리고 다음 한도 창이 초기화되는 시각에 `refreshQuota()`(`console.js.d/52-log.js`)를 부른다(`26-quotas.js`, `08-route-apply.js`, `33-usage.js`, `40-accounts.js`). 종료 시 일꾼은 `close`가 모아 합류한다. 포털이 세션을 거부하면(401/403) 그 계정의 오류에 `포털 로그인 필요`(`portalRejected`)를 남기고 마지막 성공값은 보존한다. 스스로 읽는 조회가 없으므로 거부된 세션을 건너뛰는 상태는 두지 않는다: 사용자가 요청한 다음 바퀴는 그 세션을 다시 읽고, 새 세션 파일로 바뀌면 그 바퀴에서 잔액이 다시 저장된다 (`portal_poll_contract_test.go`의 `checkKeyPortalRejection`). 조회 실패는 마지막 성공값을 보존한다 ([[usage-analysis]]). 세션이 있어도 최신 조회 성공을 뜻하지 않는다.
- **구독 프로필**(Claude·xAI의 이메일·플랜)도 설정 화면이 `GET /api/settings?profiles=1`로 읽을 때만 외부에 묻는다. `consoleSettingsView`의 `profiles` 인자가 참일 때 `refreshProfiles`가 돌고, 자격 파일이 마지막 시도 뒤에 바뀌었거나, 마지막 시도가 성공이고 24시간이 지났을 때만 다시 물으며 실패한 시도는 자격이 바뀔 때까지 유지한다 (`console_profile.go`, `console.js.d/32-view.js`·`56-settings-save.js`). `profiles=1`이 없는 읽기(알림 탭·저장 후 상태 확인 등)는 묻지 않는다.
- `consoleAccount`는 설정 계정 행에 `portal`과 `tracked`를 제공한다. `consoleQuotas`의 `/api/quotas`는 별도 투영이므로 `portal`을 반환하지 않는다 (`cmd/theora/console_settings.go`). 설정 계정과 사용현황은 각각 기존 표시를 소비한다. 공통 내부 행을 쓴다는 이유만으로 두 응답의 필드가 같다고 가정하지 않는다 ([[review-lessons]]).

`core/codex/contract_provider_portal_test.go`에는 0·작은 양수·잘못된 응답·인증 격리와 오류 가림 fixture가 있다. 이 위키 작업에서 검사를 실행하지 않았다. 설계는 실제 headless 재방문, billing 요청과 모델 목록의 조직 헤더, 세션 수명을 미확인으로 두고 착륙 뒤 운영 관찰을 요구한다. 실제 로그인과 운영 대조가 수행됐는지는 확인하지 못했다. billing 경로는 설계상 현행 공식 API 참조 밖이다.

## Responses 전송 캐시 식별자

Codex API 키 요청의 `prompt_cache_key`는 최대 64자다. 내부 식별자에는 프로젝트 접두가 붙으므로 그대로 보내거나 접두를 제거하는 대신 전송 경계에서 전체 식별자를 고정 길이로 표현한다 (`docs/design/codex-cache-id.md`).

- `cmd/theora/engine_host.go`가 프로젝트 키를 경로의 SHA-256으로 만들고, `core/engine/types.go`의 `projectProvider.Complete`가 요청 `CacheKey`와 `RunID` 앞에 붙인다. `cmd/theora/account_switch.go`의 계정 선택·고정과 로그는 이 내부 값을 사용한다.
- `core/codex/types.go`의 `Request.cacheID`는 비지 않은 `CacheKey`를, 없으면 `RunID`를 골라 전체 바이트의 SHA-256을 소문자 hex 64자로 만든다. 둘 다 비어도 빈 문자열의 해시를 쓴다. 같은 입력은 같은 전송값을 만들고 프로젝트·대화·역할 차이도 입력에 남는다. 일부를 잘라 구분을 잃지 않기 위한 경계다.
- `responsesBody`는 이를 `prompt_cache_key`에 넣는다. Codex OAuth는 `core/codex/stream_progress.go`의 `sendAttempt`와 `core/codex/options.go`를 거쳐 같은 값을 `session_id`에도 쓴다. API 키 분기는 그 헤더를 보내지 않는다. 공통 Responses 본문을 쓰는 xAI·Coral에도 해시 표현이 적용되며 Hive의 Chat Completions는 이 본문을 쓰지 않는다. 캐시 유지 refresh도 같은 식별 경계를 쓴다 ([[roles-and-agent-loop#캐시 유지]]).
- `core/codex/contract_responses_protocol_test.go`의 `CacheIdentity`는 프로젝트 접두가 있는 대화·Task, 후속 요청, 다른 프로젝트·역할, `RunID` 대체, refresh와 OAuth 헤더 일치를 HTTP fixture로 검사하도록 작성됐다. fixture는 64자 초과를 400으로 거부한다. `core/codex/provider_fixture_test.go`는 OAuth와 키 본문의 일치를, `cmd/theora/account_switch_contract_test.go`는 계정 전환 중 전송 헤더를 검사한다. 이 위키 작업에서 테스트를 실행하지는 않았다.

설계에는 수정 전 별도의 실제 API probe에서 64자 합성 키가 수용됐다고 기록되어 있다. 이는 변경된 Theora의 운영 호출이나 캐시 적중을 확인한 증거는 아니다. 전송 키가 바뀐 직후 이전 캐시의 적중이 일시적으로 줄 수 있으며, 계정 정책·내부 식별자·운영 상태는 이 변경의 대상이 아니다.

## Chat Completions 요청 본문 (Hive)

Hive는 Responses 본문 대신 `core/codex/completions.go`의 `completionsBody`로 만든 Chat Completions 본문을 쓴다. 공통 `Request`의 항목(`Item`)을 `completionChat.add`가 메시지로 옮기고, 연속한 assistant 글과 `function_call`은 한 assistant 메시지(`content`와 하나의 `tool_calls` 목록)로 합친다. `reasoning` 항목은 이 방식에 저장된 생각을 실을 필드가 없어 버린다. `completionToolsFirst`는 도구 결과를 자기 호출 바로 뒤로 당기고 사이에 끼어든 안내(user 메시지 등)를 그 뒤로 보낸다. 이 방식이 도구 결과를 해당 호출 직후에만 받기 때문이다.

- **도구 인자는 항상 JSON 객체다.** 이전 응답에서 모아 둔 `Item.Arguments`를 다시 보낼 때 `completionArguments`가 원문을 `map[string]json.RawMessage`로 풀어 본다. 풀리고 `nil`이 아니면(JSON 객체) 원문 그대로 보낸다. 스트림이 끊기거나 모델이 깨뜨려 JSON이 아닌 원문(예: `{"path":`), 빈 문자열, 객체가 아닌 유효한 JSON(배열 `["a"]`, `null` 등)이면 `{"invalid_arguments": <원문 문자열>}` 객체로 감싸(`json.Marshal`) 보낸다. 이전에는 비JSON 원문을 JSON 문자열 값 하나로 감쌌는데 그 값도 객체가 아니라서, 인자는 객체여야 한다는 기준으로 바뀌었다. 호출 자체와 `call_id` 짝은 지키고 원문은 `invalid_arguments` 값 안에 남기며 복구나 교정은 하지 않는다. 설계 파일 `docs/design/completions-object-arguments.md`는 저장소에서 읽지 못해 이 기준의 서버 쪽 근거는 확인하지 못했다.
- **검증 위치.** `core/codex/contract_completions_protocol_test.go`의 `checkCompletionsRequestBody`가 객체 인자(`{"path":"a"}`)는 그대로, 끊긴 인자(`{"path":`)는 `{"invalid_arguments":"{\"path\":"}`로, 객체가 아닌 유효 JSON(`["a"]`, `call-c`)은 `{"invalid_arguments":"[\"a\"]"}`로 나가는 전체 본문을 기대값과 비교한다. 이 위키 작업에서 테스트를 실행하지는 않았고, 실제 Hive 서버가 감싼 객체 인자를 어떻게 받아들이는지는 확인하지 못했다.

## 계정 추가 화면

설정의 `계정 추가` dialog는 snapshot의 공급자 목록으로 공급자마다 `구독`·`API` 버튼 한 줄을 그리고, API는 같은 dialog의 키 단계(뒤로·보기 버튼·필드 오류)로 이어진다. 구독 로그인과 서버의 키 확인·저장 계약은 그대로다 ([[console-account-add]]).

## 거부된 구독 계정 다시 로그인

`account-relogin` Goal의 결과다(설계 문서는 저장소에 없고 규칙 정본은 `docs/core/DESIGN.md` §8의 자격 판 `rejected` 항목과 구독 계정 재로그인 항목이다). 자격이 거절돼 `rejected`가 된 구독(OAuth) 계정을 연결을 끊고 다시 추가하는 대신, 그 계정 행에서 같은 key로 다시 로그인한다. 순서·번호·크레딧 설정은 그대로이고 자격 파일 하나만 바뀐다. 화면 쪽 흐름은 [[console-account-add]]의 "거부 계정 다시 로그인" 절에 있다.

- **요청.** `POST /provider/connect`의 본문에 선택 필드 `account`(계정 key, 예: `codex-3`)를 더하면 재로그인이고, 없으면 추가다 (`providerConnect`, `cmd/theora/console_provider.go`). `account`가 있으면 잠금 전에 `subscriptionAccountPath`가 그 key의 자격 파일이 있고 같은 provider의 구독 자격인지 본다. 없는 key·다른 provider의 key·API 키 계정·`../codex` 같은 경로는 400이다 (`checkReloginHTTPSequence`). 서버는 로그인 하나만 허용(`c.login`)하고 시작마다 `loginSeq`를 올려 응답 행에 `seq`를 싣는다. CLI 쪽 `authenticate`/`loginAccount`가 같은 `account` 인자를 받는다 (`cmd/theora/run.go`, `account_login.go`).
- **교체는 refresh와 같은 파일 잠금 안에서.** `loginAccount`는 로그인 결과를 임시 파일에 받고, `account`가 있으면 `acceptLoggedInAccount`가 `replaceLoggedInAccount`로 보낸다. 이 함수는 `<자격 파일>.lock`을 `codex.LockFile`로 잡은 뒤(refresh·`SetUserAgent`가 쓰는 같은 잠금) 대상이 아직 구독 자격인지 다시 확인하고, 같은 key를 뺀 다른 계정과 같은 신원이면 `account_already_registered: <이름>`으로 거부하며(`duplicateAccount`, `sameAccountIdentity`), 아니면 `fileio.Rename`으로 원자 교체한다. API 키 결과는 재로그인에 쓸 수 없다. `accounts.json`·`.used` 표식·`credits.json`·다른 계정 파일은 건드리지 않는다. 추가 경로의 번호 선점(`claimAccountNumber`)은 재로그인에 쓰이지 않는다 (`checkAccountRelogin`).
- **진행 중인 refresh와 겹쳐도 새 로그인이 이긴다.** `Auth.refresh`는 토큰 교환 전과 저장 전에 `adoptFileRefresh`로 파일의 현재 판을 보고, 보낸 판과 다르면 자기 결과를 쓰지 않고 파일을 채택한다. `SetUserAgent`도 잠금 안에서 파일을 다시 읽어 최신 판에만 UA를 쓴다 (`core/codex/auth.go`, `cli_version.go`). `checkReloginRefreshLock`은 refresh가 교환 중일 때 재로그인이 잠금을 기다려 공개하고, 잠금 대기 중 취소하면 `context.Canceled`로 끝나며, 뒤늦은 UA 쓰기가 새 자격을 덮지 않는 것을 검사한다.
- **`rejected`는 자격 판에 묶인다.** `Auth.Revision()`은 API 키·access token·refresh token의 SHA-256이고 공개 프로필·UA 변경에는 변하지 않는다 (`core/codex/auth.go`, `client.go`의 `authValues.revision`). `authRejection`이 거절 오류에 보낸 자격의 판을 `ErrProviderRejected.AuthRevision`으로 붙이고, `accountOutcome`이 이를 `accountState.AuthRevision`(`accounts.state`의 `auth_revision`)에 옮긴다 (`cmd/theora/account_switch.go`, `account_state.go`). 계정 선택(`selectAccount`)은 `replacedRejections`로 현재 파일의 판이 기록과 다른 `rejected`를 풀고(기록하는 선택이면 상태 파일에서 지우고 `login` 신호를 보냄) 그 계정을 다시 후보로 삼는다. 반대로 이전 판이 낸 늦은 거부는 `recordAccountOutcome`이 현재 판과 다르면 저장하지 않아 새 판을 막지 않는다. 기록하지 않는 판정 경로는 `judgeFileRevision`으로 같은 비교만 한다. 그래서 재로그인 뒤 엔진이 자식을 다시 띄우지 않아도 다음 요청이 새 자격으로 간다. `refresh token`만 바뀐 교체도 새 판이다 (`checkRejectionRevision`의 `refreshOnly` 사례). 자격이 바뀌었는데도 거부가 이어지면 새 판의 거부가 다시 기록된다.
- **토큰 교환 거부의 원인 식별자.** `exchangeTokens`는 거부 응답에서 OAuth `error`가 64자 이하의 소문자·밑줄일 때만 `token exchange rejected (invalid_grant); run theora login`처럼 괄호로 붙인다(`oauthErrorCode`). `error_description`과 토큰은 남기지 않고, 대문자·하이픈·너무 긴 값·없는 값은 식별자 없이 같은 문장이 된다 (`checkResponseAuthRevision`). 이 문장이 콘솔 `rejected` 행의 사유가 된다.
- **하지 않은 것.** API 키 계정은 재로그인 대상이 아니며(키 교체는 연결 해제 후 추가), `rejected`를 시간으로 풀지 않는다. 포털 세션 재로그인(`provider-portal`)은 별개 경로다. 이 위키 작업에서 테스트를 실행하지 않았고 실제 OAuth 거부 계정을 재로그인한 운영 관찰은 확인하지 못했다.

## 계정 순서와 모델 사슬

- 계정 순서는 홈 `accounts.json`의 provider별 key 배열이다. 역할 설정은 모델 **목록**이며 요청마다 첫 항목부터, 각 항목 안에서는 계정 순서로 쓸 수 있는 대상을 찾는다 (`fileProvider`, `cmd/theora/account_switch.go`). 앞 항목을 막던 조건이 풀리면 다음 요청은 다시 앞에서 시작한다.
- 소진 실패 뒤 재시도로 새 일반 attempt를 열 때는 마지막 본 응답의 송신 대상 다음으로 사슬을 회전해 고정한다. 비교 arm은 회전하지 않는다. 상세 기준과 새 대화 경계는 [[fresh-attempt]]에 있다.
- 선택한 대상의 모델 창이 요청의 `NeedsWindow`보다 작으면 `codex.ErrWindowTooSmall`을 돌려주고 다음 대상으로 넘어가지 않는다. 사슬 순서가 우선순위이기 때문이다.
- 구독 크레딧 사용은 `credits.json`, 사용량 관측은 홈 DB의 `quotas` 표다 ([[storage-sqlite]]). 조회 실패는 마지막 성공 값을 유지하고 오류·시각만 남긴다.

## 거부의 두 종류

`account-reject-scope` Goal의 결과다(설계 문서는 저장소에 없고 규칙 정본은 `docs/core/DESIGN.md` §8의 코드·조건 표다). 계정 `rejected`와 인증 대기는 **자격 거절**에만 쓰고, 그 밖의 거부는 **요청 거부**로 따로 둔다. 요청 하나가 잘못됐다는 이유로 계정 전체를 `rejected`로 굳히면 자격은 멀쩡한데 자식이 끝날 때까지 그 계정이 막히고 인증 대기를 만들기 때문이다.

| 종류 | 타입 | 만들어지는 곳 | 계정 상태 | 최종 실패 |
| --- | --- | --- | --- | --- |
| 자격 거절 | `codex.ErrProviderRejected` | 훅이 분류하지 않은 401(API 키는 즉시, OAuth는 refresh 뒤)·403, 로그인 없음·자격 파일 읽기·refresh 실패, `usage_not_included`(`providerCodeError`) | `rejected`, 거부를 낸 자격 판(`AuthRevision`)이 파일에 남아 있는 동안 유지, 자격 파일이 바뀌면 풀림 | `provider_rejected`, 전역 인증 대기 |
| 요청 거부 | `codex.ErrRequestRejected` | 훅이 분류하지 않은 나머지 4xx(`Client.rejection`의 마지막 줄), 표에 없는 stream `failed`(코드 없음 포함, `FailedResponseError`) | 저장하지 않음 | `internal_error` |

- `Client.rejection`(`core/codex/client.go`)의 판정 순서는 provider `Reject` 훅 → 400 "model is not supported"(`ErrModelUnsupported`) → 401·403(`ErrProviderRejected`) → 나머지(`ErrRequestRejected`)다.
- `agent.providerFailure`(`core/agent/loop.go`)는 `ErrProviderRejected`만 `provider_rejected`로 옮기고 `ErrRequestRejected`는 기본값 `internal_error`로 둔다. 반복 `incomplete` 응답과 모르는 status(`responseStatus`)도 `provider_rejected`가 아니라 `internal_error`다.
- 계정 쪽은 `accountOutcome`(`cmd/theora/account_switch.go`)이 `ErrRequestRejected`를 상태 `request`로 분류한다. `accountResult`는 이 상태를 홈 계정 상태 파일에 쓰지 않고, 그 요청의 `attempted`에 `계정\x00모델`만 넣어 같은 (계정, 모델)을 빼고 다음 계정·항목으로 넘긴다. 전환 로그의 reason은 `request`다. 모든 대상이 거부하면 마지막 오류의 원문이 run 결과에 남고, 다른 run·다음 요청·admission에는 흔적이 없다. 판정 호출 쪽도 같아서 `cmd/theora/judge_contract_test.go`의 `caseJudgeAvailability` `request` 행은 400 거부 뒤 계정 상태가 비어 있고 판정기가 계속 쓸 수 있다고 본다.
- `observedProvider`(`core/engine/provider.go`)와 `observeChatWait`(`core/engine/chat_wait.go`)의 `errors.As(…, *codex.ErrProviderRejected)`가 인증 대기 진입점이다. 요청 거부는 여기에 걸리지 않으므로 설계 대화의 해당 턴도 대기하지 않고 `internal_error`로 끝난다 ([[chat-standby]]).
- 모델 목록·한도·키 확인·포털 조회가 내는 오류 타입(`core/codex/query.go`·`portal.go`의 `ErrProviderRejected` 등)과 Claude stream의 `overloaded_error`·`api_error` 장애 분류는 이 모델 요청 규칙과 별개라 바꾸지 않았다.
- 읽은 범위의 한계: 테스트는 실행하지 않았다. 훅 밖 4xx 중 실제로 자격 때문인 것이 있는지(예: 어떤 provider의 자격 오류가 401·403이 아닌 status로 오는 경우)는 알지 못한다. 그런 응답은 요청 거부로 읽혀 인증 대기를 만들지 않는다.

## 실패와 대기

`fileProvider`가 전환할 대상을 다 살핀 뒤 엔진의 `observedProvider`가 결과를 본다 (`core/engine/provider.go`).

- completed는 backoff를 지운다.
- 과부하·서버 장애·모델 미지원·크레딧/사용량 소진은 unavailable 계열로 전역 admission backoff를 늘린다 (`limits.provider_backoff_initial`/`_max`, 기본 1분~30분).
- 자격 거절(`ErrProviderRejected`)만 전역 인증 대기다. `observedProvider`는 원인이 이 타입일 때만 `observeAuth`를 부른다. 같은 거절을 반복하는 attempt를 열지 않기 위해서다. 로그인·로그아웃은 설정 판본 변경으로 다음 admission에 반영된다 ([[engine-process]]).
- 요청 거부(`ErrRequestRejected`)는 인증 대기도 backoff도 만들지 않는다. 응답 원인이 자격이 아니라 요청이므로 자격 파일을 고쳐도 달라지지 않는다. 최종 실패는 `internal_error`다. 분류 기준은 위 "거부의 두 종류"에 있다.
- 실제 context 초과는 `context_overflow`이지 인증 대기가 아니다 (`core/graph/model.go`, [[task-lifecycle]]).
- Refresh와 채팅 모델 판정은 `observedProvider` 밖에서 실행되어 본 작업의 backoff·인증 대기 상태를 바꾸지 않는다 ([[judge-service]]).
- 위 전역 backoff·인증 대기는 Task admission(`canStart`)의 정책이다. 설계 대화(채팅) 시작은 이를 보지 않고 입력의 모델 snapshot으로 시작하며, 채팅 자신의 실패는 대화별 `chatWait`(unavailable은 그 대화의 지수 backoff, 자격 거절은 요청 모델의 자격 변경. 요청 거부·반복 불완전 응답은 대기 없이 그 턴이 `internal_error`로 끝난다)로 같은 턴의 재시도를 미룬다 ([[chat-standby]]).

## 응답한 모델 기록 (served-model)

provider가 요청과 다른 모델로 응답할 수 있어(서버 쪽 재라우팅 등) decoder가 응답 본문의 모델명을 `codex.Response.Served`에 모은다. 확인한 위치는 `core/claude/decode.go`(`result.Served`)와 `core/codex`의 Responses/Completions 디코더이며, 각각 `ServedModels` 계약 테스트가 있다. 이름에 model이 든 응답 헤더 중 `OpenAI-Model`은 콘솔 로그가 요청 `Model`과 다를 때만 `served`에 싣는다. 콘솔은 `served`가 있으면 응답 모델 행에 `요청 모델 · 다른 값들`을 보인다 (`docs/core/design/18-console.md` §18.6). 대체를 일부러 일으킬 수 없어 어떤 신호로 알려지는지는 설계 시점에 알 수 없었고, 그래서 신호를 모두 남기는 방식이다 (`docs/design/served-model.md`). 이 기록은 표시용이며 실행 판단에 쓰지 않는다. 실제 대체가 관측됐는지는 이 위키가 확인하지 못했다.

## 사용량과 한도

콘솔 계정·사용현황은 홈 관측을 읽는다. 헤더 기반 `MergeQuota`와 조회 기반 `SaveQuota`가 있고 같은 응답 헤더마다 DB를 쓰지 않도록 값이 바뀔 때만 `observed_at`을 갱신한다 (`core/codex/quota.go`, `quota_headers.go`, `core/store/quotas.go`).
