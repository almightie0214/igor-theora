## 8. Provider·모델·계정

### 8.1 인증과 로그인

`codex`(ChatGPT Responses)·`claude`(Messages)·`xai`(Responses)는 Theora가 직접 로그인하고 갱신한다. 외부 모델 CLI의 설치·실행·자격 파일에 의존하지 않는다. 그래야 CLI와 refresh token을 공유해 서로의 토큰을 회전시키지 않는다. `coral`(Coral Bricks Responses)·`hive`(Hive Chat Completions)는 API 키로만 인증한다. 공통 HTTP·인증 구현과 Coral·Hive preset은 `core/codex`, Claude 프로토콜 preset은 `core/claude`가 소유한다.

**provider 등록.** `core/codex`의 순서 있는 `Providers` 표가 ID·표시 이름 Name·OAuth 로그인 가능 Login·API 키 가능 Key·키 전용 KeyOnly·키 헤더 KeyHeader를 소유하며 `ProviderByID`로 찾는다. KeyHeader가 비면 Bearer다. Auth의 파일 검증·인증 헤더는 이 표를 읽고 키 표시는 provider 이름과 무관하다. `cmd/theora`의 `providerPresets` 생성자 표는 각 ID를 Options 생성자와 짝짓고 `providerOptions`가 이를 조회한다. auth 파일 목록과 CLI·콘솔 로그인 허용, 콘솔 키 허용은 `codex.Providers`에서 파생한다. `core/config.Providers`는 import 경계를 위해 허용 이름만 따로 두며 표와 같은 목록을 유지한다. Responses/Messages/Chat Completions 키 provider 추가는 Options 함수 + 표 항목 + cmd 생성자 대응 한 줄 + 설정 이름으로 한다. Options는 URL·ModelsURL·QuotaURL과 Encode·Decode·Headers·Limit·QuotaFromHeaders·Quota(조회 파서)·Reject(HTTP 거부 해석)를 정한다. 새 Responses 키 preset은 Coral처럼 최종 reasoning을 버려 출처 판정 밖에 둔다. OAuth 로그인·갱신·프로필·이메일·필수 자격 필드, reasoning 출처, Claude workspace·키 quota 미조회, Codex credits 표시·카탈로그·service_tier는 각 preset 규칙으로 남는다.

**자격 파일.** 프로젝트의 설정 디렉터리(`project.settings`가 있으면 그 값, 없으면 `.theora/config`, [§11.1](11-config.md))의 `<provider>-auth.json`과 `<provider>-auth-<n>.json`(n ≥ 2)을 0600 임시 파일에 쓴 뒤 rename한다. 계정 key는 각각 `<provider>`, `<provider>-<n>`이다. OAuth 필드는 `provider`, `access_token`, `refresh_token`, `expires_at`(RFC3339), 선택 `id_token`·`account_id`·`email`·`user_agent`다. provider가 빈 파일은 codex로 읽는다. OAuth는 access·refresh·만료가 필요하고 Codex는 account id, Claude는 User-Agent도 필요하다. 표에서 Key인 provider의 API 키 파일에는 OAuth 필드 없이 api_key를 쓸 수 있다. 표에 없는 provider는 LoadAuth와 Reload 모두 파일을 읽을 때 ErrAuthFileInvalid로 거부한다. 비밀 비노출은 [§13](13-security.md)을 따른다.

**PKCE.** `theora login --provider codex|claude`는 verifier와 state를 각각 32바이트 난수 base64url로 만들고 SHA-256/S256 challenge를 보낸다. URL을 출력하며 브라우저를 자동 실행하지 않는다. callback의 state 불일치·provider error·code 누락을 구분해 실패시키며 전체 제한은 5분이다. 다른 callback 경로는 404다.

| 항목 | Codex | Claude |
| --- | --- | --- |
| authorize | `https://auth.openai.com/oauth/authorize` | `https://claude.com/cai/oauth/authorize` |
| client id | `app_EMoamEEZ73f0CkXaXp7hrann` | `9d1c250a-e61b-44d9-88ed-5944d1962f5e` |
| listen / redirect | `127.0.0.1:1455` / `http://localhost:1455/auth/callback` | `127.0.0.1:0` / `http://localhost:<할당 포트>/callback` |
| scope | `openid profile email offline_access api.connectors.read api.connectors.invoke` | `org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload` |
| 추가 authorize 값 | `id_token_add_organizations=true`, `codex_cli_simplified_flow=true`, `originator=codex_cli_rs` | `code=true` |
| code 교환 | token URL로 form POST | token URL로 JSON POST(state 포함) |
| 성공 callback | 완료 HTML | `https://platform.claude.com/oauth/code/success?app=claude-code`로 302 |

둘 다 `response_type=code`, client id, redirect URI, scope, challenge, state를 보낸다. 교환에는 `grant_type=authorization_code`, code, redirect URI, client id, verifier를 보낸다. Codex의 고정 포트는 등록된 redirect에 맞추며 점유돼 있으면 포트를 비우라는 오류로 끝낸다. Codex account id는 id token(없으면 access token) payload의 `https://api.openai.com/auth` 객체 안 `chatgpt_account_id`에서 추출하고 없으면 실패한다. Claude는 교환 응답 `account.uuid`·`account.email_address`를 쓴다. JWT는 값 추출용으로만 읽고 서명을 검증하지 않는다.

**xAI device flow.** `theora login --provider xai`는 `https://auth.x.ai/oauth2/device/code`에 client id `b1a00492-073a-47ea-816f-4c329264a828`, scope `openid profile email offline_access grok-cli:access api:access`를 form POST한다. 받은 `verification_uri_complete`와 `user_code`를 표시하고 token URL에 device grant를 보낸다. polling 간격은 최소 5초, `authorization_pending`은 계속, `slow_down`은 5초씩 늘린다. `access_denied`·`expired_token`은 별도 오류이며 expires_in 누락 시 10분 제한이다. account id는 id token의 `sub`, 이메일은 `email`에서 추출한다. 콘솔 로그인도 같은 경로를 쓰고 URL·코드를 반환한다.

**refresh.** OAuth 요청·조회 전에 만료 60초 이내면 갱신하며, 아직 갱신하지 않은 요청의 401에는 한 번 갱신해 다시 보낸다. `grant_type=refresh_token`, refresh token, client id를 아래로 보낸다. 응답에 refresh/id token이 없으면 기존 값을 유지하고 expires_in 누락은 3600초로 읽는다.

| provider | token URL | 형식·추가 헤더 |
| --- | --- | --- |
| codex | `https://auth.openai.com/oauth/token` | JSON, 위 client id |
| claude | `https://platform.claude.com/v1/oauth/token` | JSON, 위 client id, 자격의 `User-Agent` |
| xai | `https://auth.x.ai/oauth2/token` | form, 위 client id, `Accept: application/json` |

refresh·Reload·UA 저장은 계정당 공유 `Auth`의 mutex로 직렬화한다. 교환은 그 인증 파일 옆 잠금 파일(`<auth 파일>.lock`)의 OS 배타 잠금(`codex.LockFile`)을 쥔 채 한다. 그래서 같은 파일을 쓰는 여러 프로세스가 동시에 갱신해도 교환은 한 번이고, 잠금 파일은 남기되 잠금은 죽은 프로세스와 함께 OS가 푼다. 잠금 안에서 자격 파일을 다시 읽어 access token이 이 요청이 보낸 것과 다르면 그것을 채택하고 교환하지 않는다. refresh token을 돌려주지 않는 provider는 갱신 뒤에도 refresh token이 같으므로 refresh token이 아니라 access token으로 앞선 갱신을 알아본다. 채택·교환·저장은 모두 같은 잠금 안에서 한다. 잠금을 바로 얻지 못하면 100ms마다 다시 시도하고 그 요청의 ctx가 끝나면 교환 없이 ctx 오류다. 연결 해제한 파일을 refresh가 다시 만들지 않게 하는 검사이며 확인과 rename 사이까지 프로세스 간 원자성을 보장하지는 않는다. 교환의 연결 실패·5xx도 현재 인증 교환에서는 `ErrProviderRejected`다. 모델 요청의 일시 장애와 구분한다.

UI의 모델 조회는 `NoRefresh`를 써서 만료·401에 `ErrTokenExpired`로 끝낸다. UI는 토큰을 갱신하지 않는다. 엔진 실행 중 모델 조회가 이 오류를 받으면 quota 신호로 엔진에 갱신을 요청하고 자격 변경을 최대 10초 기다려 한 번 다시 조회할 수 있다.

**API 키.** 키 자격은 표에서 Key인 `provider`와 `api_key`이며 `workspace_id`는 Claude에만 유효하다. KeyOnly인 provider는 키가 필수다. OAuth 토큰·만료·UA는 필요 없고 refresh·expires 값은 키 검증에 쓰지 않는다. Key가 아닌 provider의 키 또는 access token과의 동시는 거부한다. 인증 헤더는 표의 KeyHeader(비면 Authorization: Bearer)를 쓰고 workspace는 키 요청에만 보낸다. Claude 키의 빈 User-Agent는 Claude Options.Headers가 지정한다. `IsAPIKey`는 provider와 관계없이 api_key 유무를 본다. 키 계정은 만료 갱신·구독 창·프로필·CLI 버전 조회를 하지 않는다. 모델 요청과 조회의 401은 `NoRefresh`보다 먼저 `ErrProviderRejected{Status:401, Body:"<provider> API key rejected"}`로 끝낸다. Claude 인증은 Bearer 대신 `x-api-key`이며 `anthropic-version`을 보내고 OAuth beta·CLI UA는 보내지 않는다. workspace id가 있으면 등록 확인·모델 목록·Messages에 `anthropic-workspace-id`를 보낸다. 조직 범위 키에는 Console의 `wrkspc_…` 값을 지정할 수 있다. Coral·Hive는 `Authorization: Bearer <api_key>`만 인증에 쓰며 x-api-key·workspace·Codex 전용 헤더·빈 User-Agent를 지정하지 않는다.

콘솔 `/provider/key`는 표에서 Key인 provider만 받고 키 앞뒤 공백을 제거하고 20–512 rune·내부 공백 없음, Claude workspace id는 `wrkspc_[A-Za-z0-9]+`인지 검사한다. 다른 provider에는 workspace 필드 자체를 허용하지 않는다. 키 확인은 생성자 표의 Options와 공용 Client.CheckAccess로 모델 목록 조회와 같은 요청을 보낸다(10초, redirect 금지). Claude는 `GET https://api.anthropic.com/v1/models?limit=100`이며 Accept: application/json과 빈 User-Agent를 포함해 ListedModels와 같은 인증·Options 헤더를 쓴다. Hive는 `GET https://api-cdn.thehive.ai/api/v3/models`로 확인한다. HTTP 200이면 본문과 무관하게 계정을 더한다. 중복은 키와 workspace id 쌍으로 판정한다. 키 표시 이름은 provider 이름과 무관하게 이메일 → account id → `API 키 …<끝 4자>`(20자 미만은 key) 순이며 응답에 키 전체를 내보내지 않는다.

`Client.CheckAccess`는 prepareAuth 뒤 ModelsURL에 GET 한 번으로 접근을 확인한다. 200은 본문과 무관하게 성공이고 201·204·401·302 등 그 밖의 상태는 64KiB까지 읽고 비밀을 가린 ErrProviderRejected(Status·Body)다. 연결 실패는 ErrProviderUnavailable이며 401 갱신·재시도·redirect는 하지 않는다.

**CLI User-Agent.** 버전 표에는 Claude만 있다: `anthropics/claude-code`, tag 접두 `v`, 바닥 `2.1.292`, 형식 `claude-cli/<버전> (external, cli)`. 로그인 때 GitHub 최신과 바닥 중 큰 값을 쓰고 실패하면 바닥으로 로그인한다. 엔진은 해당 계정 파일의 첫 요청과 이후 24시간마다 `LatestCLIVersion`을 부른다(확인 시각은 계정별 메모리). 현재보다 높을 때만 저장하며 실패는 INFO `CLI version check failed`이고 지금 UA를 쓴다. 버전 조회는 인증 없는 `GET https://api.github.com/repos/<repo>/releases/latest`(10초, 64KiB)이고 접두 제거 뒤 숫자 세 부분만 받는다. Codex·xAI와 키 계정은 이 조회를 하지 않는다.

근거 구현: [인증](../../../core/codex/auth.go), [PKCE 설정](../../../core/codex/login_profile.go), [로그인](../../../core/codex/login.go), [device](../../../core/codex/device.go), [CLI 버전](../../../core/codex/cli_version.go), [키 등록](../../../cmd/theora/console_provider.go), [계정 요청·UA](../../../cmd/theora/run.go).

### 8.2 요청·응답과 짧은 재시도

`codex.Client`가 인증·transport·재시도·SSE 프레임·비밀 제거를 공통 처리하고 `Options`의 Encode·Decode·Headers·Limit·QuotaFromHeaders·Quota·Reject hook으로 프로토콜을 정한다. 각 요청은 전체 Items를 보내므로 대화의 정본은 서버 세션이 아니다. fallback과 observer는 요청 JSON에서 제외한다. 원문 기록·예산은 [§7](07-agent.md), 비밀 제거는 [§13](13-security.md)을 따른다.

**Responses.** Codex는 `POST https://chatgpt.com/backend-api/codex/responses`, xAI는 `POST https://api.x.ai/v1/responses`, Coral은 `POST https://inference.coralbricks.ai/v1/responses`다. Coral은 추가 헤더나 헤더 한도 해석이 없다. 공통 헤더는 인증, `Content-Type: application/json`, `Accept: text/event-stream`이다. Codex는 현재 자격의 `ChatGPT-Account-ID`, `OpenAI-Beta: responses=experimental`, `Originator: codex_cli_rs`, `User-Agent: codex_cli_rs`, `session_id: <cache id>`도 보낸다.

본문에는 model, instructions, input, function tools(`strict:false`), `parallel_tool_calls:true`, `prompt_cache_key`, reasoning(`effort`, `summary:auto`), `store:false`, `stream:true`를 둔다. `CacheTTL`은 요청 구조체에만 있고 이 본문에는 넣지 않는다. Codex는 `tool_choice:auto`, `include:[reasoning.encrypted_content]`를 보내며 xAI·Coral은 include를 빼고 tools가 있을 때만 tool_choice를 보낸다. Codex의 선택 service_tier는 §8.3대로 보낸다. OutputSchema가 있으면 모든 Responses provider가 `text.format={type:json_schema,name:output,schema:<값>,strict:true}`를 더한다.

CacheKey가 있으면 cache id로, 없으면 RunID를 쓴다. `session_id`와 `prompt_cache_key`가 같은 값이다. attempt run은 `<goal>/<task>/a<n>/<role>`, Maestro는 `<goal>/<task>/maestro`, 브리핑은 `briefing:<id>`, 설계 대화는 `design-chat:<chat>`이므로 같은 대화·역할의 후속 요청이 캐시 라우팅을 유지한다.

`Request.CacheTTL`은 provider가 정하는 프롬프트 캐시 시간이다. 모든 provider 요청이 지나는 `fileProvider.Complete`가 계정·모델을 고른 뒤 보낼 provider가 claude이면 현재 설정 값(빈 값은 `1h`)을 요청에 붙이고 성공 응답의 `CacheTTL`에 같은 값을 남긴다. 다른 provider는 요청·응답 모두 빈 값이며 그 본문은 바뀌지 않는다. 비교 명령처럼 설정을 한 번 읽는 경로는 시작 때 값을 쓰고, 설정 다시 읽기는 열린 run의 다음 Claude 요청부터 적용한다(§11.6).

Items 변환은 message의 `input_text`/`output_text`, function_call의 call_id·name·arguments, function_call_output의 call_id·output이다. user 이미지 part는 `input_image`와 `data:<mime>;base64,<data>` URL이다. reasoning Raw는 encrypted_content를 포함해 그대로 싣되 전송 대상 필터는 §8.4를 따른다.

SSE는 event/data 프레임을 읽고 event가 없으면 data.type으로 판정한다. `response.output_item.done`은 item, `response.completed`는 status·usage, `response.failed`는 error.code·message, `response.incomplete`는 불완전 종료다. 그 밖은 무시한다. 종료 이벤트 없는 EOF·읽기 끊김은 `ErrStreamBroken`으로 아래 재시도에 들어간다.

**Claude Messages.** `POST https://api.anthropic.com/v1/messages`에 OAuth는 `anthropic-version: 2023-06-01`, `anthropic-beta: oauth-2025-04-20,claude-code-20250219`, 자격의 `User-Agent`, `x-app: cli`를 보낸다. 키 계정의 헤더는 §8.1과 같다. 본문은 model, `max_tokens:64000`, stream, system, messages, tools(input_schema), `thinking:{type:adaptive,display:summarized}`다. effort가 있으면 `output_config.effort`를, OutputSchema가 있으면 `output_config.format={type:json_schema,schema:<값>}`을 더한다(둘 다 없으면 output_config 키가 없다). 첫 system은 `You are Claude Code, Anthropic's official CLI for Claude.`이며 instructions가 있을 때만 둘째 text block을 둔다. 빈 instructions에 cache_control을 붙여 요청이 거부되는 일을 피한다.

message는 text, function_call은 assistant tool_use, 결과는 user tool_result, reasoning은 assistant Raw block으로 바꾼다. tool arguments가 JSON object가 아니면 `{}`다. 같은 role의 연속 Items는 합치고 user의 tool_result를 text보다 먼저 둬 Messages의 교대·결과 순서를 지킨다. user 이미지는 `image.source={type:base64,media_type:<mime>,data:<base64>}`다. instructions block·첫 packet block·마지막 message의 마지막 block에 ephemeral cache_control을 두며 ttl은 `Request.CacheTTL`이다(빈 값은 `1h`). 한 요청 안에서 TTL이 하나이므로 긴 TTL이 앞에 와야 한다는 규칙과 부딪히지 않는다. packet 표시는 role 병합 전에 붙여 checkpoint와 합쳐도 경계를 유지한다. CacheTTL은 Responses 본문에 넣지 않으므로 Codex·xAI·Coral 본문은 바뀌지 않는다.

Messages SSE는 message_start·content_block_start/delta/stop·message_delta·message_stop·error를 처리한다. text→assistant message, tool_use→function_call, thinking(서명 포함)·redacted_thinking→reasoning Raw다. 서명 없는 미완성 thinking은 다시 보낼 수 없어 버린다. end_turn·tool_use·stop_sequence는 completed, max_tokens는 incomplete, refusal은 failed다. `overloaded_error`·`api_error` 이벤트는 `ErrProviderUnavailable`로 반환하며 다른 error 이벤트는 failed 응답이다. 종료 없는 스트림은 공통 broken 재시도다. Usage.Input은 input+cache_read+cache_creation, CachedInput은 cache_read, Output은 output이며 뒤 usage 필드가 앞의 같은 필드를 덮는다.

**transport와 재시도.** 전체 HTTP timeout 대신 ctx 취소를 사용하고 응답 헤더 대기 60초·기본 idle read 120초, redirect 금지, 환경 proxy를 쓴다. 연결 실패·408·429·5xx·Responses failed code `server_is_overloaded`/`server_error`·broken stream은 같은 본문을 최대 5회 다시 보낸다. 지수 대기는 2·4·8·16·32초, broken 이외는 Retry-After가 있으면 최대 120초로 쓴다. ctx 취소는 대기·재전송 없이 끝낸다. 과부하 failed와 broken의 부분 Items·Usage는 버린다. 부분 tool을 agent에 전달하지 않아 재전송이 도구 중복 실행으로 이어지지 않는다. broken 재시도는 INFO `model stream broken; retrying`에 run·try·delay·scrub한 cause를 남기며 최종 오류는 `ErrProviderUnavailable`이고 broken sentinel을 감싸지 않는다. Claude의 overloaded/api_error 이벤트는 Responses failed 응답이 아니라 Decode 오류이므로 이 짧은 재시도 없이 호출자에게 돌아간다.

429는 본문을 64KiB까지 읽어 Limit hook에 넘기고 실제 헤더 한도도 읽는다. hook 오류 또는 100% 이상 창이면 재시도하지 않는다. Codex `usage_limit_reached`는 `ErrQuotaReached`, `usage_not_included`는 거부다. Claude 지출 한도 429(`error.details.error_code=enforced_spend_limit_reached`)는 `ErrCreditExhausted`다. Coral `error.code=insufficient_credits`도 `ErrCreditExhausted`이며 재시도하지 않는다. xAI hook은 없다. 그 밖의 429(Hive 및 Coral rate_limit_exceeded·concurrency_limit 포함)는 위 재시도를 유지하고 한도에 닿으면 `ErrProviderUnavailable`이다(계정 소진 오류로 바꾸지 않는다). 429의 provider 한도 헤더는 비밀을 가려 INFO에 남긴다. 2xx·429에서 읽은 Quota는 창 라벨·필드별로 누적해 성공·오류 모두 Response.Quota에 돌려준다.

다른 HTTP 거부는 먼저 비밀을 가린 message를 만들고 Options.Reject(status, raw, message)에 맡긴다. 훅은 원문 raw로 판별하되 오류 본문에는 message만 넣는다. 훅이 없거나 nil을 반환하면 공용 규칙은 HTTP 400의 `model is not supported`→`ErrModelUnsupported`, 나머지는 `ErrProviderRejected{Status,Body:message}`다. Claude Reject는 HTTP 400의 `prompt is too long`을 errors.Is가 유지되는 `ErrContextOverflow (HTTP 400): <가린 본문>`으로, `credit balance is too low` 또는 JSON error.message가 `You have reached your specified`로 시작하면 `ErrCreditExhausted`로 읽는다. Coral Reject는 HTTP 404의 원문 JSON error.code가 `model_not_accepted` 또는 `model_retired`이면 `ErrModelUnsupported{Status:404}`를 반환하고 다른 404는 공용 거부로 넘긴다. Hive Reject는 HTTP 405 Out of Balance를 `ErrCreditExhausted{Status:405, Body:<가린 본문>}`로 반환하며 재시도하지 않는다. 다른 상태는 공용 규칙을 따른다. 크레딧 오류는 API 키 계정에만 한정하지 않는다. `ErrModelUnsupported`·`ErrCreditExhausted`·`ErrQuotaReached`·`ErrAccountExhausted`는 모두 `ErrProviderUnavailable`로 unwrap되며 거부와 구분한다.

**observer.** Request.Observer는 공유 Client에 저장하지 않는 요청별 동기 callback이다. 실제 HTTP 전송 직전 begin, 공개 text·생각 요약·tool arguments 조각에 append, 실패한 시도의 미리보기에 invalidate를 보낸다. invalidation은 backoff·다음 대상보다 먼저이고 completed에는 없다. 소비자는 begin마다 내부 시도 번호를 올린다. Target은 실제 provider/model/account, Item·Part는 output/content index이며 ItemID만으로 시도를 식별하지 않는다. tool 조각에 알려진 Name·CallID도 싣는다. Claude는 block index를 Item, Part=0으로 쓰고 text 초기값·delta와 tool JSON delta를 보낸다. Claude의 thinking 초기값·요약 delta와 Responses의 reasoning summary delta는 `summary` 조각으로 보낸다. Responses 요약의 Item·Part·ItemID는 output_index·summary_index·item_id다. signature·redacted_thinking·encrypted_content와 그 밖의 reasoning 이벤트는 보내지 않는다. 요약 이벤트가 없는 모델도 오류가 아니다. 미리보기는 완성 Items·Usage·Tried나 tool 실행을 대신하지 않는다. callback 실패는 Cause를 provider 분류로 unwrap하지 않는 `ErrStreamObserver`이며 부분 Items·HTTP 재시도·계정 전환 없이 반환한다. nil observer는 최종 결과를 바꾸지 않는다.

**Chat Completions.** Hive는 `POST https://api-cdn.thehive.ai/api/v3/chat/completions`를 쓰며 인증 외 추가 헤더·헤더 한도 해석은 없다. `core/codex`의 `completionsBody`·`decodeCompletions`가 Chat Completions OpenAI 호환 body와 SSE를 같은 Encode·Decode hook 계약으로 옮긴다. 본문에는 model, `stream:true`, `stream_options:{include_usage:true}`, messages를 둔다. tools가 있을 때만 `tools:[{type:function,function:{name,description,parameters}}]`·`tool_choice:auto`·`parallel_tool_calls:true`를 넣고, Effort가 비어 있지 않을 때만 `reasoning_effort`, OutputSchema가 있을 때만 `response_format:{type:json_schema,json_schema:{name:output,schema:<값>,strict:true}}`를 넣는다. `prompt_cache_key`·`CacheTTL`·service_tier·include는 넣지 않는다.

messages 변환. Instructions가 있으면 첫 `{role:system,content:<instructions>}`다. user message는 이미지가 없으면 `content:<text>`, 있으면 text part와 `image_url.url="data:<mime>;base64,<data>"` part의 배열이다. 연속한 assistant message와 function_call은 하나의 assistant message로 합쳐 텍스트를 `content`에 이어 붙이고(없으면 content 키를 뺀다) 호출을 순서대로 `tool_calls:[{id:<call_id>,type:function,function:{name,arguments}}]`에 둔다. function_call_output은 `{role:tool,tool_call_id:<call_id>,content:<output>}`이다. tool_calls가 있는 assistant message 뒤부터 다음 assistant message 전까지의 묶음에서 tool message를 user message보다 먼저 두며, 각 종류 안의 순서는 유지한다. Chat Completions는 tool 결과가 바로 앞 assistant의 tool_calls에 이어져야 하기 때문이다. reasoning은 보내지 않고 그 밖의 Kind는 `unsupported request item kind` 오류다.

Chat Completions SSE는 event 이름 없는 `data:` frame을 읽으며 `[DONE]`이 종료다. `[DONE]` 전에 finish_reason을 하나도 받지 못했으면 종료 없는 스트림이므로 `ErrStreamBroken`이고 공통 broken 재시도로 간다. JSON이 아닌 frame은 `invalid Chat Completions chunk JSON`을 감싼 `ErrProviderUnavailable`, `error.message`가 있는 chunk는 Status failed·Error·ErrorCode를 채운 종료다. `choices[0].delta`는 content를 이어 붙이고, reasoning_content·reasoning은 observer에만 `summary` 조각으로 보내며, tool_calls는 index별로 id·function.name과 arguments를 모은다. finish_reason `stop`·`tool_calls`는 completed, `length`는 incomplete, `content_filter`는 failed(Error `content_filter`)다. usage chunk는 `Usage{Input:prompt_tokens, Output:completion_tokens, CachedInput:prompt_tokens_details.cached_tokens}`이며 없는 필드는 0이다. Items는 본문이 비어 있지 않으면 assistant message, 이어서 tool index 오름차순의 function_call(빈 arguments는 `{}`)이다. observer 조각은 Item이 생각 0, 본문 1, tool 호출 `2+index`이고 tool 조각에 ItemID·CallID·Name을 싣는다. observer 오류는 `ErrStreamObserver`로 감싸며 시도 경계는 지금처럼 Client가 보낸다.

근거 구현: [공통 Client](../../../core/codex/client.go), [요청·이미지](../../../core/codex/types.go), [Chat Completions 요청](../../../core/codex/completions.go)·[응답](../../../core/codex/completions_stream.go), [transport](../../../core/codex/transport.go), [한도 오류](../../../core/codex/limit.go), [Claude encode](../../../core/claude/encode.go)·[decode](../../../core/claude/decode.go), [진행 경계](../../../core/codex/stream_progress.go).

### 8.3 모델 카탈로그와 capability

모델 이름·effort의 실제 수용 여부는 계정과 provider가 결정한다. 설정은 provider·필수 값·중복·service_tier의 provider 경계만 검사하며 모델/effort 지원표를 하드코딩해 요청을 막지 않는다. 역할 목록과 창 해석은 [§11](11-config.md)을 따른다.

- Codex `CatalogModels`는 `GET https://chatgpt.com/backend-api/codex/models?client_version=0.159.0` 한 번에서 models[].slug·max_context_window·supported_reasoning_levels·service_tiers를 읽는다. `Catalog`는 양수 창만 반환한다. `context_window`가 아니라 최대 창을 쓴다.
- Claude `https://api.anthropic.com/v1/models?limit=100`, xAI `https://api.x.ai/v1/models`, Coral `https://inference.coralbricks.ai/v1/models`, Hive `https://api-cdn.thehive.ai/api/v3/models`의 `data[].id`를 `ListedModels`가 읽는다. 창은 max_input_tokens 필드가 있으면 그것, 없으면 context_length다. `ModelWindows`도 같은 창 규칙을 쓰며 창이 0인 id도 남긴다. GET은 인증·401 규칙은 공유하지만 모델 POST의 지수 재시도는 하지 않는다.
- 기존 supported_reasoning_levels 필드가 없으면 Claude의 capabilities.effort에서 supported:false는 빈 목록, 단계별 supported:true만 지원으로 읽고 xAI의 capabilities.reasoning_effort 배열도 읽는다. supported_reasoning_levels와 capabilities가 모두 없으면 Coral의 reasoning.supported_efforts 문자열 배열을 읽고 reasoning.disable이 존재하며 null이 아니면 none을 더한다. 배열 누락·null·형식 오류는 미확인이다. 표시용 reasoning_efforts는 확인된 `none, low, medium, high, xhigh, max`만 이 순서로 중복 제거한다. provider 목록이 광고해도 요청 API가 거부하는 `ultra`는 제외한다. service_tiers는 실제 id·name·description을 남긴다. metadata 누락·null·형식 오류는 nil(미확인), 명시적 빈 배열은 빈 slice(지원 없음)다. 선택 capability 오류가 창 조회를 실패시키지는 않으며 HTTP/auth/JSON 실패는 오류다. provider·모델 이름으로 capability를 추정하지 않는다.
- service_tier의 빈 값·`default`는 Fast 끔이며 요청 키를 생략한다. 그 밖은 Codex에만 허용하고 값을 그대로 보낸다. Fast 등급 id는 `priority`이며 `fast`는 Codex가 거부한다. 응답의 tier 표시만으로 적용 여부를 판단하지 않는다. metadata는 표시용이며 미확인을 이유로 저장된 effort/tier를 지우거나 정상 요청을 차단하지 않는다.
- **창·강도 측정.** 목록이 창이나 지원 강도를 주지 않는 provider는 `Client.MeasureWindow(ctx, model) (int, error)`로 창을, `Client.MeasureEfforts(ctx, model) ([]string, error)`로 지원 강도를 잰다. 둘 다 `Client.Probe(ctx, model, prompt, maxOutput, effort)`를 쓴다: preset의 `Encode`로 본문을 만들고(요청의 출력 상한 `Request.MaxOutputTokens`를 Chat Completions encoder는 `max_tokens`, Responses encoder는 `max_output_tokens`로 싣고, 0이면 싣지 않는다), 공용 `send`로 보내고 `readResponse`로 읽는다. 모델 POST의 지수 재시도는 하지 않는다. 판정은 넷이다. **수용**은 HTTP 200이고 `readResponse`가 오류 없이 돌아왔으며 끝 상태가 `completed`·`incomplete`인 것이다(`failed`는 실패다). **창 초과**는 400 거부이고 JSON `message`(또는 `error.message`)를 소문자로 바꿔 `context length`·`context window`·`maximum context`·`reduce the length` 중 하나를 포함한 것이다. 본문의 다른 필드에 같은 문구가 있어도 창 초과가 아니다. **거부**는 그 밖의 400(요청 값을 받지 않음)이다. 그 밖(401·403·405·429·500, 네트워크 오류, 취소, Decode 오류, `failed`)은 **실패**이며 비밀을 가린다. 창은 짧은 입력 `hi`·출력 상한 1의 수용(그 응답의 `Usage.Input`이 p)과 상한 4,194,304의 창 초과 사이를 이분 탐색해 수용되는 가장 큰 상한 n을 찾고 창은 `p + n`이다(요청은 25회 이하). 창 초과가 아닌 거부·실패를 만나면 숫자 없이 실패이므로, 창 초과를 일반 500으로 답하는 모델(지금의 Hive glm)은 측정하지 않고 사람이 적는다. 강도는 `low`·`medium`·`high`·`xhigh`·`max`를 하나씩 `Effort`에 넣어 `hi`·출력 상한 1로 보내고, 수용된 값만 목록에 넣으며 거부(400)된 값은 뺀다. 하나라도 실패하면 강도 측정 전체가 실패이고(일시 장애로 목록이 줄지 않게), 다섯 모두 거부되어도 빈 목록이 아니라 실패다(요청은 5회 이하).

콘솔은 `/api/settings/models`에서 provider마다 10초 상한·NoRefresh로 차례 조회하고 `{id,provider_tokens,context_tokens,listed,reasoning_efforts,service_tiers}` 항목과 provider별 `status.ok/error`를 낸다. `provider_tokens`는 그 provider의 이번 조회가 준 양수 창이며 조회 실패·목록에 없는 id·창 생략은 모두 0이다. `context_tokens`는 그 provider만으로 정한 표시용 해석값으로 저장 능력·그 provider의 마지막 성공 창·내장 표 순이며 다른 provider의 같은 id 창을 섞지 않는다. 화면은 `provider_tokens`로만 provider가 창을 줬는지 판단하고 `context_tokens`를 저장 값으로 쓰지 않는다. 설정에만 있는 모델도 listed=false로 남긴다. 이 조회는 설정 Role·모델 탭에서 목록을 고를 때만 쓴다. 콘솔 쓰기 `/settings/models/measure` `{provider, model, window, efforts}`는 불리언으로 요청한 항목만 그 provider의 첫 계정으로 재어 `{context_tokens, reasoning_efforts, window_error, efforts_error}`를 돌려주고 설정 파일은 쓰지 않는다. 창과 강도는 따로 재고 하나가 실패해도 다른 하나는 돌려주며 실패한 항목은 숫자·목록 대신 오류 문구다. 측정은 서버에서 한 번에 하나이고(뒤 요청은 앞 측정이 끝날 때까지 기다리되, 기다리는 요청이 취소되면 그 요청만 측정 없이 끝난다) 측정 하나는 2분 상한이며 요청 취소가 측정까지 전달된다. 측정 요청도 console 읽기이므로 NoRefresh로 보내며 만료된 토큰은 측정 오류다(갱신은 엔진 소유). provider를 모르거나 그 provider의 계정이 없거나 잴 항목을 하나도 고르지 않았으면 요청 없이 400이다. `/api/settings`의 models·models_shown은 `models.shown`·`models.capabilities` 저장값만 읽으며 역할 모델이나 메모리의 provider 목록을 합치지 않는다(프로필 조회는 §8.5). 대화·비교의 후보와 서버 입력 검증도 저장값만 쓰므로 provider 연결 실패에 의존하지 않는다. provider별 마지막 성공 창은 메모리에 보관하고 성공한 빈 카탈로그도 받은 것으로 센다. 실패하면 창은 유지하지만 현재 연결의 listed·capability는 지우고 `capability_lookup_failed`로 구별한다. 새 성공 응답에 metadata가 없어도 이전 tier를 되살리지 않는다. 보일 모델 저장은 조회 실패 항목이나 실패한 provider의 능력을 `/api/settings` 또는 직전 성공 저장의 값으로 유지하고, 창·지원 강도 모두 provider가 준 값·사용자가 적은 값·저장 값 순으로 정한다. 성공 응답이 metadata를 빠뜨려도 저장된 창·강도를 0·null로 낮추지 않는다. 역할 저장도 provider를 조회하지 않고 저장된 능력의 창·이미 받은 provider별 카탈로그 창·ResolveContextTokens의 코드 표 순서로 창을 검증하며, 역할 항목에는 창 필드를 두지 않는다. 설정 화면의 `측정`은 그 모델의 편집 팝오버에 드러난 빠진 항목만 `window`·`efforts`로 요청해 돌아온 값만 사람이 적은 편집값처럼 저장 큐에 싣고, 오류 문구는 그 항목의 입력을 막지 않는다. 화면의 선택·표시는 [§18](18-console.md)을 따른다.

근거 구현: [카탈로그](../../../core/codex/catalog.go), [모델 창 조회](../../../core/codex/query.go), [콘솔 목록·보관](../../../cmd/theora/console_settings.go).

### 8.4 계정 순서와 모델 사슬

**계정 추가·삭제.** Coral·Hive는 콘솔 API 키로만 연결하고 계정 행의 `키 삭제`로 지운다. CLI login·logout은 표에서 Login인 provider만 받는다. 로그인 결과는 `login-<난수>.tmp`(0600)에 먼저 쓴다. 같은 provider의 비어 있지 않은 account id 또는 이메일이 같으면 중복으로 실패한다(API 키는 §8.1의 쌍 비교). auth 파일·`.used` 표시 번호의 최댓값+1을 택하고 표시를 O_CREATE|O_EXCL로 확보한 뒤 auth 이름으로 rename하고 순서 맨 뒤에 더한다. 번호 충돌은 다음 번호로 간다. 실패한 임시 파일은 지운다. 같은 계정의 동시 로그인 사이 중복 검사는 프로세스 간 transaction이 아니다.

`theora logout --provider <p> [--account <key>]`(기본 key는 p)는 먼저 그 번호의 `.used` 표시를 남기고 그 auth 파일만 지워 목록에서 뺀다. provider revoke는 하지 않는다. key를 다시 쓰지 않으므로 삭제한 계정의 늦은 요청 결과·사용량·메모리 상태가 새 계정에 붙지 않는다.

**순서.** 설정 디렉터리의 `accounts.json`(0600, temp+rename)은 provider별 계정 key 배열이다. 파일/해당 provider 키가 없으면 파일 번호순, 목록에 없는 auth 파일은 번호순으로 뒤에 붙이고 파일이 없는 key는 건너뛴다. 잘못된 형식은 WARN 후 파일 없음처럼 읽는다. fileProvider는 순서 파일의 mtime이 바뀔 때 다시 파싱하고 auth 추가·삭제는 다음 요청에 반영한다. 쓰기는 프로세스 간 잠금이 없어 뒤 쓰기가 이긴다. 순서만 되돌아갈 수 있고 목록 밖 auth 파일을 뒤에 붙이므로 계정 자체를 잃지는 않는다. UI 순서 변경은 현재 key 집합의 순열만 받는다.

**선택.** fileProvider는 자식 수명 동안 계정 key당 `{path,mtime,Auth,Client}`를 유지하고 mtime 변경은 같은 Auth.Reload로 받는다. 순서·상태는 provider mutex, 객체 생성·Reload는 계정 mutex로 직렬화하며 모델·조회·UA I/O는 provider mutex 밖에서 한다. 요청마다 역할 목록 첫 항목부터, 각 항목 안에서는 해당 provider 계정 순으로 쓸 수 있는 대상을 찾는다. 항목마다 자기 model·effort·service_tier와 자기창을 보내고 같은 요청을 넘긴다. 고른 대상의 창이 양수이고 요청의 `NeedsWindow`보다 작으면 보내지 않고 `codex.ErrWindowTooSmall`을 돌려주며 다음 대상으로 넘어가지 않는다(사슬 순서가 우선순위다). 앞 항목을 막던 조건이 풀리면 다음 요청은 다시 앞에서 시작한다.

| 결과 | 처리·다음 대상 |
| --- | --- |
| 성공 | 해당 provider의 active 계정으로 기록 |
| 구독 사용량 정지 | §8.5대로 (계정, 모델)만 건너뜀. 계정 상태를 exhausted로 쓰지 않음 |
| 모델 미지원 | 계정 전체 exhausted, 지금+1시간, reason `model_unsupported: <본문>`; 다음 계정·항목 |
| API 크레딧 소진 | 계정 전체 exhausted, 지금+1시간, reason `credit: <본문>`; 다음 계정·항목 |
| 거부·일반 failed | 계정 rejected, 다음 계정·항목. 자식 수명 동안 유지 |
| 창 부족(대상 창 < NeedsWindow) | 보내지 않고 `ErrWindowTooSmall` 반환, 전환 없음 |
| context 초과·모델 요청 일시 장애·ctx 취소·observer 실패·기타 오류 | 그대로 반환, 전환 없음 |

failed 중 `context_length_exceeded`는 전환하지 않고, 사용량 code 세 개는 §8.5대로 처리한다. Responses 과부하 code는 Client가 먼저 재시도한다. 거부·모델 미지원·크레딧 소진은 계정 단위라 뒤의 다른 모델에도 같은 계정을 쓰지 않는다. 구독 사용량은 모델 전용 창이 있어 다른 모델에는 같은 계정을 쓸 수 있다. 겹친 늦은 성공은 rejected나 아직 유효한 credit exhausted를 active로 되돌리지 않는다.

한 Complete에서 거부 등은 계정 단위, 사용량은 (계정, 모델) 단위로 중복 시도를 막는다. 남은 대상이 없고 사용량/소진으로 막힌 대상이 하나라도 있으면 `Response{Tried}`와 `ErrAccountExhausted`다. Until은 대상별 막힘 시각 중 가장 이른 아는 값이며 모르면 zero다. 거부뿐이면 이번 마지막 거부/failed를 반환하고 시도 자체가 없으면 첫 provider의 not logged in 거부다. 전환 전 SSE failed의 provider·model·account·ErrorCode·Usage는 Tried에 남기되 Items는 대화에 넣지 않는다. 마지막이 오류여도 Tried를 돌려준다. 사용량·예산 반영은 §7을 따른다.

`theora run`은 implementer·reviewer·maestro·briefer 각각 목록 provider 중 하나라도 Client를 만들 수 있으면 시작한다. 복원된 `ErrAccountExhausted`도 시작 검사에서는 통과다. 빠진 provider는 INFO `role provider unavailable at start`이며 curator·retro는 이 검사에 넣지 않는다.

**reasoning과 계정 기록.** Coral preset은 decodeProgress의 미리보기 callback은 유지하되 최종 Response.Items에서 reasoning을 버린다. Hive preset의 Chat Completions 디코더도 reasoning을 미리보기에만 보내고 최종 Items에 남기지 않는다. Coral·Hive reasoning의 출처 모양을 추정하지 않아 대화 기록에 남거나 다른 provider로 다시 전송되지 않게 한다. 전송할 Items 사본에는 대상 provider가 만든 reasoning만 남긴다. Raw.type이 thinking/redacted_thinking이면 Claude, reasoning 중 id가 `rs_`+8-4-4-4-12 소문자 hex UUID면 xAI, 나머지 reasoning은 Codex다. 판정 불가 reasoning은 뺀다. 비-reasoning Items와 agent 대화·events는 바꾸지 않는다. provider 왕복·같은 provider의 모델 변경만으로 자기 reasoning을 지우지 않아 앞 모델의 prefix cache를 다시 쓸 수 있다.

CacheKey(없으면 RunID)별로 provider→마지막 계정 `accounts`와 계정이 바뀐 provider의 정렬·중복 없는 `switched_providers`를 기록한다. 기존 계정과 다르거나, 기록은 없는데 해당 provider reasoning이 있으면 출처 계정을 모르므로 그 provider를 전환됨으로 둔다. 전환됨인 Codex·xAI 요청은 자기 reasoning도 빼며 Claude는 계정 전환에도 자기 thinking을 남긴다. compaction delta는 필터만 적용하고 계정 기록은 읽기만 한다. delta에 reasoning이 없다는 것이 본 대화의 계정 출처를 증명하지 않기 때문이다.

**상태 파일.** `.theora/data/accounts.state`(0600, temp+rename)는 `accounts`의 state(active/exhausted/rejected)·until·reason·at과 `cache_keys`의 마지막 account·model·provider별 accounts·switched_providers·at을 담는다. 상태/캐시 기록이 바뀔 때 쓰며 쓸 때 7일 넘은 cache key를 버린다. 자식 시작은 아직 유효한 `model_unsupported: ` 소진과 cache key만 되살린다. rejected·credit 소진·active는 되살리지 않고 사용량은 quotas 표에서 읽는다. accounts가 없는 기록은 switched=true면 Codex·xAI 전환됨, 아니면 model이 있을 때 마지막 account의 provider를 기록하는 방식으로 읽고 다음 쓰기에는 현재 모양으로 쓴다. 쓰기 실패는 WARN이며 요청 결과는 바꾸지 않는다. 전환은 `provider account switch` 또는 `provider model switch` INFO(reason exhausted/rejected/quota, scrub한 사유 최대 200 rune)와 상태 저장·wake로 드러낸다.

근거 구현: [계정 파일·순서](../../../cmd/theora/account_files.go), [등록·삭제](../../../cmd/theora/account_login.go), [선택·결과](../../../cmd/theora/account_switch.go), [상태·reasoning](../../../cmd/theora/account_state.go), [시작 검사](../../../cmd/theora/model_roles.go).

### 8.5 사용량·한도·크레딧·프로필

**사용량.** Input은 캐시 읽기를 포함한 전체 입력, CachedInput은 그중 캐시 읽기, Output은 출력이다. 구독 모델 사용량에는 단가를 붙이지 않는다. run 사용량과 모델별 응답 사용량은 구분하며 모델별 집계는 model_response와 전환 전 Tried를 합친다. `theora usage [goal]`의 Goal/Task 집계는 runs를 사용한다. Jev 요청·입력·출력과 입력 단가로 계산한 추정 비용은 provider 구독과 따로 표시한다. 설정·상한은 §11, 역할과 판정 동작은 [§12](12-roles.md), 저장은 [§5](05-storage.md), CLI 출력은 [§10](10-cli.md)을 따른다.

**Quota.** 계정별 값은 Plan·Credits(잔액 문자열)·CreditState(`usable|none|""`)와 창 목록이다. 창은 Label·UsedPercent·ResetsAt(모르면 zero)·Severity다. 응답 2xx·429의 헤더로 실제 받은 필드만 병합한다. 없는 헤더를 0%로 만들지 않는다. 조회는 Options.QuotaURL 응답을 Options.Quota 파서로 읽으며 URL이 비거나 파서가 nil이면 ErrQuotaUnsupported다. 각 preset이 아래 해석을 소유하고 Claude 조회 파서는 core/claude에 둔다.

**Hive 포털 조회.** API 키 헤더와 고정 URL을 쓰는 공용 조회로는 Hive 잔액을 읽을 수 없다. 잔액은 포털 세션 쿠키로만 인증되고 URL에 조직 id가 들어가기 때문이다. 그래서 `core/codex`의 `HivePortal`(API host의 `PortalCookie` 목록과 조직 id)이 두 요청을 직접 보낸다. `FindOrg`는 `GET {base}/api/organization`의 `data.results`에서 `default`가 참인 조직의 숫자 `id`를, 없으면 조직이 하나일 때 그 `id`를 10진 문자열로 `HivePortal.Org`에 둔다. 여럿인데 기본이 없으면 오류다. `Balance`는 `GET {base}/api/organization/{org}/balance`의 `data.billing_info.balance` 문자열을 숫자로 읽어 Coral과 같은 `$<소수 둘째 자리>` Credits와 양수면 `usable`·아니면 `none`인 CreditState로 만든다. 필드가 없거나 숫자가 아니거나 유한하지 않으면(NaN·Infinity 포함) ErrQuotaFormat이다. 요청은 만료되지 않고 요청 경로가 그 쿠키 Path로 시작하는 쿠키만 `Cookie` 헤더로 싣고 `Accept: application/json`을 보내며 인증 헤더는 보내지 않는다. 응답의 각 `Set-Cookie`는 Domain을 무시하고 이름이 같은 쿠키를 바꾸거나 더하며, `Max-Age`가 양수면 Expires를 그 초 뒤로, 0 또는 음수면 그 쿠키를 빼고, 속성이 없으면 Expires 또는 세션 쿠키다. 두 메서드는 `HivePortal.Cookies`를 제자리에서 바꾼다. 전달받은 client를 고치지 않고 redirect를 따르지 않는 사본으로 보내므로 3xx는 이동하지 않고 그 응답 자체가 아래 거부로 끝나며, 그 응답의 `Set-Cookie`도 반영한다. 요청마다 스스로 15초 상한·64KiB 상한을 걸고, 401·403은 ErrPortalLogin, 그 밖의 비 2xx는 쿠키 값을 가린 ErrProviderRejected, 연결 실패는 ErrProviderUnavailable이다. 오류 본문을 가릴 때 보낸 쿠키 값과 응답 `Set-Cookie`의 값을 함께 넘기므로, 응답이 쿠키를 바꾸거나 지우며 본문에 이전 값을 적어도 비밀이 남지 않는다. 파일 IO는 하지 않는다.

| provider | 응답 헤더 해석 | 수동/거절 뒤 조회 |
| --- | --- | --- |
| Codex | primary/secondary의 `x-codex-<p>-used-percent`와 양수 window-minutes. 300→5h, 10080→1주, 그 밖→시간h. reset-at은 unix 초. plan-type·credits-*도 읽음 | `GET https://chatgpt.com/backend-api/wham/usage`: primary_window·secondary_window, limit_window_seconds·used_percent·reset_at, plan_type·credits |
| Claude | `anthropic-ratelimit-unified-<k>-utilization`×100. 5h→5h, 7d→1주, 7d_oi→1주 · Fable, 모르는 k→`<k> · <요청 모델 id>`. reset·status로 시각·severity | `GET https://api.anthropic.com/api/oauth/usage`: limits의 session→5h, weekly_all→1주, weekly_scoped→1주 · 모델 표시명, percent·resets_at·severity·extra_usage |
| xAI | x-ratelimit limit/remaining requests·tokens 짝으로 사용률, 라벨 요청·토큰, 리셋 zero | `GET https://cli-chat-proxy.grok.com/v1/billing?format=credits`: config.creditUsagePercent(누락=0), currentPeriod.type/end, 주간이면 1주 |
| Coral | 없음 | `GET https://inference.coralbricks.ai/v1/quota`: USD balance 숫자를 `$<소수 둘째 자리>` Credits로 표시, 양수면 usable, 아니면 none. 창 없음. balance 누락·숫자 아님은 ErrQuotaFormat |
| Hive | 없음 | 없음. 잔액 조회 API가 없어 `API 크레딧`만 표시 |

조회는 64KiB 상한·공통 인증을 쓰며 형식 오류는 ErrQuotaFormat이다. 저장 key는 provider 이름이 아닌 계정 key다. 헤더 MergeQuota는 같은 라벨·필드를 덮고 다른 창은 남긴다. plan·credits·CreditState는 비어 있지 않을 때만 바꾸며 실제 변경 때만 observed_at을 바꾼다. 조회 SaveQuota는 plan·credits·windows를 통째로 바꾸고 오류를 비우되 빈 CreditState는 이전 값을 둔다. 조회 실패는 오류·시각만 남기고 마지막 성공 값을 유지한다. 엔진은 같은 값을 메모리에 두고 시작 때 quotas 표를 읽는다. 커밋 변경은 변경 허브로 화면에 전달한다([§18](18-console.md)).

**조회 시점.** 주기 조회는 없다. UI는 한도 표를 읽기만 하고 `/quota/refresh`가 runtime quota 신호와 wake로 자식에게 요청한다. 콘솔은 패널을 열 때와 표시된 창 중 가장 이른 미래 리셋 시각에 한 번 요청한다(패널이 닫혀 있어도, 지난 리셋만 남으면 요청하지 않는다). 꺼진 엔진이면 409다. 자식은 한 번에 조회 작업 하나를 열어 auth 파일이 있는 계정마다 15초 ctx로 차례 조회하고 저장한다. 실행 ctx 취소로 함께 끝나며 종료 때 join한다. 계정의 preset에 QuotaURL이 없으면 건너뛴다. Claude API 키·Hive가 해당하며 조회 오류를 저장하지 않고, Coral 키 계정은 잔액을 조회한다. 콘솔 계정·사용량 행도 같은 판정의 `tracked`를 보내 화면의 조회 대상과 일치시킨다. 자격 파일이 없는 행에는 이 판정이 없으므로 마지막 관측을 계속 표시한다. 사용량 거절 뒤 필요할 때의 즉시 조회는 아래와 같고 엔진의 `다시 확인`은 사용량 조회가 아니다. 모델 후보 만료 때의 신호도 §8.1처럼 이 조회 경로를 쓴다.

**창 적용과 크레딧.** `<기간> · <이름>` 창은 모델 id가 대소문자 무시로 이름을 포함할 때만 적용하고 나머지는 계정 전체에 적용한다. 리셋 zero·지난 창은 건너뛰기 판단에 쓰지 않는다. 적용되는 미래 창이 100% 이상이면 그 대상을 건너뛴다. 같은 대상에 여러 창이 막으면 가장 늦은 리셋 창을 택하고 대상들 사이에서는 가장 이른 막힘 시각을 Until로 쓴다. 충전·리셋권은 수동 조회로, 시간 경과는 다음 선택으로 반영한다.

설정 디렉터리의 `credits.json`(0600, temp+rename)은 구독 계정 key→bool이며 파일/키 없음은 false다. mtime 변경 때 다시 읽고 형식 오류는 WARN 후 없음처럼 읽는다. true이고 CreditState가 usable 또는 모름이면 100% 창이어도 보내 provider가 판단하게 한다. API 키의 조직 크레딧에는 이 설정을 적용하지 않는다.

CreditState는 필드가 실제 있으면 갱신하고 없으면 남긴다. Claude overage-status의 allowed/allowed_warning→usable, rejected→none; 조회 extra_usage.is_enabled도 같은 의미다. Codex unlimited 또는 has-credits 참→usable, has-credits 거짓→none이며 조회 credits도 같다. xAI는 조회 prepaidBalance.val>0 또는 onDemandUsed.val<onDemandCap.val이면 usable, 아니면 none이고 헤더로는 바꾸지 않는다. Coral은 조회 balance>0이면 usable, 아니면 none이다.

`ErrQuotaReached` 또는 failed code `usage_limit_reached|rate_limit_exceeded|insufficient_quota`를 받으면 헤더를 병합하고 다시 판단한다. 여전히 쓸 수 있어 보이면 15초 ctx로 즉시 한 번 조회한다(성공·실패 모두 계정별 1분당 한 번 제한). 다시 봐도 쓸 수 있으면 일시 거절로 이번 Complete에서만 그 계정 전체를 시도한 것으로 두고 다음 대상으로 간다. 막힌 창이 확인됐으면 (계정, 모델)만 시도한 것으로 둔다. 어느 경우에도 사용량 때문에 accounts.state를 exhausted로 쓰지 않고 사용량 failed를 그대로 반환해 auth pause를 만들지 않는다. 건너뛰기 시작·끝이 바뀔 때만 `provider quota skip` INFO와 wake를 보낸다.

**프로필.** `/api/settings?profiles=1` 읽기만 Claude·xAI OAuth 계정의 프로필을 자격 mtime이 마지막 답보다 새롭거나 성공 답이 24시간 넘었을 때 조회한다. 콘솔은 설정 화면의 전체 읽기(로그인 이벤트 재읽기·409 충돌 뒤 재읽기 포함)에만 이 query를 붙인다. 비서·설계·비교 진입과 설정 부분 읽기, 설정 화면 밖의 로그인 완료 대기 읽기를 비롯한 나머지 설정 읽기는 프로필 네트워크를 기다리지 않고 저장된 프로필만 쓴다. Claude `GET https://api.anthropic.com/api/oauth/profile`(Bearer·oauth beta·UA)의 account.email·organization 정보를, xAI `GET https://cli-chat-proxy.grok.com/v1/user?include=subscription`의 email·subscriptionTier를 읽는다. 조회는 한 번에 하나, 10초, 설정 요청 ctx로 취소되며 토큰 refresh는 하지 않는다. `.theora/data/account-profiles.json`(0600, temp+rename)에 key별 캐시를 둔다. 실패는 기존 필드와 오류를 남기고 다음 자격 변경 전에는 다시 묻지 않으며 캐시 쓰기 실패는 이전 파일을 유지한다. 다른 계정/한도 조회 경로는 캐시만 읽는다.

이름은 자격 이메일이 없으면 프로필 이메일을 쓴다. Claude 플랜은 rate_limit_tier/organization_type에서 만든다. Codex 플랜·구독 만료는 id token의 chatgpt_plan_type·chatgpt_subscription_active_until이다. Claude·xAI 구독 만료는 비운다: 결제일은 claude.ai 웹 세션 전용 API에만 있고 OAuth 토큰은 거부되며, 시작일 기준 추정은 실제 결제일과 달라 두지 않는다. 키 계정은 API 크레딧으로 표시하며 구독 창·프로필을 조회하지 않는다.

근거 구현: [Quota 조회](../../../core/codex/quota.go)·[헤더](../../../core/codex/quota_headers.go)·[Claude 창](../../../core/claude/quota.go), [건너뛰기·즉시 조회](../../../cmd/theora/quota_skip.go), [수동 조회](../../../cmd/theora/child_signals.go), [프로필](../../../cmd/theora/console_profile.go).

### 8.6 provider 실패와 인증 대기

fileProvider가 전환할 대상을 다 살핀 뒤 engine의 observedProvider가 결과를 본다. completed는 backoff를 지우고 unavailable은 전역 admission backoff를 늘린다. 거부 또는 context_length_exceeded가 아닌 failed 응답은 전역 인증 대기다. context 초과는 agent의 budget_exhausted이지 인증 대기가 아니며 모델 미지원·크레딧·사용량은 unavailable 계열로 구분한다. 인증 대기는 새 attempt를 열어 같은 거부를 반복하지 않기 위한 것이다. 실패 뒤 같은 작업의 재진입·타이머·wake 규칙은 [§4.4](04-execution.md), 프로세스는 [§15](15-engine.md)을 따른다.

대기는 거부한 역할 목록의 provider 자격 파일(기본과 n ≥ 2 번호 파일)의 mtime 최댓값을 본다. 로그인·계정 추가 뒤 wake로 자격 변경을 다시 검사해 풀며 목록 밖 provider·표시 파일·로그인 임시 파일은 해제 신호가 아니다. 역할 설정만 바꾸는 것은 인증 대기를 풀지 않는다. stage design과 assistant는 입력 모델 snapshot의 provider 자격 변경으로 풀린다. design_review는 reviewer, maestro는 maestro 역할 목록 provider의 자격 변경으로 풀린다.

ctx가 취소되지 않은 provider 오류는 상태 코드·scrub한 본문을 포함한 `provider_error` note로 run에 남긴다. 최종 응답의 provider·model·account와 전환 전 Tried를 구분해 기록하며, 사건 기록·사용량·예산의 정본은 §7이다.

근거 구현: [오류 관측·역할·authTime](../../../core/engine/provider.go), [대상 선택 결과](../../../cmd/theora/account_switch.go), [요청 결과 기록](../../../core/agent/loop.go).
