# Coral Bricks API 키로 DeepSeek 모델을 쓴다 (coral-provider)

설정의 Provider 계정에서 Coral Bricks API 키를 넣으면 네 번째 provider `coral`의 계정 하나가 된다. 엔진은 그 계정으로 Coral의 Responses API(`https://inference.coralbricks.ai/v1/responses`)를 부르고 선불 크레딧이 쓰인다. 역할의 모델 사슬에 `coral` 모델을 넣으면 다른 provider와 같은 순서·건너뛰기 규칙을 따른다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-20).**
- "https://www.coralbricks.ai/ 여기 api를 theora에서 사용하게 할 수 있을까? 무료로 크레딧을 받았는데. mcp로 연결해도 좋고, 어댑터를 만들어도 좋고."
- 어댑터 방식으로 정한 뒤: "coral provider 추가를 DESIGN에 쓰고 Goal로 등록해줘. API 키는 내가 콘솔에서 넣을게."

**왜 MCP가 아니라 provider인가.** MCP는 agent에게 도구를 더한다. Coral은 모델 추론 endpoint이므로 역할이 고르는 모델 공급자 자리에 들어가야 크레딧이 implementer·reviewer 같은 run에 쓰인다.

**결과.** 운영자가 콘솔에 Coral API 키를 한 번 넣으면 `coral` 계정이 생기고, 사용 모델·역할 모델 고르기에 `coral` 묶음(`deepseek-v4.1-flash-fast` 등 Coral 목록)이 보인다. 그 모델을 쓰는 run은 Coral로 나가 크레딧에서 차감된다. 계정 행에 잔액이 보이고, 크레딧이 떨어지거나 모델이 내려가도 run이 인증 대기로 멈추지 않고 사슬의 다음 대상으로 간다.

**확인.** 착륙 뒤 운영자가 키를 넣고, 사용 모델에 `coral:deepseek-v4.1-flash-fast`를 켜고, 역할 하나(예: briefer 또는 implementer 사슬 끝)에 넣은 채 run 하나를 돌린다. run이 끝나고, 계정 정보 새로고침 뒤 잔액이 줄어 있다. `THEORA_LIVE=1` smoke가 있으면 coral로도 돌린다.

**관측 (main 1945f952).**
- provider 이름이 코드 곳곳에 문자열 목록으로 박혀 있다. Go: `cmd/theora/account_login.go:48` `loginProviderName`, `run.go:428`(자격 파일 목록)·`:487-491`(preset 선택), `child_signals.go:144`·`:195`, `console_accounts.go:103`, `console_settings.go:33`·`:147`·`:260`·`:313-318`(preset 선택 중복), `console_shown.go:38`, `main.go:155`, `core/config/context.go:63`, `core/config/models.go:35`. JS: `console/views.js:549`(`providerName`)·`:656`·`:667`·`:716`·`:720`, `console/console.js:1209`·`:1215`·`:2051`, `console/design.js:682`. CSS: `console.css:397` `.provider-xai`.
- xAI preset(`core/codex/options.go:27-37` `XAIOptions`)은 Responses 본문을 include 없이(`responsesBody(req, false)`, `core/codex/types.go:250-283`) 보내고 Codex 헤더가 없다. Coral에 그대로 맞는 모양이다.
- API 키 계정은 Claude 전용이다: `Auth.IsAPIKey`(`core/codex/auth.go:68-75`)·`validate`(`:101-113`)·`DisplayName`(`:61`)이 `provider == "claude"`를 본다. 키 계정 헤더는 `x-api-key`로 고정이다(`auth.go:175-188` `setHeaders`). 401은 `"claude API key rejected"`로 끝낸다(`client.go:106`, `query.go:47`).
- 비정상 응답 분류(`client.go:281-296` `rejection`)는 400만 본다. 404는 `ErrProviderRejected`(엔진이 인증 대기로 둔다, DESIGN §8.6)다.
- 429는 `Options.Limit` hook(`core/codex/limit.go:29`)이 계정 결과를 정한다. `ErrCreditExhausted`는 계정을 1시간 `exhausted`로 두고 다음 대상으로 간다(`cmd/theora/account_switch.go:242`, DESIGN §8.4). `ErrModelUnsupported`도 계정 전체를 1시간 건너뛴다(`:241`, DESIGN §8.4 "거부·모델 미지원·크레딧 소진은 계정 단위").
- 한도 조회 `Client.Quota`(`core/codex/quota.go:69-83`)는 provider별 해석을 고른다. 수동 조회는 키 계정을 모두 건너뛴다(`child_signals.go:161`).
- 모델 목록 `ListedModels`(`core/codex/catalog.go:85-111`)는 `data[].id`·`context_length`를 읽고, reasoning 단계는 `supported_reasoning_levels`·`capabilities`만 본다(`:113-150`).
- reasoning 출처는 Raw 모양으로 가른다(`cmd/theora/account_state.go:168-191`): thinking → claude, `rs_`+UUID → xai, 나머지 reasoning → codex. 대상 provider의 것만 보낸다(`:194-203`, DESIGN §8.4).
- 콘솔 키 입력(`cmd/theora/console_provider.go:88-139` `providerKey`)은 claude만 받고 `x-api-key`로 Anthropic 모델 목록을 확인한다. 계정 추가 대화상자(`views.js:715-718`)는 `Claude API 키` 버튼과 workspace 입력을 둔다. 저장 요청은 `console.js`의 `provider-key` 동작이 `provider:'claude'`로 고정해 보낸다.
- 사용량 칸(`views.js:556-557` `quotaCells`)은 키 계정에 `API 크레딧`만 쓴다. 상세 칸(`accountDetail`, `:711-714`)은 `credits`가 있으면 `크레딧 <값>`을 쓴다.

**Coral 문서 (`https://www.coralbricks.ai/llms-full.txt`, 2026-10-20 확인).**
- base URL `https://inference.coralbricks.ai/v1`, 인증 `Authorization: Bearer <키>`. 키는 `cb_…`(옛 `ak_…`).
- `POST /v1/responses`는 OpenAI Responses 모양이며 `stream:true` SSE, `tools`/`tool_choice`, `prompt_cache_key`를 받고 나머지 OpenAI 필드는 그대로 넘긴다. 전체 대화를 `input`으로 보내는 무상태 사용이 가능하다.
- `GET /v1/models`: `data[]`에 `id`, `context_length`(지금 1,048,576), `reasoning.supported_efforts`(DeepSeek V4.1 Flash: `low`,`high`,`max`), `reasoning.disable`(`{"reasoning_effort":"none"}`이면 `none`으로 끌 수 있음). Responses의 `reasoning.effort`에 `minimal`→`low`, `medium`→`high`, `xhigh`→`max`로 읽고 그 밖의 값은 400 `unsupported_value`.
- `GET /v1/quota`: `{"object":"credits","currency":"USD","balance":34.14,"balance_cents":3420,"pending_charge_cents":6}`. 잔액 0에서도 응답한다.
- 오류는 `{"error":{"message","type","code"}}`. 잔액 부족은 요청 전에 429 `insufficient_credits`. 401 `missing_api_key`/`invalid_api_key`. 404 `model_not_accepted`(계정에 없는 id)·`model_retired`(내려간 모델, 메시지에 대체 id). 429 `rate_limit_exceeded`, 429 `concurrency_limit`(`Retry-After` 2초). 502·503 재시도 가능. 스트리밍 요청의 문맥 초과는 200 뒤 `error`·`response.failed` 사건의 `context_length_exceeded`다.
- 공개 모델은 지금 `deepseek-v4.1-flash-fast` 하나다(입력 $0.25, 캐시 읽기 $0.005, 출력 $1.20 / 1M). GLM 계열은 2026-10에 내려갔다.

## 1. 부족한 것

1. 자격 파일이 coral provider와 Bearer로 보내는 API 키를 모른다.
2. coral preset(URL·본문·모델 목록·잔액 조회)이 없다.
3. Coral의 잔액 부족 429와 모델 404가 계정 건너뛰기로 이어지지 않는다(재시도 뒤 backoff, 또는 인증 대기).
4. 모델 목록의 `reasoning.supported_efforts`를 읽지 못해 강도가 `지원 미확인`이다.
5. Coral reasoning 항목의 모양을 모르므로 지금 규칙이면 codex 것으로 분류돼 사슬이 codex로 넘어갈 때 그대로 보내진다.
6. 엔진의 계정 목록·preset 선택, 설정 검증, 콘솔의 계정·모델·키 입력이 세 provider 문자열만 안다. 같은 목록이 Go 11곳·JS 9곳에 반복된다.

1~5는 provider 클라이언트(`core`), 6은 엔진 연결과 콘솔(`cmd/theora`, `core/config`)이다. 두 Task로 나누고 뒤 Task가 앞 Task에 기댄다. 앞 Task만 착륙한 상태에서는 coral을 고를 길이 없어 엔진 동작이 그대로다.

## 2. Task

### coral-client — Coral Responses preset과 Bearer API 키 자격을 더한다

읽을 것: 본 설계 §0~1, DESIGN §8.1의 자격 파일·Claude API 키 문단, §8.2(요청·응답과 짧은 재시도), §8.3(모델 카탈로그), §8.4의 reasoning 문단, §8.5의 Quota 표·조회 시점(`docs/core/design/08-providers.md`).

생산 변경 예상 약 80~110줄. 전체 검사는 gate가 한다.

동작:
- **자격 파일.** `provider: coral`은 `api_key`가 있어야 유효하고(OAuth 필드 없이), `access_token`과 함께 있으면 `ErrAuthFileInvalid`다. `IsAPIKey`는 provider와 관계없이 `api_key`가 있으면 참이다(유효한 키 파일은 claude·coral뿐). `DisplayName`의 `API 키 …<끝 4자>`도 두 provider에 쓴다. `workspace_id`는 claude에만 유효하다.
- **헤더.** coral 키 계정은 `Authorization: Bearer <api_key>`를 보내고 `x-api-key`·`anthropic-workspace-id`·빈 `User-Agent` 지정을 하지 않는다. claude 키 계정 헤더는 그대로다. 키 계정 401 본문은 `"<provider> API key rejected"`다.
- **preset.** `CoralOptions()`: URL `https://inference.coralbricks.ai/v1/responses`, ModelsURL `…/v1/models`, QuotaURL `…/v1/quota`, 본문은 xAI와 같은 `responsesBody(req, false)`, 추가 헤더 없음, 헤더 한도 해석 없음.
- **reasoning 버리기.** coral preset의 Decode는 `decodeProgress` 결과의 `Response.Items`에서 `Kind == "reasoning"` 항목을 뺀다. stream observer로 가는 preview는 그대로다. 그래서 Coral reasoning은 대화 기록에 남지 않고 어느 provider에도 다시 보내지 않는다(§3 참고). `account_state.go`의 출처 규칙은 바꾸지 않는다: coral 요청에는 다른 provider의 reasoning이 지금 규칙대로 빠진다.
- **잔액 부족.** coral `Limit` hook: 429 본문 `error.code`가 `insufficient_credits`이면 `ErrCreditExhausted`(재시도 없음). 다른 429(`rate_limit_exceeded`·`concurrency_limit`)는 지금처럼 `Retry-After` 재시도다.
- **모델 내려감.** coral 404 본문 `error.code`가 `model_not_accepted` 또는 `model_retired`이면 `ErrModelUnsupported{Status:404}`다. 그 밖의 404는 지금처럼 거부다.
- **잔액 조회.** `Quota`의 coral 해석: `balance`(숫자, `currency` USD)를 `Credits` `"$<소수 둘째 자리>"`로, `balance > 0`이면 CreditState `usable`, 아니면 `none`. 창은 없다. `balance`가 없거나 숫자가 아니면 `ErrQuotaFormat`.
- **모델 목록.** `catalogEntry`가 `reasoning.supported_efforts`를 읽는다: `supported_reasoning_levels`·`capabilities`가 모두 없을 때 이 배열을 단계로 쓰고, `reasoning.disable`이 null이 아니면 `none`을 더한다. 배열이 없거나 형식이 틀리면 미확인(nil)이다. 다른 provider 해석은 그대로다.
- DESIGN §8.1(provider 문단과 키 자격 문단), §8.2(Responses 문단: Coral URL·본문, 429 hook, 404 분류), §8.3(Coral 목록과 `reasoning.supported_efforts`), §8.4(reasoning 문단: Coral reasoning은 기록에 남기지 않음), §8.5(Quota 표에 Coral 행, 조회 시점: Claude 키만 건너뜀), §13.4(Coral 연결 대상 행)를 현재 동작으로 고친다.

변경 허용 경로:
- `core/codex/auth.go`
- `core/codex/client.go`
- `core/codex/query.go`
- `core/codex/options.go`
- `core/codex/quota.go`
- `core/codex/catalog.go`
- `core/codex/contract_authentication_test.go`
- `core/codex/contract_responses_protocol_test.go`
- `core/codex/contract_provider_quota_test.go`
- `core/codex/contract_provider_retry_test.go`
- `core/codex/contract_model_catalog_test.go`
- `core/codex/contract_secret_redaction_test.go`
- `core/codex/provider_fixture_test.go`
- `docs/core/design/08-providers.md`
- `docs/core/design/13-security.md`

touches: `core/codex/auth.go`, `core/codex/client.go`, `core/codex/query.go`, `core/codex/options.go`, `core/codex/quota.go`, `core/codex/catalog.go`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`. deps: 없음.

테스트 (TESTS.md의 기존 계약 테스트에 표 줄로 더한다. 새 최상위 테스트를 만들지 않는다):
- `TestAuthentication`: coral 키 파일 유효, coral에 `api_key` 없음·`api_key`+`access_token`·coral `workspace_id` 거부, 표시 이름 끝 4자.
- `TestResponsesProtocol`(httptest): coral 요청이 `/v1/responses`에 `Authorization: Bearer <키>`로 가고 `x-api-key`·Codex 헤더·`include`가 없다. 도구가 없으면 `tool_choice`가 없다. 응답의 reasoning 항목이 `Response.Items`에 없고 메시지·함수 호출은 그대로다.
- `TestProviderQuota`: coral 429 `insufficient_credits` → 요청 한 번 뒤 `ErrCreditExhausted`, 429 `concurrency_limit`은 재시도. `/v1/quota` 잔액 34.14 → `Credits "$34.14"`·`usable`, 0 → `none`, `balance` 없음 → `ErrQuotaFormat`.
- `TestProviderRetry`: coral 404 `model_retired`·`model_not_accepted` → 재시도 없이 `ErrModelUnsupported`, 다른 404 → `ErrProviderRejected`. coral 키 401 → 갱신 없이 `ErrProviderRejected{401}`.
- `TestModelCatalog`: Coral 목록 행 → 창 1,048,576, 단계 `none, low, high, max`. `reasoning` 없는 행 → 미확인.
- `TestSecretRedaction`: coral 키 값이 오류 본문·로그에 남지 않는다.
- 이 Task만 착륙한 상태에서 기존 codex·claude·xai 표 줄이 그대로 통과한다.

brief — 왜: Coral 크레딧을 쓰려면 Responses 클라이언트가 Coral endpoint와 Bearer API 키를 알아야 한다. 무엇을: coral 자격·헤더·preset, 잔액 부족·모델 내려감 분류, 잔액 조회, reasoning 단계 읽기, Coral reasoning을 기록에서 빼기. 어떻게: xAI preset과 Claude 키 계정의 기존 경로를 넓히고 httptest 표 줄로 확인한다.

### coral-account — 엔진과 콘솔이 coral 계정을 쓰고 provider 목록을 한 곳에 둔다

읽을 것: 본 설계 §0~2, DESIGN §8.4(계정 순서와 모델 사슬), §8.5(조회 시점), §11의 역할 provider 문장(`docs/core/design/11-config.md`), §18.9의 계정 문단과 §18.10(`docs/core/design/18-console.md`).

생산 변경 예상 약 100~150줄(목록 통합으로 지우는 줄 포함). 전체 검사는 gate가 한다.

동작:
- **provider 목록 한 곳.** Go는 `cmd/theora`에 `accountProviders = []string{"codex", "claude", "xai", "coral"}` 하나를 두고 §0 관측의 `cmd/theora` 목록·`loginProviderName`이 그것을 쓴다. preset 선택(`run.go` `loadClient`, `console_settings.go` `consoleModels`)은 함수 하나(`providerOptions(name, auth)`)로 합치고 coral은 `codex.CoralOptions()`다. JS는 `views.js`에 `providers` 배열 하나를 export하고 §0 관측의 JS 목록이 그것을 쓴다. `providerName`에 `coral: 'Coral'`.
- **설정 검증.** `core/config`의 역할 provider와 `models.shown` provider에 `coral`을 허용한다. 오류 문구는 네 이름을 적는다. CLI `--provider`(login·logout, `main.go:155`)는 그대로 세 provider다: coral은 콘솔 키로만 연결하고 계정 행의 `키 삭제`로 지운다.
- **OAuth 로그인 거부.** 콘솔 `/provider/connect`(`console_provider.go:42`)는 coral에 400 `Coral은 API 키로 연결한다`.
- **키 넣기.** `/provider/key`는 `provider`가 `claude` 또는 `coral`이다. coral 키는 claude와 같은 20–512 rune·공백 없음 검사를 하고, `workspace_id`가 오면 400이다. 확인은 `GET https://inference.coralbricks.ai/v1/models`를 `Authorization: Bearer`로 10초·리다이렉트 없이 보낸다(테스트를 위해 claude처럼 URL을 `consoleControl` 필드로 둔다). 200이면 `{"provider":"coral","api_key":…}`를 `addAccount`로 저장한다. 200이 아니면 기존 `claudeKeyRejection`(`console_key_error.go`)으로 상태·문구를 고른다(401·403 → 400, 그 밖 → 502. workspace 분기는 Coral 본문에 걸리지 않는다). 중복은 지금 키 쌍 비교 그대로다. 키 값은 응답·로그에 나오지 않는다.
- **조회 대상 규칙 하나.** 한도 조회 대상은 "연결된 계정 중 claude 키 계정이 아닌 것"이다. 엔진의 수동 조회(`child_signals.go` `queryAccount`)와 콘솔의 조회 완료 판정(`console.js` `quotaPending` 해제 조건, `:1948`)이 같은 규칙을 쓴다: coral 키 계정은 `/v1/quota`를 조회해 저장하고, coral 키만 연결돼 있어도 그 응답(관측 또는 오류)이 올 때까지 조회 중 상태를 유지한다. `quota()`의 provider 검사도 `accountProviders`를 쓴다.
- **화면.** 계정 추가 대화상자에 `Coral API 키` 버튼. 키 폼은 고른 provider를 기억해 저장 요청에 싣고, coral이면 workspace 입력과 안내 문장을 숨긴다. coral 묶음은 계정 표·사용 모델·역할 모델 메뉴·설계 모델 목록에 다른 provider 뒤에 보인다. **키 계정 표시 규칙 하나.** 설정 계정 표(`quotaCells`)와 사용현황 패널(`quotaDetails`)은 키 계정에 대한 조기 반환을 없애고 구독 계정과 같은 틀(이름·상태 배지·관측 시각·조회 오류와 오래된 값 표시)을 쓴다. 키 계정은 창 목록 자리에만 `credits`가 있으면 `잔액 <값>`, 없으면 `API 크레딧`을 두며 이 text는 함수 하나가 만든다. 관측 시각·조회 오류 줄은 위 조회 대상 계정에만 그리므로 claude 키 계정의 모습은 지금과 같고, coral 키 계정은 조회가 실패하면 마지막 잔액과 함께 오류·관측 시각이 보인다(DESIGN §18.10). `.provider-coral` 점 색은 기존 색 토큰 하나를 쓴다.
- DESIGN §1.1(provider 목록 문장), §8.4(계정 추가: Coral은 콘솔 키로만), §11(provider 허용 목록), §18.9(계정 추가 폼의 Coral 키, 확인 endpoint, workspace 없음), §18.10(키 계정의 조회 대상·잔액 표시. Coral `Credits`는 `$`가 붙은 달러 금액 문자열이라 크레딧 개수의 소수점 버림·천 단위 변환을 하지 않고 그대로 보인다)을 현재 동작으로 고친다.

변경 허용 경로:
- `cmd/theora/account_login.go`
- `cmd/theora/run.go`
- `cmd/theora/child_signals.go`
- `cmd/theora/console_accounts.go`
- `cmd/theora/console_provider.go`
- `cmd/theora/console_settings.go`
- `cmd/theora/console_shown.go`
- `cmd/theora/console_write.go`
- `cmd/theora/console/views.js`
- `cmd/theora/console/console.js`
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.css`
- `core/config/context.go`
- `core/config/models.go`
- `core/config/role_contract_test.go`
- `core/config/models_test.go`
- `cmd/theora/contracts_test.go`
- `cmd/theora/account_login_contract_test.go`
- `cmd/theora/account_switch_contract_test.go`
- `cmd/theora/account_quota_contract_test.go`
- `cmd/theora/console_account_contract_test.go`
- `cmd/theora/console_usage_panel_contract_test.go`
- `cmd/theora/console_model_capabilities_contract_test.go`
- `cmd/theora/console_model_items_contract_test.go`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_usage_panel_test.mjs`
- `docs/core/design/01-scope.md`
- `docs/core/design/08-providers.md`
- `docs/core/design/11-config.md`
- `docs/core/design/18-console.md`

touches: `docs/core/design/08-providers.md`, `cmd/theora/account_login.go`, `cmd/theora/run.go`, `cmd/theora/child_signals.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_shown.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `core/config/context.go`, `core/config/models.go`, `docs/core/design/01-scope.md`, `docs/core/design/11-config.md`, `docs/core/design/18-console.md`. deps: `coral-client`.

테스트 (TESTS.md의 기존 계약 테스트에 표 줄 또는 `contracts_test.go`의 `t.Run` 사례로 더한다. 새 최상위 테스트를 만들지 않는다):
- `TestRoleConfiguration`(`role_contract_test.go`)·`TestShownModelCapabilities`(`models_test.go`): `coral` provider 역할과 `coral:<id>` 보일 모델을 받고, `openai`는 여전히 거부.
- `TestLoginAccounts`(`account_login_contract_test.go`, httptest로 Coral 모델 목록 대체): coral 키 200 → `coral-auth.json`(0600, `provider: coral`)·순서 끝·응답에 키 없음, 401 → 400, 500 → 502, workspace 동반 400, 같은 키 두 번째 새 파일 없음. `/provider/connect`의 coral 400.
- `TestAccountSelection`(`account_switch_contract_test.go`): coral 모델이 첫 대상인 사슬에서 `ErrCreditExhausted`·`ErrModelUnsupported` 각각 → 같은 요청이 다음 사용 가능한 계정·대상으로 가고 그 coral 계정은 1시간 건너뜀(같은 계정의 다른 coral 모델도). 어느 쪽도 인증 대기가 아니다.
- `TestQuotaRefresh`(`account_quota_contract_test.go`): 수동 조회가 coral 키 계정의 `/v1/quota`를 부르고 claude 키 계정은 부르지 않는다.
- `TestConsoleAccounts`(`console_account_contract_test.go`, `console_account_table_test.mjs`): coral 묶음과 키 계정 행(`API 키` chip, `키 삭제`), 대화상자의 `Coral API 키` 버튼, coral 폼에서 workspace 입력 숨김과 저장 요청의 `provider: 'coral'`.
- `TestConsoleQuota`(`console_usage_panel_contract_test.go`, `console_usage_panel_test.mjs`): 잔액이 저장된 키 계정은 계정 표와 사용현황 패널 모두 `잔액 $34.14`, 잔액 없는 키 계정은 `API 크레딧`. coral 키 계정만 연결된 상태에서 새로고침하면 coral 관측이 오기 전까지 조회 중이 유지되고(다시 열어도 추가 요청 없음) 관측이 오면 끝난다. claude 키 계정만 있으면 지금처럼 바로 끝난다. coral 잔액 조회 성공 뒤 다음 조회가 실패하면 두 화면 모두 마지막 잔액과 조회 오류·관측 시각을 함께 보인다.
- `TestConsoleModels`(`console_model_capabilities_contract_test.go`, `console_model_items_contract_test.go`): `/api/settings`·`/api/settings/models`의 provider 키가 `codex`·`claude`·`xai`·`coral` 넷이다. 세 키를 정확히 단언하던 기대값(`:34`·`:114`)과 응답 struct·모든 status OK 검사(`:140`)를 네 provider에 맞춘다.
- 기존 세 provider 사례가 그대로 통과한다.

brief — 왜: coral 클라이언트가 있어도 엔진의 계정 목록·설정 검증·콘솔이 세 provider만 알아 coral을 고르거나 키를 넣을 수 없다. 무엇을: provider 목록을 Go·JS 각 한 곳으로 모으고 coral을 더하며, 콘솔 Coral 키 입력·잔액 표시와 설정 허용을 한다. 어떻게: 반복된 문자열 목록과 preset 분기를 하나로 바꾸고 기존 Claude 키 입력 경로를 provider 인자로 넓힌다.

## 3. 이 Goal 밖

- Coral의 `/v1/messages`(Anthropic Messages)로 보내는 것. Responses 하나로 충분하고 claude preset의 OAuth·캐시 지점 규칙과 섞이지 않는다.
- Coral 서버 상태 이어 쓰기(`previous_response_id`, background 모드, `X-Coral-Session`). Theora는 다른 provider처럼 전체 대화를 보낸다.
- Coral reasoning을 다음 요청에 되돌려 주는 것. 응답 reasoning 항목의 id·필드 모양을 실제 응답 없이 정할 수 없고, 다른 provider로 잘못 보내면 그 요청이 거부된다. 실제 응답을 본 뒤 출처 규칙(§8.4)에 Coral 모양을 더하는 후속 Goal로 다룬다.
- 돈 단위 비용 집계. 사용량은 지금처럼 토큰으로 센다. 응답의 `usage.cost`는 읽지 않는다.
- 잔액 자동 조회. 다른 provider처럼 수동 새로고침과 거절 뒤 조회만 한다.
- 모델 이름 표(`ResolveContextTokens`)에 DeepSeek 창을 더하는 것. Coral 목록의 `context_length`로 충분하다.

## 4. 착륙 뒤 (운영자)

1. 엔진·UI 재시작 뒤 설정 → Provider 계정 → `계정 추가` → `Coral API 키`에 키를 넣는다 (키는 운영자가 직접 넣는다).
2. 사용 모델에서 `coral:deepseek-v4.1-flash-fast`를 켜고 역할 하나에 넣는다.
3. run 하나가 끝나는지, `계정 정보 새로고침` 뒤 잔액이 줄었는지 본다.
4. 첫 요청이 400으로 거부되면(예: `reasoning.summary`·`text.format` 필드 거부) 본문을 §0에 기록하고 본문 구성을 고치는 후속 Goal을 등록한다.
