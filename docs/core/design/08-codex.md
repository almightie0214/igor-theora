## 8. Codex 클라이언트

### 8.1 인증 (자체 OAuth PKCE)

외부 CLI나 그 설정 파일에 의존하지 않는다. 이후 provider도 같다.

**저장.** `<project>/.theora/config/codex-auth.json` (0600, temp+rename 원자 교체): `{"access_token","refresh_token","id_token","account_id","expires_at"}`. 토큰 값은 로그·events·오류 문자열·stdout에 절대 넣지 않는다.

**로그인 (`theora login`).**

1. PKCE: `code_verifier` 32바이트 난수 base64url, `code_challenge` = base64url(SHA-256(verifier)), `state` 32바이트 난수 base64url.
2. `127.0.0.1:1455`에 HTTP 리스너를 연다 (redirect URI가 provider에 등록된 고정값이므로 포트는 고정이다. 사용 중이면 "1455 포트를 쓰는 프로세스를 종료하라"로 실패, exit 1). 리스너는 `/auth/callback`만 받고 다른 경로는 404.
3. 아래 URL을 stdout에 출력한다 (브라우저 자동 실행은 하지 않는다 — 플랫폼 분기 금지):
   `https://auth.openai.com/oauth/authorize?response_type=code&client_id=app_EMoamEEZ73f0CkXaXp7hrann&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback&scope=openid+profile+email+offline_access+api.connectors.read+api.connectors.invoke&code_challenge=<c>&code_challenge_method=S256&state=<s>&id_token_add_organizations=true&codex_cli_simplified_flow=true&originator=codex_cli_rs`
4. callback에서 `state` 불일치·`error` 파라미터·`code` 부재는 각각 구분된 오류로 실패한다. 성공 시 `POST https://auth.openai.com/oauth/token`, `application/x-www-form-urlencoded`: `grant_type=authorization_code&code=<code>&redirect_uri=http://localhost:1455/auth/callback&client_id=app_EMoamEEZ73f0CkXaXp7hrann&code_verifier=<v>`. 응답 JSON `access_token`, `refresh_token`, `id_token`, `expires_in`.
5. `account_id` = `id_token`(없으면 `access_token`) JWT payload의 `https://api.openai.com/auth`.`chatgpt_account_id`. 서명은 검증하지 않는다 (값 추출만). 비어 있으면 로그인 실패 `account_id_missing`.
6. 파일 저장 후 브라우저에는 "로그인 완료, 이 창을 닫으세요" 한 줄 HTML을 돌려주고 리스너를 닫는다. 전체 제한 시간 5분.
7. 위 파라미터는 `legacy-core:internal/studio/codex_profile.go`, `codex_exchange.go`, `codex_acquisition.go`와 igor-sir `src/bootstrap/codex-oauth.ts`에서 동일하게 확인된 값이다. 실제 provider가 거부하면 **설계를 고치고 PR에 응답 원문(토큰 제외)을 근거로 적는다.**
   - `originator`, `id_token_add_organizations`, `codex_cli_simplified_flow`는 OAuth 표준이 아니라 Codex CLI 전용 힌트다. 같은 `client_id`를 쓰므로 같은 집합을 보낸다. 빼는 실험은 하지 않는다.

**refresh.** 만료(`expires_at` 60s 전) 또는 응답 401 시 **1회**: `POST https://auth.openai.com/oauth/token`, JSON `{"grant_type":"refresh_token","client_id":"app_EMoamEEZ73f0CkXaXp7hrann","refresh_token":...}`. 성공 시 파일 교체. 실패 시 run 실패 `provider_rejected`이고 engine은 **새 attempt를 시작하지 않고** `theora login`을 안내하며 tick을 계속한다 (auth 파일 mtime이 바뀌면 재개).

**`theora logout`.** 파일을 삭제한다. provider 쪽 revoke는 하지 않는다.

### 8.2 요청

- `POST https://chatgpt.com/backend-api/codex/responses`
- 헤더: `Authorization: Bearer <access>`, `ChatGPT-Account-ID: <account_id>`, `Content-Type: application/json`, `Accept: text/event-stream`, `OpenAI-Beta: responses=experimental`, `Originator: codex_cli_rs`, `User-Agent: codex_cli_rs`, `session_id: <CacheKey>` (빈 CacheKey는 run id).
- 본문: `{"model","instructions","input":[items],"tools":[{"type":"function","name","description","parameters","strict":false}],"tool_choice":"auto","parallel_tool_calls":true,"prompt_cache_key":<CacheKey>,"reasoning":{"effort":<effort>,"summary":"auto"},"store":false,"stream":true,"include":["reasoning.encrypted_content"]}`.
  - `agent.Spec.CacheKey`를 `codex.Request.CacheKey`로 전달한다. engine이 `<goal>/<task>/a<attempt>/implementer` 또는 `<goal>/<task>/a<attempt>/reviewer`로 채워 같은 attempt·역할의 모든 round·재시작 뒤 이어 간 run에서 같은 값을 쓴다. 헤더 `session_id`와 본문 `prompt_cache_key`는 같은 값이며 CacheKey가 비면 둘 다 RunID다. xAI도 본문 `prompt_cache_key`와 `parallel_tool_calls:true`를 보낸다.
  - `service_tier`는 `roles.<role>.service_tier`가 빈 값·`"default"` 이외일 때만 본문에 넣는다. 빈 값과 `"default"`는 모두 fast 끔이며 키 자체를 생략한다. `"default"`는 OpenAI API의 표준 등급 이름이지만 Codex 백엔드 수용 여부는 확인하지 않았으므로 보내지 않는다. `"priority"` 등 그 밖의 값은 그대로 보내며 xAI 본문에는 넣지 않는다.
  - `Request.OutputSchema`가 비어 있지 않으면 `"text":{"format":{"type":"json_schema","name":"output","schema":<OutputSchema>,"strict":true}}`를 더한다 (xAI도 같다. §17.17).
  - Item 변환: message → `{"type":"message","role","content":[{"type":"input_text"|"output_text","text"}]}`, function_call → `{"type":"function_call","call_id","name","arguments"}`, function_call_output → `{"type":"function_call_output","call_id","output"}`. assistant가 돌려준 `reasoning` item은 `encrypted_content`와 함께 그대로 다음 요청에 되돌려 보낸다 (Item.Kind=`reasoning`, 원문 JSON 보존).
- HTTP client: timeout 없음 대신 `ctx` 취소, 응답 헤더 대기 60s, idle read 120s, redirect 금지, 프록시는 환경(`http.ProxyFromEnvironment`) 사용.
- SSE: `event:`/`data:` 줄 파싱. 처리 이벤트: `response.output_item.done`(item 수집), `response.completed`(usage: `input_tokens`, `output_tokens`, `input_tokens_details.cached_tokens`), `response.failed`(error.code와 error.message를 각각 Response.ErrorCode·Error에 저장), `response.incomplete`. `event:`가 없으면 data의 `type`으로 이벤트를 판정한다. 그 밖의 이벤트는 무시한다. completed·failed·incomplete 종료 이벤트 없이 스트림이 끝나거나 읽기 오류로 끊기면 `ErrStreamBroken`(Unwrap은 `ErrProviderUnavailable`)이며 아래 재시도 뒤에만 `provider_unavailable`로 끝낸다 (§17.30). HTTP 200의 failed 응답 중 `error.code == context_length_exceeded`는 agent loop가 `budget_exhausted`로 분류하며 engine은 인증 실패로 관측하거나 admission을 멈추지 않는다. `error.code`가 `server_is_overloaded` 또는 `server_error`면 아래 408·5xx와 같은 재시도 루프로 같은 본문을 다시 보내고, 한도에 닿으면 그 응답의 Status·Items·Usage를 버린 빈 `Response`와 `ErrProviderUnavailable`(문구에 code와 scrub한 message)이다. 다른 failed 응답은 `provider_rejected`다.
- 재시도: 연결 실패·408·429·5xx와 SSE failed `server_is_overloaded`·`server_error`, 열린 스트림의 끊김 `ErrStreamBroken`은 같은 본문을 2,4,8,16,32s 지수 백오프로 최대 5회 다시 보낸다. 끊긴 스트림은 부분 items·usage를 버리고 INFO `model stream broken; retrying`(run, try, delay, scrub한 cause)을 남긴다. ctx 취소는 재시도 없이 ctx 오류다 (§17.30). 끊긴 스트림을 제외하고 `Retry-After`가 있으면 그 값(최대 120s). 그 뒤 마지막 실패가 429면 `ErrAccountExhausted{Until: zero}`(Unwrap은 `provider_unavailable`), 408·5xx·연결 실패·과부하 failed·끊긴 스트림이면 `provider_unavailable`(끊긴 스트림의 최종 오류는 `ErrStreamBroken`을 감싸지 않는다). 400·401(refresh 뒤)·403·404는 `provider_rejected`이며 재시도하지 않는다. 예외: HTTP 400 본문에 `model is not supported`가 있으면 `ErrModelUnsupported{Status, Body}`(Body는 scrub한 본문, Unwrap은 `ErrProviderUnavailable`, `ErrProviderRejected` 아님)이며 재시도하지 않는다. 429는 본문을 64KiB까지 읽어 `Options.Limit`에 넘긴다. hook이 오류를 주면 재시도 없이 그 오류로 끝나고, hook이 없거나 nil을 주면 백오프를 유지한다(판정은 §17.14-3). 오류 본문은 기존 비밀 제거 경로를 쓴다. 429 응답의 `x-codex-*`/`x-ratelimit-*` 헤더는 INFO 로그로 남긴다.
- `Request.Observer`는 JSON에서 제외되는 요청 전용 동기 callback이다. 공유 Client에는 callback을 저장하지 않는다. `StreamEvent.Op`는 실제 HTTP 전송 직전 `begin`, 공개 text/tool argument delta의 `append`, 실패한 시도의 `invalidate`다. 소비자는 `begin`마다 요청 내부 attempt 번호를 올린다(계정·모델 전환 포함). `Target`은 실제 provider/model/account이며 fileProvider가 로컬 계정 key를 채운다. `Item`/`Part`는 output/content index이고 `ItemID`만으로 시도를 식별하지 않는다. tool 조각에는 알려진 `Name`/`CallID`도 전달하며 private reasoning은 전달하지 않는다. 조각은 미리보기용이고 완성 Items·Usage·Tried 계약이나 tool 실행을 대신하지 않는다. `Options.Decode(reader, observer)`는 요청 observer를 받으며 Claude Messages 조각은 별도 Task가 구현한다. nil observer는 기존 결과와 같다.
- observer 오류는 `ErrStreamObserver{Cause}`로 돌아오며 부분 Items를 반환하지 않는다. Cause는 provider/auth 오류 분류로 unwrap하지 않는다. HTTP 재시도나 계정·모델 fallback 없이 호출자에게 반환한다.
- 요청·응답 원문은 토큰을 제외하고 events에 저장한다.

### 8.3 모델 설정

**모델 capability 조회 ([chat-experience §3](../../design/chat-experience.md#3-모델추론fast)).** `CatalogModels`는 기존 Codex catalog GET 한 번에서 `models[].slug`·`max_context_window`와 `supported_reasoning_levels[].effort`·`service_tiers[]`의 공개 metadata를 읽는다. `Catalog`는 그 결과 중 양수 최대 창만 돌려주는 기존 API다. `ListedModels`는 Claude/xAI의 현재 `ModelsURL` 응답 `data[].id`·`max_input_tokens`(있으면 우선)·`context_length`와 명시된 같은 capability 필드를 읽으며, 기존 `ModelWindows` 호출자의 결과는 바꾸지 않는다. provider가 이 필드를 주지 않으면 미확인이다. 이름·provider 기본값으로 지원을 추정하지 않는다.

표시용 `reasoning_efforts`는 확인된 `low, medium, high, xhigh, max, ultra`만 이 순서로 중복 없이 담는다. `service_tiers`는 실제 `id`, 공개 `name`, `description`을 유지하며 Fast를 임의의 `fast` 문자열로 바꾸지 않는다. 각 목록의 누락·null·형식 오류는 nil(미확인), 명시적 빈 배열은 빈 slice(지원값 없음)다. 선택적인 capability 형식 오류가 기존 창 조회를 실패시키지 않는다. HTTP/auth/JSON 조회 실패는 오류로 반환한다. 이 metadata는 표시 전용이며 아래의 역할 설정·provider 수용/오류 경계를 강화하지 않는다.

`config.roles.<role>`은 provider·model·effort object 또는 우선순위 배열(§17.15-1)이며 기본값은 `{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}` 길이 1 목록이다. 항목마다 자기 effort·service_tier를 전달하고 소진·거부일 때 다음 항목으로 같은 요청을 보낸다. 코드는 값을 검증하지 않고 전달한다. provider가 모델을 거부하면 `provider_rejected`이며, 상태 코드와 오류 본문(토큰 제외)을 해당 run의 `note` event(`{"provider_error":"<메시지>"}`)와 WARN 로그에 남긴다. roles·limits·tools는 실행 중에도 다시 읽어 다음 run부터 쓴다 (§17.46).

`roles.<role>.service_tier`는 선택 문자열이며 기본값은 빈 값(미전송)이다. **fast 끔 = default**: 명시해서 끌 때는 `"service_tier":"default"`로 설정한다. 기존 파일의 명시적 빈 문자열 `""`도 같은 뜻이다. 둘 다 provider 요청에서는 키를 생략하며 모든 provider에 허용한다. 그 밖의 값은 Codex 역할에만 허용하고, 값 자체를 검증하거나 변환하지 않고 그대로 전달하며 잘못된 값은 provider가 400으로 거부한다. **fast = priority**: Fast 등급을 쓰려면 `"service_tier":"priority"`로 설정한다 (`"fast"`를 보내는 것이 아니다).

**관측 (2026-10-06 운영 세션, `gpt-6.1-sol`, effort high).** Codex 카탈로그의 해당 모델은 `service_tiers [{"id":"priority","name":"Fast","description":"2x speed, increased usage"}]`를 제공했다. Responses 본문 `"service_tier":"priority"`는 `completed`였으며 출력 약 800토큰에 14.7s·18.8s, 미지정은 24.8s·32.7s였다. `"service_tier":"fast"`는 HTTP 400 `{"detail":"Unsupported service_tier: fast"}`로 거부됐다. 응답의 `service_tier` 표시는 priority 지정과 미지정 모두 `"default"`였으므로 그 표시만으로 요청 등급의 적용 여부를 판단하지 않는다. 사용자는 Codex 구독 기간 안에 `gpt-6.1-sol` high를 Fast 등급으로 쓰기로 결정했다.

