# Claude API 키 계정으로 조직 크레딧을 쓴다 (claude-api-key)

설정의 Provider 계정에서 Claude Console API 키를 넣으면 그 키가 claude provider의 계정 하나가 된다. 엔진은 그 계정으로 Messages API를 부르고 조직 API 크레딧이 쓰인다. 크레딧이 떨어지면 그 계정을 1시간 건너뛰고 목록의 다음 계정·대상으로 간다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).**
- "클로드 조직연결 api 크레딧이 있는데, 이걸 theora에서 사용할수 있게 하고싶어."
- 어느 크레딧인지 묻자 Console 결제 화면(`platform.claude.com/settings/billing`)을 보였다: 크레딧 잔액 US$0.00, 프로모션 크레딧 US$100.00, 적용 대상 "Agent SDK · API · 배치 API · 플레이그라운드 · 관리형 에이전트", 만료 2026-11-08, 부여 2026-10-16, 자동 충전 꺼짐("잔액이 모두 소진되면 API 요청이 중단됩니다").

**결과.** 운영자가 콘솔에 API 키를 한 번 넣으면, 그 계정 순서가 오는 claude 요청이 키로 나가 프로모션 크레딧에서 차감된다. 구독 계정과 같은 목록에 있어 순서·건너뛰기 규칙(§17.14·§17.15·§17.39)을 그대로 따른다. 크레딧이 떨어져도 run이 인증 대기로 멈추지 않는다.

**확인.** 착륙 뒤 운영자가 키를 넣고 키 계정을 claude 목록 맨 앞에 둔 채 claude 모델을 쓰는 run 하나를 돌린다. run이 끝나고, Console 사용량(`platform.claude.com/usage`)에 그 요청이 보이고, 프로모션 잔액이 줄어든다.

**관측 (main 46080ffc).**
- claude 계정은 구독 OAuth뿐이다. `LoadAuth`는 `refresh_token`·`expires_at`·(claude) `user_agent`가 없으면 거부한다 (`core/codex/auth.go:75-79`).
- 요청 헤더는 `Authorization: Bearer <access_token>`으로 고정이다: 모델 요청 `core/codex/client.go:241`, 모델 목록·사용량 조회 `core/codex/query.go:70`. claude 헤더는 `anthropic-beta: oauth-2025-04-20,claude-code-20250219`, CLI `User-Agent`, `x-app: cli`다 (`core/claude/options.go:18-29`).
- 모델 요청과 조회 모두 보내기 전에 만료 60초 전이면 갱신한다 (`client.go:77` `prepareAuth`, `query.go:15-30`). 401은 갱신 뒤 한 번 다시 보내며, `NoRefresh`(콘솔 조회)면 갱신 없이 `ErrTokenExpired`다 (`client.go:103-113`, `query.go:45-56`). 갱신 URL은 OAuth token endpoint다 (`auth.go:204-230`).
- 비정상 응답 분류 (`client.go:259-266`): 400 "prompt is too long" → `ErrContextOverflow`, 400 "model is not supported" → `ErrModelUnsupported`, 나머지 → `ErrProviderRejected`. 엔진은 `ErrProviderRejected`를 인증 문제로 보고 run을 인증 대기로 둔다 (`core/engine/provider.go:47`). 429는 `quotaLimit`(`core/codex/limit.go:16-41`)이 먼저 `Options.Limit`(claude는 없음, `:28`)을 묻고, 창 헤더가 100%가 아니면 5번 재시도한 뒤 `ErrProviderUnavailable`이 된다. `ErrProviderUnavailable`을 감싼 오류는 엔진이 backoff로 다룬다 (`core/engine/provider.go:34-45`).
- 계정 결과 분류 (`cmd/theora/account_switch.go:236-262`): 모델 미지원만 `exhausted` 1시간, `ErrProviderRejected`는 자식 프로세스 동안 `rejected`. `ErrQuotaReached`는 그 요청의 시도 목록에서만 빠지는 `quota`지만, 함께 온 사용량 창은 저장되어(`:175`) 100% 창이면 리셋까지 다음 요청도 건너뛴다(`quota_skip.go:84`). 막는 창이 없는 일시 정지만 그 요청에 그친다. §17.39(`docs/core/design/17-39-credits.md:37,41`)는 `exhausted`를 모델 미지원에만 쓰고 나머지 claude 429는 보통 backoff로 정한다.
- 구독 전용 경로: 사용량 조회 `QuotaURL` `/api/oauth/usage`(`options.go:17`), 사용량 헤더 `anthropic-ratelimit-unified-*`(`core/claude/quota.go:15-43`), 프로필 `/api/oauth/profile`(`cmd/theora/console_profile.go:56-140`), CLI 버전 UA 갱신(`cmd/theora/run.go:492-514`, `core/codex/cli_version.go:120-140`). 셋 다 키로는 쓸 수 없다.
- 가리기는 구조화 값의 비밀 필드(`core/codex/redact.go:29` `secretKey`: `access_token`·`refresh_token`·`id_token`·`authorization`·`code`·`code_verifier`)와 문자열 패턴(`:79-81`, 같은 필드 + `Bearer`), 그리고 자격 파일에서 온 비밀 목록(`auth.go:132-143`)으로 한다. `api_key`·`x-api-key`는 어디에도 없다. `withLimitBody`(`limit.go:52`)는 모르는 오류를 그대로 돌려준다.
- 콘솔 모델 목록(`cmd/theora/console_settings.go:259`)은 순서와 관계없이 `claude-auth.json`만 읽고, `savedToken`·`engineRefreshed`(`:155-175`)도 그 파일의 OAuth 토큰을 전제한다. 사용량 새로고침 진행 표시(`console/console.js:1277` `quotaProgress`)는 새 관측이나 오류가 올 때 끝나고 30초면 시간 초과를 보인다. 사용량 칸은 `consoleQuotas`(`console_settings.go:24-55`) → `accountQuotas`(`console.js:767`)가 그린다.
- 엔진 재시작 때 계정 상태는 모델 미지원 소진만 남는다 (`cmd/theora/account_state.go:61-88`). `exhausted`의 `Until`은 RFC3339 초 단위로 저장된다 (`account_switch.go:247`).
- 계정 추가는 임시 파일 → `acceptLoggedInAccount`(`cmd/theora/account_login.go:68-101`)가 `LoadAuth`·중복 확인·번호 할당·rename을 한다. 중복은 `account_id`·`email`로 본다 (`:131`). 기존 키 입력 카드는 Typesafe 키 하나다 (`cmd/theora/console_judge.go:17-53`, `console/views.js:502`).

**Anthropic 문서 (`platform.claude.com/docs/en/api/rate-limits`, 2026-10-16 확인).**
- API 키 요청은 `x-api-key` 헤더를 쓴다. 사용량 창 헤더 대신 `anthropic-ratelimit-requests-*`·`-input-tokens-*`·`-output-tokens-*`(분당 한도)가 온다.
- 새 조직은 Evaluation tier로 시작할 수 있고 한도는 표준보다 낮다 (`platform.claude.com/usage/limits`에서 확인). 캐시 읽기 토큰은 대부분 모델에서 ITPM에 세지 않는다.
- 사용자가 정한 지출 한도에 닿으면 HTTP 400 `invalid_request_error`, 메시지가 `You have reached your specified`로 시작한다. tier 월 한도에 닿으면 HTTP 429 `rate_limit_error`, `error.details.error_code`가 `enforced_spend_limit_reached`이고 `retry-after`가 없다.
- 크레딧 잔액 부족은 HTTP 400 `invalid_request_error`, 메시지에 `credit balance is too low`가 들어간다 (Anthropic 오류 문구. 착륙 뒤 확인에서 실제 본문을 기록한다).

## 1. 부족한 것

1. 자격 파일이 API 키를 담을 수 없다 (`LoadAuth`가 거부).
2. 요청·조회 헤더가 Bearer와 OAuth beta로 고정이다.
3. 키 계정에 401이 오면 있지도 않은 OAuth 갱신을 한다.
4. 크레딧 소진·지출 한도 응답이 `ErrProviderRejected`(인증 대기)나 5번 재시도로 간다. 다음 계정으로 넘어가지 않는다.
5. 키 값이 로그·오류 본문에서 가려지지 않는다 (비밀 목록·구조화 필드·패턴 모두 모른다).
6. 구독 전용 경로(사용량 조회·프로필·UA 갱신)가 키 계정에도 돈다.
7. 콘솔에서 키를 넣을 곳이 없고, 계정 행·사용량 칸·새로고침이 토큰 만료·구독 창을 전제로 그린다. 모델 목록은 `claude-auth.json` 하나만 본다.

1~5는 provider 클라이언트(`core`), 6~7은 계정 목록·콘솔(`cmd/theora`)이다. 두 Task로 나누고 콘솔 Task가 앞 Task에 기댄다.

## 2. Task

### claude-key-client — claude 클라이언트가 API 키 자격으로 요청하고 크레딧 소진을 따로 알린다

읽을 것: 본 설계 §0~1, DESIGN §16의 claude 절(`docs/core/design/16-phase2-first.md` 자격 파일·요청 문단), §17.14(`docs/core/design/17-14-accounts.md`), §17.39(`docs/core/design/17-39-credits.md`)의 17.39-1~3.

생산 변경 예상 약 80~130줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `core/codex/auth.go`
- `core/codex/client.go`
- `core/codex/query.go`
- `core/codex/types.go`
- `core/codex/limit.go`
- `core/codex/redact.go`
- `core/codex/cli_version.go`
- `core/claude/options.go`
- `core/codex/auth_key_test.go` (새 파일)
- `core/claude/key_test.go` (새 파일)
- `docs/core/design/16-phase2-first.md`

touches: `core/codex/auth.go`, `core/codex/client.go`, `core/codex/query.go`, `core/codex/types.go`, `core/codex/limit.go`, `core/codex/redact.go`, `core/codex/cli_version.go`, `core/claude/options.go`, `core/codex/auth_key_test.go`, `core/claude/key_test.go`. deps: 없음.

동작:
- **자격 파일.** `Auth`에 `APIKey string \`json:"api_key,omitempty"\``. `provider`가 `claude`이고 `api_key`가 비지 않으면 `access_token`·`refresh_token`·`expires_at`·`user_agent` 없이 유효하다. 다른 provider의 `api_key`, 그리고 `api_key`와 `access_token`이 함께 있는 파일은 `ErrAuthFileInvalid`. `Auth.IsAPIKey()`를 둔다. `DisplayName`은 `email`·`account_id`가 없는 키 계정에 키가 20자 이상이면 `API 키 …<끝 4자>`, 더 짧으면(손으로 쓴 파일) 계정 키(`claude-2` 등)를 준다.
- **헤더.** 키 계정이면 `send`·`query`가 `Authorization` 대신 `x-api-key: <api_key>`를 넣는다. `claude.Options(auth)`는 키 계정에 `anthropic-version: 2023-06-01`만 주고(`anthropic-beta`·`User-Agent`·`x-app` 없음) `QuotaURL`을 비운다(`Quota`는 `ErrQuotaUnsupported`). 시스템 첫 줄·캐시 지점(`encode.go`)은 바꾸지 않는다.
- **갱신 없음.** 키 계정은 모델 요청·조회 전 만료 갱신(`prepareAuth`)을 하지 않는다. 401이면 `NoRefresh`와 관계없이, 갱신 분기보다 먼저 `ErrProviderRejected{Status: 401, Body: "claude API key rejected"}`. `SetUserAgent`는 키 계정에 아무것도 쓰지 않고 nil이다. `Reload`·`adopt`는 `APIKey`도 옮긴다. 키는 `secretValues()`와 요청 시점 `authValues.secrets`(`auth.go:135`)에 모두 들어가, 다시 읽은 뒤에도 보내던 요청의 옛 키가 가려진다.
- **크레딧 소진.** 새 오류 `ErrCreditExhausted{Status int; Body string}`(Unwrap → `ErrProviderUnavailable`). ① 400이고 본문에 `credit balance is too low`, ② 400이고 본문 `error.message`가 `You have reached your specified`로 시작하면 `readResponse`(`client.go:259-266`)가 이 오류를 돌려준다. ③ 429이고 `error.details.error_code`가 `enforced_spend_limit_reached`이면 `claude.Options`의 `Limit`이 이 오류를 돌려줘 재시도 없이 멈춘다 (`limit.go:28`). `withLimitBody`는 이 오류의 `Body`도 가린 본문으로 채운다. 판정은 키 계정에 한하지 않는다(구독 계정은 이 본문을 받지 않는다).
- **가리기.** `secretKey`에 `api_key`·`x-api-key`를, `scrub` 패턴에 같은 필드와 `sk-ant-`로 시작하는 토큰을 더한다.
- DESIGN §16 claude 자격 파일·요청 문단에 키 계정 한 문장씩을 더한다.

완료 조건:
- `TestClaudeAPIKeyAuthFile`: 키 파일 유효, 다른 provider의 `api_key`·`api_key`+`access_token` 거부, `DisplayName`의 끝 4자와 20자 미만 키의 계정 키 대체, `Reload`가 바뀐 키를 읽음.
- `TestClaudeAPIKeyRequestHeaders`(httptest): 모델 요청과 모델 목록 조회가 `x-api-key`를 보내고 `Authorization`·`anthropic-beta`·`x-app`이 없음, 구독 계정 요청 헤더는 그대로.
- `TestClaudeAPIKeyUnauthorizedNoRefresh`: 모델 요청(`Complete`)과 모델 목록 조회 각각, `NoRefresh` 참·거짓 모두에서 401 한 번에 token endpoint 호출 없이 `ErrProviderRejected`. `expires_at`이 없는 키 계정이 요청 전에 갱신을 부르지 않는다.
- `TestClaudeCreditExhausted`: ①②③ 세 본문이 각각 한 번 요청 뒤 `ErrCreditExhausted`이고 `Body`에 키 값이 없다. 보통 429(`retry-after: 0`)는 지금처럼 재시도.
- `TestClaudeAPIKeyScrubbed`: 키 값이 문자열 본문·구조화 JSON(`{"api_key":…}`, `{"x-api-key":…}`)·로그 문자열에 남지 않고, 키 파일을 바꿔 다시 읽은 뒤 끝난 요청의 오류에도 옛 키가 남지 않는다.
- 이 Task만 착륙한 상태에서 기존 claude OAuth 요청·갱신·사용량 테스트가 그대로 통과한다 (엔진 동작 유지).

brief — 왜: 조직 API 크레딧은 Console API 키 요청에만 쓰이는데 claude 클라이언트는 구독 OAuth만 안다. 무엇을: 키 자격 파일, `x-api-key` 헤더, 갱신 없는 401, 크레딧 소진 오류, 키 가리기. 어떻게: `Auth`에 `api_key`를 더하고 요청 지점에서 헤더를 고르며 httptest로 확인한다.

### claude-key-account — 콘솔에서 API 키를 계정으로 더하고 크레딧 소진 계정을 건너뛴다

읽을 것: 본 설계 §0~2, DESIGN §17.14(`docs/core/design/17-14-accounts.md`), §17.37(`docs/core/design/17-37-account-limits.md`), §17.40(`docs/core/design/17-40-account-profile.md`), §17.39(`docs/core/design/17-39-credits.md`), §17.42(`docs/core/design/17-42-judge-key.md`, 키 카드 패턴).

생산 변경 예상 약 120~180줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/run.go`
- `cmd/theora/account_switch.go`
- `cmd/theora/account_login.go`
- `cmd/theora/child_signals.go`
- `cmd/theora/console_profile.go`
- `cmd/theora/console_accounts.go`
- `cmd/theora/console_provider.go`
- `cmd/theora/console_write.go`
- `cmd/theora/console_settings.go`
- `cmd/theora/console/views.js`
- `cmd/theora/console/console.js`
- `cmd/theora/account_key_test.go` (새 파일)
- `cmd/theora/console_provider_key_test.go` (새 파일)
- `docs/core/design/17-14-accounts.md`
- `docs/core/design/17-37-account-limits.md`
- `docs/core/design/17-39-credits.md`

touches: `cmd/theora/run.go`, `cmd/theora/account_switch.go`, `cmd/theora/account_login.go`, `cmd/theora/child_signals.go`, `cmd/theora/console_profile.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/account_key_test.go`, `cmd/theora/console_provider_key_test.go`. deps: `claude-key-client`.

동작:
- **키 넣기.** 설정 → Provider 계정의 claude 묶음 머리에 `API 키 추가` 버튼(`계정 추가` 옆). 누르면 password 입력 하나와 `저장`. `POST /provider/key` `{provider, key}`: provider는 `claude`만(아니면 400). key는 앞뒤 공백을 지운 뒤 20~512자, 안에 공백 없음(아니면 400). `GET https://api.anthropic.com/v1/models?limit=1`을 `x-api-key`·`anthropic-version`으로 10초, 리다이렉트 없이 보낸다: 200이면 저장, 401·403이면 400 `키가 거부됐습니다`, 그 밖은 502 + 상태 코드. 저장은 `{"provider":"claude","api_key":…}` 임시 파일(0600) → `acceptLoggedInAccount`다. 같은 키가 이미 있으면 그 계정을 그대로 두고 200(중복 판정에 키 비교를 더한다). 새 계정은 순서 끝에 붙는다. 저장 뒤 wake한다. 엔진이 꺼져 있어도 쓴다. 키 값은 응답·로그·snapshot에 나오지 않는다. `console_write.go`의 허용 목록(`:60`)과 분기(`:161`)에 경로를 더한다. 삭제는 기존 `/provider/disconnect`가 한다.
- **구독 전용 경로 건너뛰기.** 키 계정은 CLI UA 갱신(`run.go` `updateUserAgent`), 사용량 조회(`child_signals.go` quota 경로, 10분 조회·새로고침 버튼), 프로필 조회(`console_profile.go`)를 하지 않는다. 오류도 기록하지 않는다.
- **사용량 칸·새로고침.** `consoleQuotas`의 행에 `kind`를 싣고 `accountQuotas`는 키 계정 행에 사용량 창을 그리지 않는다. 새로고침이 조회할 계정이 없으면(모든 계정이 키) 진행 표시를 바로 끝낸다(30초 시간 초과를 보이지 않는다).
- **모델 목록.** `consoleModels`는 `claude-auth.json` 대신 그 provider의 계정 순서에서 처음 읽히는 계정(키 포함)을 쓴다. `savedToken`·`engineRefreshed`는 같은 계정을 보고, 키 계정이면 새로 고칠 토큰이 없으므로 빈 값·거짓이다.
- **크레딧 소진.** `accountOutcome`이 `ErrCreditExhausted`를 `exhausted`, `Until` = 지금 + 1시간, `Reason` = `credit: <본문>`으로 둔다. 그 동안 그 계정을 건너뛰고 목록의 다음 계정·대상으로 간다(모델 미지원과 같은 경로). 모든 대상이 막히면 지금처럼 `noTarget`이 `ErrAccountExhausted`를 준다. `Until`은 지금처럼 초 단위로 저장하므로 대기는 1시간에서 1초 미만 짧을 수 있다(허용). 1시간 뒤 다시 한 번 요청해 보고, 여전히 소진이면 다시 1시간이다. 엔진 재시작 뒤에는 기억하지 않는다(`account_state.go:79`가 이미 모델 미지원만 남긴다. 첫 요청이 다시 판정).
- **계정 행.** `consoleAccount`에 `kind: "api_key"`. 키 계정 행은 이름(`DisplayName`, `API 키 …abcd`), 요금제 칸에 `API 크레딧`, 토큰 만료 줄·사용량 창 줄 없음, 크레딧 체크박스 영향 없음. 상태가 `credit:` 소진이면 배지 `크레딧 소진 · <until>까지`.
- DESIGN §17.14(계정 종류)와 §17.37(계정 행)에 키 계정 문장을 더한다. §17.39에는 `exhausted`의 예외로 크레딧 소진(계정 전체 1시간), 지출 한도 429(`enforced_spend_limit_reached`)는 backoff가 아님, `credits.json`은 구독 계정의 추가 사용량에만 해당함을 더한다. 재시작 규칙은 그대로다.

완료 조건:
- `TestConsoleProviderKey`(httptest로 models 대체): 잘못된 provider·빈 키·19자 키·공백 든 키 400, 거부 401 → 400, 500 → 502, 200 → `claude-auth-N.json`(0600, 키 값 그대로) 생성·순서 끝·응답 본문에 키 없음, 같은 키 두 번째는 새 파일 없음.
- `TestClaudeKeyAccountSkipsSubscriptionCalls`: 키 계정은 UA 갱신·사용량 조회·프로필 조회를 부르지 않는다(가짜 서버 요청 수 0).
- `TestCreditExhaustedSkipsAccount`(초 단위 가짜 시계): 키 계정이 먼저인 목록에서 `ErrCreditExhausted` → 같은 요청이 다음 계정으로 가고, 다음 요청들도 1시간 − 1초까지 키 계정을 건너뛰며, 1시간에 다시 키 계정을 쓴다. 키 계정 하나뿐이면 `ErrAccountExhausted`이고 인증 대기(`ErrProviderRejected`)가 아니다. 상태 파일을 다시 읽는 재시작 뒤에는 키 계정을 바로 쓴다.
- `TestConsoleModelsUseKeyAccount`: 번호 붙은 키 계정(`claude-auth-2.json`)만 있을 때 모델 목록이 `x-api-key`로 조회된다.
- 콘솔 자산 테스트: `API 키 추가` 버튼·입력이 claude 묶음에만 있고, 키 계정 행에 `API 크레딧`이 있으며 토큰 만료 줄·사용량 창이 없다. 키 계정뿐일 때 새로고침 진행 표시가 바로 끝난다.
- 기존 계정·콘솔 테스트가 그대로 통과한다.

brief — 왜: 운영자가 조직 API 크레딧(프로모션 US$100, 2026-11-08 만료)을 Theora에서 쓰려면 키를 넣을 곳과 키 계정을 다룰 규칙이 필요하다. 무엇을: `/provider/key`와 입력 UI, 키 계정의 구독 전용 경로 건너뛰기, 크레딧 소진 1시간 건너뛰기, 계정 행 표시. 어떻게: 기존 계정 추가(`acceptLoggedInAccount`)·Typesafe 키 카드 패턴을 따르고 httptest·가짜 시계로 확인한다.

## 3. 이 Goal 밖

- 돈 단위 비용 표시. 사용량은 지금처럼 토큰으로 센다. 잔액·지출은 Console에서 본다 (API 키로 잔액을 읽는 공개 endpoint가 없다).
- Console OAuth 로그인으로 키를 발급받는 흐름(`org:create_api_key`). 키를 붙여 넣는 것으로 충분하다.
- 분당 한도 헤더(`anthropic-ratelimit-requests/input-tokens/output-tokens-*`)를 사용량 칸에 그리는 것. 429는 지금처럼 `retry-after`로 재시도한다.
- 프로모션 만료일 경고. 순서·사용 시점은 운영자가 계정 순서로 정한다.
- `credits.json`의 `한도 뒤 크레딧 사용`은 구독 계정의 추가 사용량 설정이며 이 Goal과 관계없다.

## 4. 착륙 뒤 (운영자)

1. 콘솔 재시작 뒤 설정 → Provider 계정 → `API 키 추가`에 Console 키를 넣는다 (키는 운영자가 직접 넣는다).
2. 프로모션을 만료 전에 쓰려면 키 계정을 claude 목록 맨 앞으로 옮긴다.
3. `platform.claude.com/usage/limits`에서 tier·분당 한도를 본다.
4. claude 모델 run 하나가 끝나는지, Console 사용량에 요청이 보이는지 확인하고 크레딧 소진 응답 원문을 처음 받으면 §0에 기록한다.
