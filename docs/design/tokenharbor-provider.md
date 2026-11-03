# Token Harbor API 키로 모델을 쓴다 (tokenharbor-provider)

콘솔에 Token Harbor API 키를 넣으면 여섯 번째 provider `tokenharbor`의 계정이 생긴다. Coral과 같은 Responses 키 provider로 붙인다.

## 0. 결과

**요청 (운영자, 2026-11-03).**
- "https://tokenharbor.ai/ 여기 api key를 theora에서 사용할 수 있도록 추가하고싶어."
- 고액 호출 확인(`spend_confirmation_required`)에 대해: "우리는 어차피 fallback이 되니까 그냥 쓸 만큼 쓸 수 있게 하자. … 잔액의 절반 이상을 쓸 수 있도록 하자."
- 잔액 부족 응답을 한 번 시험해 보자는 제안에: "그런데 그게 같은 에러라고 할 근거는 없어."
- "뭘로 오는지 로그 찍히게 해놓으면 차후에 좋을것 같아."
- 설계가 커지자: "기존 문법을 그대로 가져가면 되는데 뭐가 이렇게 복잡하게 돌아가지?"

**정한 것.**
- provider id는 `tokenharbor`, 표시 이름은 `Token Harbor`다. API 키로만 연결하며(KeyOnly), 인증은 `Authorization: Bearer <키>`다.
- 기존 키 provider와 같은 문법을 쓴다. 등록 표 세 곳에 한 줄씩, preset 함수 하나, 그리고 기존 `Reject`·`Limit` 훅이다. 새 훅·새 로그 장치·새 가림 규칙은 만들지 않는다.
- 요청은 Responses(`POST https://tokenharbor.ai/v1/responses`)로 보낸다. 본문과 SSE 변환은 Coral preset과 같다(reasoning은 진행 표시에만 쓰고 기록에서 뺀다).
- 모든 요청에 `x-th-confirm-spend: true`를 보낸다(운영자 결정).
- 멈춤 분류는 vendor code가 아니라 status로 한다. 멈춤 응답은 문서에 없고, 한 번 시험해 봐도 같은 응답이라는 근거가 없기 때문이다.
  - 401·403은 자격 거부다. 지금처럼 인증 대기한다.
  - 재시도하지 않는 그 밖의 HTTP 거부와 `Retry-After` 없는 429는 `ErrCreditExhausted`다. 그 계정은 1시간 쉬고, 사슬은 다음 대상으로 넘어간다. 잔액 소진을 판별하는 것이 아니라, 알 수 없는 비인증 거부에 기존 전환 정책을 적용하는 것이다.
  - `Retry-After`가 있는 429(문서상 rate limit)와 408·5xx는 지금처럼 재시도한다.
- 로그: 전환이 일어나면 기존 `provider model switch`·`provider account switch` 줄이 `run.log`에 남는다. 그 `detail`에 `credit: <응답 본문 요약>`(비밀 가림, 200자)이 들어간다. 그래서 무엇으로 멈췄는지는 새 장치 없이 남는다. 다음 대상이 없을 때는 콘솔 계정 상태 사유에 같은 요약이 보인다.
- 잔액 조회 API가 없으므로 사용량을 조회하지 않는다(`QuotaURL` 없음).

**결과.**
- 콘솔 계정 추가에서 Token Harbor 키를 넣으면 계정이 생기고, `GET /v1/models`의 모델이 모델 고르기에 보인다.
- 역할 사슬에 넣은 Token Harbor 모델(예: `tokenharbor:claude-opus-5.5`)의 run이 tool 호출을 주고받으며 끝까지 돈다.
- 큰 호출도 확인 대기 없이 실행된다.
- 401·403이 아닌 HTTP 멈춤이면 다음 대상으로 넘어가고, 그 응답의 요약이 전환 로그에 남는다.

**확인.**
- 리뷰 전 필수: Task의 완료 조건 테스트(httptest 가짜 서버). 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영자, 실제 키): 계정 추가, 모델 목록, run 하나 완주, `theora usage`의 tokenharbor 토큰을 확인한다. 멈춤이 생기면 `run.log`의 전환 줄을 함께 기록한다. 결과는 `.theora/evidence/tokenharbor-provider/`에 남긴다.

**제외.**
- 잔액·Pass 사용량 표시.
- Chat Completions·Messages 경로.
- vendor code 목록.
- HTTP 200 스트림 안의 `response.failed` 분류. Coral·Hive와 같이 지금의 공용 동작을 따른다.
- 새 거부 로그 장치.

**외부 사실 (2026-11-03, Token Harbor 문서와 키 없는 호출).**
- base URL은 `https://tokenharbor.ai/v1`이고, Codex 연동 문서는 `wire_api = "responses"`를 안내한다.
- 키 없이 `POST /v1/responses`를 부르면 401 `missing_api_key`가 온다. 그래서 경로는 있다.
- `GET /v1/models`는 키가 필요하다.
- 한 호출이 잔액 절반을 넘을 것 같으면 400 `spend_confirmation_required`로 멈춘다. `x-th-confirm-spend: true`를 보내면 실행한다.
- rate limit 초과는 429와 `Retry-After`다.
- Pass 7일 창 소진, 지갑 부족, 지출 상한, 무료 한도 같은 멈춤이 있지만, 그 응답 status·code는 문서에 없다.

## 1. 부족한 것

1-1. 등록 표 세 곳에 `tokenharbor`가 없다. `codex.Providers`(`core/codex/provider.go`), `config.Providers`(`core/config/context.go`), `providerPresets`(`cmd/theora/providers.go`)다. 표에 있으면 자격 파일·콘솔 계정·키 검증·모델 목록·설정 검증은 그대로 따라온다.

1-2. `core/codex/options.go`에 Token Harbor preset이 없다. Coral의 reasoning 제거 Decode는 `CoralOptions` 안의 익명 함수라 같이 쓸 수 없다.

1-3. 확인 헤더가 없으면 큰 호출이 400으로 거부되고, `Client.rejection`이 이를 `ErrProviderRejected`로 만들어 인증 대기로 멈춘다. 같은 이유로, code를 알 수 없는 멈춤도 인증 대기로 멈춘다.

1-4. 콘솔 점 색(`console.css.d/01-parts.css`·`22-providers.css`)과 `theme.js`의 provider 목록 두 곳, DESIGN §1(범위)의 provider 목록 문장에 `tokenharbor`가 없다.

## 2. 설계

- 등록: 세 표에 각각 한 줄을 더한다. `{ID: "tokenharbor", Name: "Token Harbor", Key: true, KeyOnly: true}`, `"tokenharbor"`, `"tokenharbor": func(*codex.Auth) codex.Options { return codex.TokenHarborOptions() }`.
- `TokenHarborOptions()`:
  - `URL`은 `https://tokenharbor.ai/v1/responses`, `ModelsURL`은 `https://tokenharbor.ai/v1/models`다.
  - `Encode`는 `responsesBody(req, false)`다.
  - `Decode`는 Coral의 익명 Decode를 이름 있는 함수로 옮겨 Coral과 같이 쓴다.
  - `Headers`는 `{"x-th-confirm-spend": "true"}`다.
  - `Reject`: status가 401·403이면 nil, 그 밖은 `ErrCreditExhausted{Status, Body}`다.
  - `Limit`: `Retry-After`가 있으면 nil, 없으면 `ErrCreditExhausted`다.
- 콘솔: 점 색 토큰 하나, `.provider-tokenharbor` 한 줄, `theme.js`의 두 목록에 `tokenharbor`를 더한다.
- 문서: DESIGN §1(범위) provider 목록에 `tokenharbor`를 더한다. 위키는 librarian이 갱신한다.

## 3. Task

**`tokenharbor-account` — Token Harbor 키 계정을 provider로 등록한다** (production 약 40줄) — 설계 §2 전체. 부족한 것: 1-1–1-4.

완료 조건 테스트(기존 표에 행을 더한다):
- `TestResponsesProtocol`: Coral 응답 검사(`checkCoralWireAndReasoning`)를 preset 표(coral·tokenharbor)로 바꾼다. tokenharbor 행은 URL·Bearer 키·`x-th-confirm-spend: true`·reasoning 제외를 본다.
- `TestAuthentication`: tokenharbor 키 파일 유효 행과 거부 행(`api_key` 없음, `access_token` 동시).
- `TestProviderQuota`:
  - 400·402·413은 요청 한 번 뒤 `ErrCreditExhausted`다.
  - 401·403은 `ErrProviderRejected`다.
  - `Retry-After`가 있는 429는 재시도하고, 없는 429는 요청 한 번 뒤 `ErrCreditExhausted`다.
- `TestAccountSelection/CoralChain`: 표에 provider 열을 더해 tokenharbor 402 행을 넣는다. tokenharbor 두 계정을 거쳐 codex로 끝나고, 두 계정이 `exhausted`(1시간)다.
- `TestRoleConfiguration`: `tokenharbor` 수용 행.

리뷰 전 필수 검사:
- `go test ./core/codex -run '^(TestResponsesProtocol|TestAuthentication|TestProviderQuota)$' -count=1`
- `go test ./core/config -run '^TestRoleConfiguration$' -count=1`
- `go test ./cmd/theora -run '^TestLoginAccounts$/^ProviderRegistration$' -count=1`
- `go test ./cmd/theora -run '^TestAccountSelection$/^CoralChain$' -count=1`

전체 검사는 gate가 한다.

변경 허용 경로:
- `core/codex/options.go`, `core/codex/provider.go`
- `core/codex/contract_responses_protocol_test.go`, `core/codex/contract_authentication_test.go`, `core/codex/contract_provider_quota_test.go`, `core/codex/provider_fixture_test.go`
- `core/config/context.go`, `core/config/role_contract_test.go`
- `cmd/theora/providers.go`, `cmd/theora/account_switch_contract_test.go`
- `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/console.css.d/22-providers.css`, `cmd/theora/console/theme.js`
- `docs/core/DESIGN.md`

touches: 테스트를 뺀 같은 목록. deps: 없음.
