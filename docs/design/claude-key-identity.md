# Claude API 키 요청에서 Claude Code 첫 줄을 뺀다 (claude-key-identity)

_revision 2 (2026-10-23): r1 지적 반영 — (1) 본문은 인증 준비 전에 한 번 만들어지는데 `Reload`·`adoptFileRefresh`가 자격 종류(OAuth↔키)가 바뀐 파일을 받아들여 본문과 헤더 자격이 어긋날 수 있었다. 원인은 "계정 파일의 자격 종류는 수명 동안 같다"는 전제(번호 비재사용, `Options`의 생성 시 `QuotaURL` 결정)를 `adopt`가 강제하지 않는 것이다. `adopt`가 종류가 바뀐 파일을 거부하고, 판정은 `Options` 생성 때 한 번 한다. (2) 키 요청의 instructions cache_control을 검사한다. (3) provider 내부 과금 원인을 단정하지 않고 확인된 동작만 쓴다._

## 0. 결과

사용자 요청(2026-10-23): Claude API 키 계정(조직 크레딧 잔액 있음)이 Theora에서는 늘 `credit balance is too low`(HTTP 400)로 거절되는데 같은 키의 curl 요청은 200이었다. 원인을 확인한 뒤 "API 키 계정에서만 Claude Code 시스템 줄을 빼도록" 고치기로 했다.

운영 관찰(2026-10-23, 같은 키·워크스페이스·haiku):
- Theora 본문에서 항목을 하나씩 빼 curl로 보냈을 때 `system`을 뺀 경우만 200이었다. max_tokens·thinking·cache_control·stream·tools는 빼도 400이었다.
- OAuth 토큰과 Theora OAuth 헤더로는 첫 system block이 `You are Claude Code, Anthropic's official CLI for Claude.`일 때만 200이었다. system 없음·다른 문장만·다른 문장 뒤에 둔 경우는 429였고, 번갈아 보내도 같았다.

결과:
- Claude API 키 계정의 Messages 요청에는 Claude Code 첫 줄이 없다. instructions가 있으면 그것이 첫 system block(cache_control 그대로)이고, 없으면 `system` 키가 없다.
- OAuth 계정의 Messages 요청은 지금과 같다(첫 system block이 Claude Code 문장, instructions는 둘째 block).
- 한 계정 파일의 자격 종류(OAuth/키)는 수명 동안 같다. `Reload`와 갱신 중 파일 채택은 종류가 바뀐 파일을 `ErrAuthFileInvalid`로 거부하고 살아 있는 자격을 바꾸지 않는다. 그래서 `Options`가 생성 때 정한 헤더·본문·조회가 그 Client의 모든 요청과 재시도에 맞는다.
- 확인:
  1. `go test ./core/claude -run '^(TestClaudeAuthentication|TestMessagesProtocol)$' -count=1` exit 0. `TestClaudeAuthentication`이 `Options(auth)`와 `Client.Complete`로 보낸 실제 본문을 httptest 서버에서 읽어, (가) 키 계정·instructions 있음: system이 instructions block 하나이고 그 cache_control ttl이 CacheTTL 빈 값이면 `1h`, `5m`이면 `5m`이다. (나) 키 계정·instructions 없음: `system` 키가 없다. (다) OAuth: system[0]이 Claude Code 문장이고 instructions가 둘째다.
  2. `go test ./core/codex -run '^TestAuthentication$' -count=1` exit 0. OAuth 자격으로 읽은 Auth의 파일을 같은 provider의 유효한 키 파일로 바꾸면 `Reload`가 `ErrAuthFileInvalid`를 돌려주고 access token·키가 그대로이며, 키 자격에서 유효한 OAuth 파일로 바꾼 반대 경우도 같다. OAuth 갱신 중 파일이 키로 바뀐 경우(`adoptFileRefresh`)도 채택하지 않고 실패한다.
  3. 전체 검사는 gate가 한다.
  4. 착륙 뒤 운영 확인(운영자): 저장된 Claude 키 계정으로 Theora 클라이언트 요청 한 번이 200이고, OAuth 계정 run이 계속 성공한다.

## 1. 부족한 것

근거는 파일과 함수·타입 이름으로만 댄다.

1. `core/claude/encode.go`의 `encodeRequest` — 자격과 무관하게 system 첫 block을 Claude Code 문장으로 고정한다. → Task 1.
2. `core/claude/options.go`의 `Options` — `Headers`는 OAuth 전용 헤더를, `QuotaURL`은 구독 조회를 자격 종류로 고르지만 `Encode`는 `encodeRequest`를 그대로 쓴다. Claude Code 문장은 OAuth 자격의 요구라 같은 판정에 속한다. → Task 1.
3. `core/codex/auth.go`의 `adopt` — provider가 바뀐 파일만 거부하고 자격 종류가 바뀐 파일은 채택한다. `Client.Complete`는 `prepareAuth` 전에 본문을 한 번 만들어 재시도에도 쓰고, `Reload`·`refreshIfCurrent`→`adoptFileRefresh`는 그 사이에 자격을 바꿀 수 있다. 계정 번호는 다시 쓰지 않으므로(DESIGN §8.1 logout, `.used` 표시) 종류 변경은 정상 경로에 없고, `Options`의 `QuotaURL`도 이미 생성 때 종류로 정한다. → Task 1.
4. DESIGN §8.2 Claude Messages 단락이 "첫 system은 Claude Code 문장"을 자격 구분 없이 적고, §8.1 API 키 단락은 헤더만 OAuth와 구분하며 자격 종류 불변을 적지 않는다. → Task 1.

## 2. 설계

**종류 불변을 강제한다.** `adopt`가 provider 비교 옆에서 `next.APIKey != ""`와 `a.APIKey != ""`가 다르면 `ErrAuthFileInvalid`로 거부한다. `Reload`와 `adoptFileRefresh`가 모두 `adopt`를 거치므로 한 곳이다. 거부는 살아 있는 자격을 바꾸지 않는다(기존 provider 거부와 같다).

**판정은 Options 생성 때 한 번.** `Options`가 처음에 `key := auth.IsAPIKey()`를 정하고 `Headers`·`Encode`·`QuotaURL`이 모두 이 값을 쓴다. `Encode`는 `func(req) { return encodeRequest(req, !key) }`다. nil auth는 지금처럼 OAuth다(`IsAPIKey`가 false). 키 계정의 workspace 변경 `Reload`는 종류가 같아 지금처럼 다음 요청부터 반영된다.

**인코더.** `encodeRequest(req, identity bool)`은 identity일 때만 Claude Code 문장 block을 system 앞에 둔다. instructions block과 그 cache_control은 그대로다. system이 비면 `system` 키를 넣지 않는다. 나머지 본문(max_tokens·thinking·tools·output_config·messages cache_control 위치)은 바꾸지 않는다.

**하지 않는 것.** OAuth 본문·헤더 변경. 키 계정의 max_tokens·thinking 변경. 콘솔 키 확인(`CheckAccess`, 모델 목록)을 Messages 호출로 바꾸는 일. `Client.Complete`의 본문 생성 시점 변경. 다른 provider 변경.

## 3. Task

**`key-body-identity` — Claude 키 요청 본문에서 Claude Code 첫 줄을 뺀다** — §0 결과·확인 1~2, §1의 1~4, §2.

- `adopt`가 자격 종류가 바뀐 파일을 `ErrAuthFileInvalid`로 거부한다. `Options`가 `key := auth.IsAPIKey()`를 한 번 정해 `Headers`·`Encode`·`QuotaURL`에 쓰고, `encodeRequest(req, identity)`는 identity일 때만 Claude Code 문장을 첫 system block으로 둔다. system이 비면 키를 넣지 않는다.
- `TestClaudeAuthentication`의 키·OAuth 요청 사례가 본문 system을 §0 확인 1의 (가)~(다)대로 검사한다. `TestMessagesProtocol`의 `encodeRequest` 호출은 OAuth(identity true)로 두어 `testdata/request.json`은 그대로다. `TestAuthentication`이 §0 확인 2의 종류 변경 거부를 검사한다.
- DESIGN §8.2 Claude Messages 단락: 첫 system Claude Code 문장은 OAuth 요청에만 두고 키 요청은 instructions만(없으면 system 없음) 둔다는 규칙과 이유(OAuth 요청은 이 문장이 첫 block이 아니면 거부되고, 키 요청은 이 문장이 있으면 잔액 부족으로 거부된다). §8.1 API 키 단락에 이 문장을 보내지 않는다는 것과, 한 계정 파일의 자격 종류는 바뀌지 않아 `Reload`·갱신 채택이 종류가 바뀐 파일을 거부한다는 것을 더한다. TESTS.md의 ClaudeAuthentication·Authentication 설명에 각 규칙을 더한다. 날짜·관측 수치는 쓰지 않는다.
- 변경 허용 경로: `core/claude/options.go`, `core/claude/encode.go`, `core/claude/contract_claude_authentication_test.go`, `core/claude/contract_messages_protocol_test.go`, `core/codex/auth.go`, `core/codex/contract_authentication_test.go`, `docs/core/design/08-providers.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/claude -run '^(TestClaudeAuthentication|TestMessagesProtocol)$' -count=1`, `go test ./core/codex -run '^TestAuthentication$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §8.1 자격 파일·API 키·계정 추가·삭제 단락, §8.2 Claude Messages 단락.
- 크기 약 15~25줄(production).
