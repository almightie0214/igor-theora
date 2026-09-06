# Studio Codex OAuth 지원 프로필

Studio provider protocol owner의 `codex-oauth-profile-v1` 정본이다. [프로필 구현](../internal/studio/codex_profile.go)과 [고정 fixture](../internal/studio/testdata/codex-profile.json)는 **source 관찰값**을 제공하며 credential, HTTP 실행 권한 또는 model catalog가 아니다. 기존 [Chat protocol](studio-provider-protocol.md)과 과거 API-key receipt는 변경하지 않는다. 설계 권한은 [OAuth 수정안](design/M5-STUDIO-OAUTH-REMEDIATION.md)이다.

현재 운영 acquisition과 명시적 V2 route는 [T44–T46 production 계약](studio-codex-production.md)을 따른다. 아래 V1 profile/receipt의 관찰값과 API는 historical readback을 위해 유지하며, 과거 pending/running 요청을 새 protocol로 재전송하지 않는다.

## Evidence와 지원 판정

2026-09-07 갱신: [identity-source evidence revision](studio-codex-identity-source.md)은 공식 공개 discovery/JWKS의 실제 수신과 고정 allowlist 구현을 추가한다. 아래 `codex-oauth-profile-v1`은 과거 invocation/receipt가 참조하는 source snapshot으로 유지한다. 특히 아래의 JWKS `unknown`은 당시 관찰이며 현재 source가 구할 수 없다는 뜻이 아니다. 새 evidence만으로 production/client/context 지원을 선언하지 않는다.

관찰 기준일은 2026-09-06이다. 이번 작업은 아래 revision의 로컬 Git object를 직접 읽었다. 원격 최신성 확인, 공식 사이트 재수신, 사용자 로그인, token 교환, inference는 수행하지 않았다.

- Thrago `78d8d064ebd34e62e99d9e6adbe1a50cb385ca11`: [Codex source](https://github.com/almightie0214/igor-thrago/tree/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex), [Responses source](https://github.com/almightie0214/igor-thrago/tree/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/responses).
- Sir `36eebe5586220d4a556bfa7e21c4e7209c1b32a9`: [Claude wire](https://github.com/almightie0214/igor-sir/blob/36eebe5586220d4a556bfa7e21c4e7209c1b32a9/src/providers/claude.ts), [서로 다른 wire decoder](https://github.com/almightie0214/igor-sir/blob/36eebe5586220d4a556bfa7e21c4e7209c1b32a9/src/protocol-lab/stream-decoder.ts), [fixture source](https://github.com/almightie0214/igor-sir/blob/36eebe5586220d4a556bfa7e21c4e7209c1b32a9/src/selftest.ts).
- 공식 [Authentication](https://learn.chatgpt.com/docs/auth), [App Server](https://learn.chatgpt.com/docs/app-server): 수정안 §2에서 확인한 구독/API-key 인증 구분과 experimental token ownership 설명만 근거로 사용한다. Theora에 대한 client 등록, backend 사용 승인, endpoint 안정성 근거는 아니다.
- Thrago의 [과거 live fixture 기록](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/docs/experiments/r0.5-provider-request-lab/live-fixture-review-closure.md)은 historical evidence다. 당시 합성·비식별화 wire 관찰을 현재 Theora OAuth 성공으로 승격하지 않는다.

`observed`는 reference source의 구현 관찰, `supported`는 Theora에서 구현·검증된 capability, `unsupported`는 이 revision의 명시적 제외, `unknown`은 외부 근거 미확정이다. map에 없는 항목도 지원되지 않는다. 현재 `supported` 항목은 없고 `AdmitCodexProfile`은 정확한 revision과 빈 requirements에도 `ErrUnavailable`을 반환한다. `ResolveModel("codex", ...)`도 거부한다. 기존 `openai` snapshot 목록을 OAuth 모델로 복제하지 않는다.

## OAuth와 principal

| 항목 | 고정 관찰 및 근거 |
| --- | --- |
| issuer/client | `https://auth.openai.com`, `app_EMoamEEZ73f0CkXaXp7hrann`; `refresh.go` |
| authorize/token | `/oauth/authorize`, `/oauth/token`; `oauth.go`, `exchange.go` |
| flow | authorization code, PKCE S256, 무작위 state, single-use callback; `oauth.go` |
| redirect | 프로필 후보는 `http://localhost:1455/auth/callback`; reference는 tcp4 `127.0.0.1` bind 뒤 URL 공개, 1457 fallback도 갖지만 이번 허용 후보에는 넣지 않음 |
| scopes | `openid profile email offline_access api.connectors.read api.connectors.invoke`; source 기본값이지 Theora 승인 근거는 아님 |
| authorize flags | `response_type=code`, `originator=codex_cli_rs`, `id_token_add_organizations=true`, `codex_cli_simplified_flow=true` |
| attempt | reference TTL 5분. [acquisition 구현](../internal/studio/codex_acquisition.go)은 bind-before-URL, single-use callback, cancel/timeout/join을 제공한다. production constructor는 등록/JWKS 근거가 없어 unavailable이다 |
| exchange | code+verifier+동일 redirect binding, refresh는 별도 token 요청. 응답 기한과 rotation은 실제 grant 검증 전 unknown |

T29 principal 검증은 단순 JWT decode가 아니다. `token_verifier.go`의 RS256 signature/kid/JWKS 근거에 더해 issuer exact match, aud의 client 포함, azp가 있으면 client 일치 및 복수 aud이면 azp 필수, exp 미래, 비어 있지 않은 sub와 `https://api.openai.com/auth.chatgpt_account_id` workspace를 검증한다. 중복/모호한 claim·key, 잘못된 audience/issuer/subject/workspace는 실패 폐쇄한다. 검증된 `(issuer, subject, workspace)`가 stable local AccountID에 연결되며 표시 이름이나 model input을 header identity로 쓰지 않는다. ID-token exp는 identity 검증 기한이지 access-token expiry가 아니다.

Nonce 지원과 고정 JWKS destination allowlist는 unknown이다. Reference는 discovery의 임의 HTTPS `jwks_uri`를 수용하지만 Theora에서는 그 동작을 승인하지 않는다. Token/OIDC/catalog/usage/inference 모두 credential destination을 고정하고 proxy 환경 비상속, redirect 금지, hidden retry 금지가 갖춰져야 활성화할 수 있다. 등록 client/redirect/scopes의 Theora 사용 가능성 및 JWKS source가 검증되지 않으면 acquisition은 unavailable이다. 테스트 endpoint seam은 production 설정이나 model input으로 노출하지 않는다.

## HTTP, model과 capability

`chat_http.go`의 관찰 endpoint는 `https://chatgpt.com/backend-api/codex/responses`다. header의 exact 이름/관찰값은 JSON fixture가 고정한다. Bearer는 보호 access token, `ChatGPT-Account-ID`는 verified workspace, `Session_ID`는 scoped opaque identity에서만 온다. 반환된 profile은 검사 전용 복사본이며 이를 transport 설정으로 받는 API는 없다. 환경 proxy나 model input으로 endpoint/redirect/header를 변경하거나 프로필 수정으로 ready를 만들 수 없다. Bounded HTTP 구현은 T35, production composition은 T38이다.

| 영역 | 관찰과 한계 |
| --- | --- |
| model | reference `/models?client_version=0.146.0` 관찰 경로. 현재 계정·auth·endpoint별 catalog evidence 없음. 모델 목록·snapshot·context 숫자를 제공하지 않음 |
| effort/tier | `responses_profile.go`는 nonempty effort, `standard`→wire tier 생략, `fast`→`priority`, summary `none/auto`를 변환. 모델별 허용 및 현재 entitlement는 unknown; 기본값으로 admission하지 않음 |
| native Tool | `responses/wire.go`, `tool.go`, `stream.go`: native function definition/call/result. arguments는 JSON string, call_id는 provider+invocation 내부 mapping. Tool 이름을 일반 text에서 추출하지 않음 |
| private material | `reasoning.encrypted_content` include 관찰. portable text가 아니며 principal/model/protocol scope 밖 재사용 금지 |
| terminal | `response.completed`의 검증된 output/identity와 이벤트 순서 필요. `response.failed`, `response.incomplete`, error는 성공 아님. EOF, `[DONE]`, delta는 completion 증거 아님 |
| usage | input_tokens/output_tokens 및 input_tokens_details.cached_tokens/output_tokens_details.reasoning_tokens는 nullable 관찰 dimension. 누락은 unknown; 0이나 합계로 복원하지 않음. cache/reasoning 포함 관계의 공통 meter 정의는 T33에서 근거와 함께 고정 |
| output bound | reference wireRequest에 max_output_tokens/max_completion_tokens 없음. 서버가 받거나 강제한다는 근거 없음. 검증된 원격 최악 상한도 없어 hard output/reasoning token cap 조합 unavailable |
| cost/quota | 구독 OAuth 실청구 단가 unknown. API USD/token를 actual로 쓰지 않으며 monetary hard cap unavailable. wham quota 관측은 Flow capacity 예약·원격 종료 증거가 아님 |
| unknown event | reference의 광범위 IgnoreUnknownEvent=true를 채택하지 않음. codec의 명시적 metadata allowlist 전에는 미분류 event 실패 폐쇄 |

로컬 stream close는 원격 소비 중단이나 output bound 보장이 아니다. Model/effort/tier/capability revision과 실제 encoded request에 대한 검증 전에는 낮은 요구사항이나 cap 생략도 production 활성화를 만들지 않는다. 미지정 max_steps는 여전히 count-unbounded다.

## 다른 wire conformance 인계

두 번째 provider는 test-only Anthropic Messages다. 위 Sir `src/selftest.ts`의 `IG40` stream fixture에는 text `the answer`, `tool_use` block `tu1/read_file`, `input_json_delta.partial_json`으로 `{"path":"x"}`, `message_delta.stop_reason=tool_use`와 `usage.output_tokens=7`, 마지막 `message_stop`이 있다. 같은 fixture의 thinking/signature/redacted_thinking은 public text에서 제외된다. 이는 pinned synthetic source fixture이며 live 로그인 근거가 아니다.

Codex reference `responses/stream_test.go`, `tool_test.go` 및 `stream.go`와 비교하면 다음 차이가 실제로 있다. T27은 이 고정 출처에서 독립 fixture를 가져와 공통 의미를 정의하고 T34는 codec conformance를 실행한다. 이번 profile test가 codec 구현을 검증했다고 주장하지 않는다.

| 공통 의미 | Codex Responses | Anthropic Messages |
| --- | --- | --- |
| ordered text | output_text delta, output item identity | index별 content_block_start/delta/stop |
| native Tool | function_call item, call_id, arguments JSON string | tool_use block, id, input_json_delta 조립 |
| Tool 결과 | function_call_output와 call_id | user content의 tool_result와 tool_use_id |
| terminal | response.completed | message_delta stop_reason + message_stop |
| meter | terminal response usage/details | message_start input 및 message_delta output; cache_read_input_tokens/cache_creation_input_tokens 별도 |
| private | encrypted reasoning item | signed thinking/redacted_thinking block |

동일한 text/Tool 의미여도 native ID를 전역 identity로 사용하지 않으며, missing meter와 private material을 공통 text로 합치지 않는다. Anthropic max_tokens 관찰을 Codex output bound로 전용하지 않는다. Anthropic/xAI production 등록·OAuth·live 활성화는 없다.

## 검증과 후속 소비

`go test ./internal/studio -run TestCodexProfile -count=1`은 pinned fixture, proxy/base URL 환경 오염, 반환 collection 변조 격리, unknown/unsupported capability 및 빈 요구의 unavailable, API-key catalog 격리를 검증한다. Acquisition의 signature·callback·bounded token HTTP와 원자 grant activation 검증은 [acquisition 정본](studio-codex-acquisition.md)을 따른다. 순수 SSE와 request 변환 경계 및 명시적인 지원 한계는 [codec 정본](studio-codex-codec.md)을 따른다. production HTTP 활성화 근거는 아니다.

T28–T35는 이 revision과 근거를 소비하되 검증되지 않은 등록 계약, nonce/JWKS, refresh rotation, model/effort/tier, quota scope, revoke, remote output bound, actual billing을 추정값으로 채우지 않는다. 새로운 evidence가 지원 상태를 바꾸면 별도 profile revision으로 고정한다. 기존 admission/dispatch/Tool/budget receipt의 bytes/digest 및 unresolved identity는 그대로 유지한다.
