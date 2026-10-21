# Hive API 키로 Chat Completions 모델을 쓴다 (hive-provider)

콘솔에 Hive API 키를 넣으면 다섯 번째 provider `hive`의 계정이 생긴다. 역할 모델 사슬에 넣은 `hive` 모델은 Hive의 OpenAI 호환 Chat Completions endpoint로 나가고 Hive 크레딧을 쓴다.

## 0. 결과

**요청 (운영자, 2026-10-21).**
- "thehive.ai 의 endpoint를 사용할 수 있게 어댑터를 추가해줘. 전에 공통화 했으니 큰 작업은 아니지?"
- Hive가 Chat Completions만 제공한다는 설명을 들은 뒤: "Chat Completions 변환부를 포함해 hive provider Goal 설계 초안을 .theora/drafts/hive-provider.md에 써줘."

**정한 것 (세션 기본값. 등록 전에 운영자가 확인한다).**
- provider id는 `hive`, 표시 이름은 `Hive`다. 연결은 API 키로만 한다(KeyOnly). 인증은 `Authorization: Bearer <키>`다.
- endpoint는 문서의 기본 base `https://api-cdn.thehive.ai/api/v3`를 쓴다. VA1 전용 host는 쓰지 않는다.
- Chat Completions 변환부는 새 core 패키지를 만들지 않고 `core/codex`에 둔다. Coral preset과 같은 자리이며, 새 패키지에 필요한 `core_packages` 승인(DESIGN §2.1 "core 패키지는 11개다")을 피한다.
- Hive의 reasoning(생각 과정)은 진행 표시에만 흘리고 대화 기록에는 남기지 않는다. Coral과 같은 규칙이다.
- Hive 문서에는 잔액 조회 API가 없다. 그래서 Hive 키 계정은 사용량을 조회하지 않고 `API 크레딧`만 표시한다.

**결과.** 운영자가 콘솔의 계정 추가에서 `Hive API 키`로 키를 넣으면 `hive` 계정이 생긴다. 모델 고르기에 Hive 모델(`zai-org/glm-5.3-flash`, `deepseek-ai/deepseek-v4.1-flash-1017`)이 보이고, 역할 사슬에 넣은 Hive 모델의 run은 tool 호출을 주고받으며 끝까지 돈다. 잔액이 떨어지면(HTTP 405) run은 인증 대기로 멈추지 않고 사슬의 다음 대상으로 넘어간다. 사용현황 패널은 Hive 키 계정에 조회 오류나 `조회 중`을 남기지 않는다.

**확인.**
- 리뷰 전 필수: 각 Task의 완료 조건 테스트. 가짜 Hive 서버(httptest)로 본문·SSE·tool 호출·405·키 헤더·조회 제외를 검사한다. gate 원문이 증거다.
- 착륙 뒤 운영 관찰(운영자, 실제 Hive 키, 운영 프로젝트):
  1. 콘솔에서 키를 넣으면 계정이 생긴다.
  2. 사용 모델 목록에 Hive 모델이 보인다. 창 크기가 비어 있으면 1,000,000을 적는다.
  3. 역할 하나(예: briefer 또는 implementer 사슬 끝)에 `hive:zai-org/glm-5.3-flash`를 넣고 run 하나를 끝까지 돌린다. tool 호출과 결과가 log에 남는다.
  4. `theora usage`에 hive 입력·출력 토큰이 보인다. 캐시 적중이 0이면 그대로 기록한다(§6-2).

  화면과 `theora usage` 원문은 `.theora/evidence/hive-provider/`에 남긴다.

**외부 사실 (2026-10-21 확인).**
- Hive 문서(`https://docs.thehive.ai/docs/chat-completions-openai-compatible-llms`)에 있는 사실:
  - 경로는 `POST /api/v3/chat/completions`, 형식은 OpenAI chat completions, 인증은 `Authorization: Bearer <SECRET_KEY>`다. 응답은 SSE로 토큰 단위로 흐른다.
  - tool 호출 delta는 `choices[0].delta.tool_calls`에 온다. tool 지원은 모델마다 다르다.
  - 모델은 `deepseek-ai/deepseek-v4.1-flash-1017`과 `zai-org/glm-5.3-flash` 두 개다. 둘 다 창은 1M이고 텍스트·이미지 입력을 받는다.
  - 기본 rate limit은 초당 5요청이다. 429 본문은 `{"status_code":429,"message":"Too Many Requests"}`다. 조직 크레딧이 양수가 아니면 **405 Out of Balance**를 돌려준다.
  - 문서에 없는 것: `/models`, 잔액 조회, usage의 cached tokens, `reasoning_effort`, `response_format`.
- 세션이 키 없이 시험한 것:
  - `GET https://api-cdn.thehive.ai/api/v3/models`는 401 `{"status_code":401,"message":"Authorization header missing"}`이고, 없는 경로 `/api/v3/nonexistent-route`는 404다. 그래서 `/models` 경로는 존재한다. 응답 모양은 키가 있어야 확인할 수 있어 아직 확인하지 못했다.
  - `POST /api/v3/chat/completions`도 키 없이는 같은 401이다.

## 1. 부족한 것

1-1. **Chat Completions 변환부가 없다.**
- 요청 변환(`Options.Encode`)과 응답 변환(`Options.Decode`)은 hook으로 열려 있다(`core/codex/client.go:19-20`).
- 하지만 구현은 Responses 본문(`core/codex/types.go:252-284` `responsesBody`)과 Responses SSE(`core/codex/stream.go:54-90` `applyEvent`), 그리고 Claude Messages(`core/claude/encode.go`·`core/claude/decode.go`)뿐이다.
- 저장소에 `chat/completions`·`choices`·`tool_calls`를 읽는 코드가 없다(grep 확인).

1-2. **SSE 틀은 다시 쓸 수 있다.**
- `codex.Frames`(`core/codex/stream.go:22-52`)는 event 이름 없는 `data:` frame도 넘기고, 종료 frame 없이 EOF가 오면 `ErrStreamBroken`이다.
- Chat Completions의 `data: [DONE]`은 이 틀의 종료 frame으로 처리할 수 있다.
- Claude 디코더(`core/claude/decode.go:101-113`, `:159-189`)가 Frames로 블록을 모으고 observer에 `append` fragment를 보내는 선례다.

1-3. **provider 등록이 네 곳에 나뉘어 있다.**
- `codex.Providers` 표(`core/codex/provider.go:11-16`)
- `config.Providers`(`core/config/context.go:10`)
- cmd 생성자 표(`cmd/theora/providers.go:8-13`)
- preset 함수(`core/codex/options.go:34-63` Coral)

`hive`는 이 넷 어디에도 없다. CLI·콘솔의 로그인·키 허용과 auth 파일 목록은 표에서 파생된다(`cmd/theora/account_login.go:54-57`, 콘솔 계정 대화상자 `cmd/theora/console/views.js:773`).

1-4. **405를 해석하지 않는다.**
- 405는 재시도 상태가 아니어서(`core/codex/client.go:191-193`) `rejection`(`:283-296`)으로 간다.
- hook이 없으면 결과는 `ErrProviderRejected`이고, 엔진은 이를 인증 대기로 둔다(DESIGN §8.6).
- 크레딧 소진은 `ErrCreditExhausted`(`core/codex/types.go:131-141`)여야 계정을 건너뛰고 다음 대상으로 간다(DESIGN §8.4).

1-5. **키 확인과 모델 목록은 `ModelsURL`에 기댄다.**
- `CheckAccess`(`core/codex/query.go:135-152`)는 `ModelsURL` GET이 200이어야 키를 받는다.
- `ListedModels`(`core/codex/catalog.go:86-111`)는 `data[].id`·`context_length`를 읽는다.
- 창을 모르는 모델은 사용자가 적은 창을 쓴다(`core/config/context.go:36-50`).

1-6. **사용량 조회 제외가 provider 이름에 묶여 있다.**
- 서버 쪽: 조회는 `name == "claude" && auth.IsAPIKey()`인 계정만 건너뛴다(`cmd/theora/child_signals.go:161`). Hive 키 계정은 `QuotaURL`이 없으므로 `ErrQuotaUnsupported`(`core/codex/quota.go:68-71`)가 조회 오류로 저장된다.
- 콘솔 쪽: `quotaTracked`(`cmd/theora/console/views.js:594-595`)도 `provider==='claude' && kind==='api_key'`만 제외한다. 그래서 Hive 키 계정은 `조회 중`과 조회 오류 줄을 남긴다(`cmd/theora/console/console.js:2091`).
- 이미 있는 정보: 계정 행은 자격을 읽어 `kind`를 정한다(`cmd/theora/console_accounts.go:41-44`). Claude preset은 키 계정의 `QuotaURL`을 비운다(`core/claude/options.go:42-44`). 즉 "preset에 조회가 있는가"로 판정할 정보가 이미 있다.

1-7. **provider 이름이 박힌 화면 자리가 둘 있다.**
- provider 점 색 class는 네 provider만 있다(`cmd/theora/console/console.css:527-530`).
- 캐시 카드 안내문은 "Codex·xAI·Coral은 provider가 정합니다"라고 나열한다(`cmd/theora/console/views.js:900`, DESIGN `docs/core/design/18-console.md:216`).

1-8. **DESIGN이 네 provider만 적는다.**
- `docs/core/design/01-scope.md:6`
- `docs/core/design/02-dependencies.md:16`
- `docs/core/design/08-providers.md`의 5·7·39·53·73·75·86·119·138·142행
- `docs/core/design/13-security.md:49`
- `docs/core/design/18-console.md:237`

## 2. 설계

### 2.1 Chat Completions 요청 (Task `completions-wire`)

`core/codex`에 `completionsBody(req Request) ([]byte, error)`를 둔다. 본문은 다음과 같다.

- `model`, `stream:true`, `stream_options:{include_usage:true}`, `messages`를 넣는다.
- tools가 있을 때만 `tools:[{type:function,function:{name,description,parameters}}]`, `tool_choice:auto`, `parallel_tool_calls:true`를 넣는다.
- `req.Effort`가 비어 있지 않을 때만 `reasoning_effort:<Effort>`를 넣는다.
- OutputSchema가 있을 때만 `response_format:{type:json_schema,json_schema:{name:output,schema:<값>,strict:true}}`를 넣는다.
- `prompt_cache_key`·`CacheTTL`·service_tier·include는 넣지 않는다.

`messages` 변환:
- `Instructions`가 있으면 첫 `{role:system,content:<instructions>}`이다.
- user `message`는 이미지가 없으면 `content:<text>`이다. 이미지가 있으면 `[{type:text,text},{type:image_url,image_url:{url:"data:<mime>;base64,<data>"}}…]`이다.
- assistant `message`와 `function_call`은 **연속하면 하나의 assistant message로 합친다**. 텍스트는 이어 붙여 `content`에 두고(없으면 content 키를 빼고), 호출은 순서대로 `tool_calls:[{id:<call_id>,type:function,function:{name,arguments}}]`에 둔다. Chat Completions는 tool 결과가 바로 앞 assistant의 tool_calls에 대응해야 하기 때문이다.
- `function_call_output`은 `{role:tool,tool_call_id:<call_id>,content:<output>}`이다.
- **tool 결과를 먼저 보낸다.** tool_calls가 있는 assistant message 뒤부터 다음 assistant 전까지의 묶음에서 tool message를 먼저, user message를 그 뒤에 둔다. 각 종류 안의 순서는 유지한다. agent는 병렬 호출 결과 사이에 무진전 안내 user 메시지를 끼울 수 있다(`core/agent/loop.go:356`·`:593`). Chat Completions는 tool 결과가 바로 앞 assistant의 tool_calls에 이어져야 한다. Claude 인코더의 `toolResultsFirst`(`core/claude/encode.go:90`)와 같은 규칙이다.
- `reasoning` 항목은 보내지 않는다.
- 그 밖의 Kind는 지금 `Item.MarshalJSON`처럼 `unsupported request item kind` 오류다.

### 2.2 Chat Completions 응답 (Task `completions-wire`)

`decodeCompletions(r io.Reader, observer StreamObserver) (Response, error)`는 `Frames`로 `data:` frame을 읽는다.

**frame 처리.**
- `[DONE]`이 종료다. 그 전에 `finish_reason`을 하나도 받지 못했으면 `stream ended without finish_reason`을 감싼 `ErrStreamBroken`이다. 종료 없는 스트림을 성공으로 만들지 않는다.
- JSON이 아닌 frame은 `invalid Chat Completions chunk JSON`을 감싼 `ErrProviderUnavailable`이다.
- chunk의 `error.message`가 있으면 `Status=failed`, `Error=message`, `ErrorCode=error.code`로 끝낸다.

**`choices[0].delta` 누적.**
- `content`는 본문에 이어 붙인다.
- `reasoning_content` 또는 `reasoning`은 observer에만 보내고 결과에 남기지 않는다.
- `tool_calls[]`는 `index`별로 `id`·`function.name`(첫 delta에서)과 `function.arguments`(이어 붙임)를 모은다.

**종료 상태.** `finish_reason`이 `stop`·`tool_calls`면 `completed`, `length`면 `incomplete`, `content_filter`면 `failed`(Error `content_filter`)다.

**사용량.** `usage`가 온 chunk에서 `Usage{Input:prompt_tokens, Output:completion_tokens, CachedInput:prompt_tokens_details.cached_tokens}`를 읽는다. 필드가 없으면 0이다.

**결과 Items.** 본문이 비어 있지 않으면 assistant `message`, 그 뒤 tool index 오름차순의 `function_call`이다. arguments가 비면 `{}`다.

**observer.** fragment는 `Op:"append"`이고, Item 번호는 생각 0, 본문 1, tool 호출 `2+index`다.
- 생각은 Kind `summary`다.
- 본문은 Kind `text`다.
- tool 인자는 Kind `arguments`이며 ItemID·CallID·Name을 붙인다.
- observer 오류는 Claude 디코더(`core/claude/decode.go:181-187`)처럼 `ErrStreamObserver`로 감싼다.
- 시도 경계(`begin`/`invalidate`)는 지금처럼 Client가 보낸다.

### 2.3 Hive preset과 등록 (Task `hive-account`)

`HiveOptions()`를 `core/codex/options.go`에 둔다.

| 항목 | 값 |
| --- | --- |
| URL | `https://api-cdn.thehive.ai/api/v3/chat/completions` |
| ModelsURL | `https://api-cdn.thehive.ai/api/v3/models` |
| Encode | `completionsBody` |
| Decode | `decodeCompletions` |
| Headers | 빈 map. nil이면 `NewClient`가 Codex 헤더를 넣기 때문이다(`client.go:53-55`) |
| QuotaURL·Quota·QuotaFromHeaders·Limit | 없음 |
| Reject | HTTP 405면 `ErrCreditExhausted{Status:405, Body:<가린 message>}`, 그 밖은 nil(공용 규칙) |

등록은 세 곳에 더한다.
- 표 항목 `{ID:"hive", Name:"Hive", Key:true, KeyOnly:true}`(KeyHeader 비움 → Bearer)
- `config.Providers`에 `hive`
- `providerPresets`에 `"hive": func(*codex.Auth) codex.Options { return codex.HiveOptions() }`

429는 공용 `Retry-After` 재시도를 그대로 쓴다.

### 2.4 사용량 조회 대상은 preset으로 정한다 (Task `hive-account`)

- `queryAccount`: 계정을 건너뛰는 조건을 `providerOptions(name, auth).QuotaURL == ""`로 바꾼다. Claude 키(preset이 비움)와 Hive가 여기에 해당한다. Codex·xAI·Claude OAuth·Coral은 지금처럼 조회한다.
- `consoleAccount`: 자격을 읽은 계정 행에 `tracked`(같은 판정의 참·거짓)를 싣는다. 사용량 행(`cmd/theora/console_settings.go:52`)도 이를 그대로 옮긴다.
- 콘솔 JS: `quotaTracked`는 `q.tracked !== false`다. 자격 파일이 없는 계정은 `tracked`가 없으므로 지금처럼 관측 시각을 보인다.
- 따라서 provider 이름 비교가 서버·화면에서 사라진다.

### 2.5 화면 문구와 색

- `.provider-hive` 점 색을 하나 더한다(`var(--done)`).
- 캐시 카드 안내문의 "Codex·xAI·Coral은 provider가 정합니다"를 "그 밖의 provider는 provider가 정합니다"로 바꿔 이름 나열을 없앤다.

## 3. 하지 않는 것

1. VA1 전용 host 선택. 필요해지면 설정 키로 따로 정한다.
2. Hive 잔액 표시. Hive가 조회 API를 문서화하면 Quota 파서를 더한다.
3. `/models` 응답 모양 보정. 실제 키로 본 응답이 `data[].id` 모양이 아니면 후속 Goal로 한다. 그동안 운영자는 사용 모델에 id와 창을 직접 적는다.
4. 모르는 모델 id의 Hive 거부 코드 해석. 지금은 공용 규칙(`ErrProviderRejected`)이며, 실제 본문을 본 뒤 Reject에 더한다.
5. 다른 OpenAI 호환 provider. 변환부는 재사용할 수 있게 두되 이 Goal은 Hive만 등록한다.
6. Hive 초당 5요청 한도에 맞춘 동시성 제한. 429 재시도가 흡수하는지를 운영 관찰로 본다.

## 4. Task

1. **`completions-wire` — Chat Completions 요청과 응답을 변환한다** (약 200줄) — 설계 2.1·2.2. 부족한 것: 1-1, 1-2, 1-8(§2.1의 `core/codex` 행, §8.2). 완료 조건 테스트: `TestCompletionsProtocol`이 다음 표 행을 검사한다. 본문·응답 행은 httptest 가짜 서버를 `Options{Encode:completionsBody, Decode:decodeCompletions, Headers}`로 연결한 Client로, 스트림 종료 행은 표에 적은 경로로 검사한다.
   - 본문의 system·user 이미지 part·연속 assistant 텍스트와 tool_calls의 합침·tool 결과 `tool_call_id`·reasoning 미전송
   - `assistant(tool_calls A,B) → tool A → user 안내 → tool B` Items가 `tool A → tool B → user 안내` 순서로 나감
   - tools 없을 때 `tools`·`tool_choice` 없음
   - Effort 빈 값이면 `reasoning_effort` 없음
   - OutputSchema의 `response_format`
   - 나뉜 tool 인자 delta 두 개가 한 `function_call`로 합쳐짐
   - `reasoning_content`가 Items에 없고 observer에는 `summary`로 감
   - `length`→`incomplete`
   - usage와 cached_tokens
   - `decodeCompletions` 직접 호출: `[DONE]` 전 `finish_reason` 없음 → `ErrStreamBroken`, EOF만 → `ErrStreamBroken`
   - Client 경유: 첫 응답이 종료 없이 끊기고 두 번째가 정상이면 같은 본문으로 재시도해 두 번째 결과만 반환. 계속 끊기면 재시도 한도 뒤 `ErrProviderUnavailable`이고 `errors.Is(err, ErrStreamBroken)`은 거짓(DESIGN §8.2의 broken stream 재시도)
   - error chunk → `failed`
   - 잘못된 JSON → `ErrProviderUnavailable`
   - observer 오류 → `ErrStreamObserver`

   TESTS.md `core/codex`에 `CompletionsProtocol — Chat Completions 본문과 SSE는 전체 대화·tool 호출과 결과의 대응·이미지·요약 스키마·사용량을 보존하고 생각을 기록에 남기지 않으며 종료 없는 스트림을 성공으로 만들지 않는다. — DESIGN §8.2`를 더한다. 리뷰 전 필수 검사: `go test ./core/codex -run '^TestCompletionsProtocol$' -count=1`, `go test ./core/policy -run '^TestContractList$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §8.2, §2.1 표, §3.3. 변경 허용 경로: `core/codex/completions.go`, `core/codex/completions_stream.go`, `core/codex/contract_completions_protocol_test.go`, `core/codex/provider_fixture_test.go`, `docs/core/TESTS.md`, `docs/core/design/08-providers.md`, `docs/core/design/02-dependencies.md`. touches: `core/codex/completions.go`, `core/codex/completions_stream.go`, `docs/core/design/08-providers.md`, `docs/core/design/02-dependencies.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 왜: Hive는 Chat Completions만 제공하고, 공통 Client의 Encode·Decode hook에 맞는 구현이 없다. 무엇을: Items·Tools·Effort·OutputSchema를 Chat Completions 본문으로 바꾸고, SSE delta를 Items·Usage·Status와 진행 fragment로 되돌린다. 어떻게: `Frames`와 Claude 디코더의 블록 누적·observer 규칙을 따르고, preset이나 등록은 건드리지 않는다. DESIGN §8.2에 "Chat Completions" 문단을, §2.1 `core/codex` 행에 Chat Completions 프로토콜을 현재 동작으로 쓴다.

2. **`hive-account` — Hive 키 계정을 provider로 등록한다** (약 60줄) — 설계 2.3·2.4·2.5. 부족한 것: 1-3, 1-4, 1-5, 1-6, 1-7, 1-8. 완료 조건 테스트:
   - `TestAuthentication`: hive 키 파일 유효 행. `api_key` 없음·`access_token` 동시는 거부. 요청 헤더가 `Authorization: Bearer <키>`이고 Codex 헤더가 없다.
   - `TestProviderQuota`: hive 405 → 재시도 없이 요청 한 번 뒤 `ErrCreditExhausted`이고 `errors.Is(err, ErrProviderUnavailable)`. hive 429 → 재시도.
   - `TestQuotaRefresh`: 새 case `HiveKeyQuotaSkipped`. hive 키 계정과 coral 키 계정이 있을 때 조회 함수는 coral만 부르고 hive 행에 오류가 저장되지 않는다.
   - `TestConsoleQuota`: `caseConsoleUsagePanelJS`에 `tracked:false` 키 계정만 있으면 `quotaQueryable`이 거짓이고, `조회 중`이 즉시 끝나며, 관측·오류 줄을 그리지 않는 행.
   - `TestConsoleAccounts`: `caseProviderKeys`에 hive 키를 저장하면 가짜 `/api/v3/models` GET이 Bearer로 한 번 가고 계정 행에 `kind:api_key`·`tracked:false`가 실리는 행.
   - `TestRoleConfiguration`: `hive` provider 수용 행.

   리뷰 전 필수 검사: `go test ./core/codex -run '^(TestAuthentication|TestProviderQuota)$' -count=1`, `go test ./core/config -run '^TestRoleConfiguration$' -count=1`, `go test ./cmd/theora -run '^(TestQuotaRefresh|TestConsoleQuota|TestConsoleAccounts)$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §8.1 provider 등록·API 키 문단, §8.2 거부 문단, §8.5 조회 시점, §18.10의 사용현황 문단, §3.3. 변경 허용 경로: `core/codex/options.go`, `core/codex/provider.go`, `core/codex/contract_authentication_test.go`, `core/codex/contract_provider_quota_test.go`, `core/codex/provider_fixture_test.go`, `core/config/context.go`, `core/config/role_contract_test.go`, `cmd/theora/providers.go`, `cmd/theora/child_signals.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/account_quota_contract_test.go`, `cmd/theora/console_account_contract_test.go`, `cmd/theora/console_usage_panel_contract_test.go`, `cmd/theora/console_usage_panel_test.mjs`, `cmd/theora/contracts_test.go`, `docs/core/design/01-scope.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`. touches: `core/codex/options.go`, `core/codex/provider.go`, `core/config/context.go`, `cmd/theora/providers.go`, `cmd/theora/child_signals.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/01-scope.md`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`. deps: `completions-wire`.

   brief — 왜: 변환부만으로는 계정·역할·콘솔이 `hive`를 모르고, 405는 인증 대기로 멈추며, 조회 API 없는 키 계정은 조회 오류를 남긴다. 무엇을: Hive preset과 등록 세 곳, 405 크레딧 소진, preset 기준의 사용량 조회 제외, 점 색과 안내문을 더한다. 어떻게: Coral이 쓴 등록 표·Reject hook 경로를 그대로 쓰고, provider 이름 비교 두 곳(`child_signals.go:161`, `views.js:594`)을 preset의 `QuotaURL` 판정으로 바꾼다. DESIGN §1·§8.1·§8.2·§8.3·§8.4 reasoning 문단·§8.5 표와 조회 시점·§13.4·§18의 해당 문장을 현재 동작으로 고친다.
