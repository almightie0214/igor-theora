# M5 보완안 — 자체 OAuth 계정과 provider 독립적인 Studio 호출 계약

> 작성·보완: 2026-09-06. 방향 확정·세부 구현 제안. API key 중심 구현을 자체 OAuth 계정으로 전환하며 OpenAI, xAI, Anthropic과 이후 provider를 각자의 adapter로 연결한다.
> 아래 초기 비교·O1–O8 제안은 historical evidence다. 현재 실행·지원 정본은 [단일 production 계약](../studio-codex-production.md)이며 초기 API-key/호환·migration 제안은 현재 경로가 아니다. 구현 완료 보고가 아니다. O1–O8의 실행 분해는 [M5-T26–T39 Task 계약](M5-STUDIO-OAUTH-TASKS.md)이며 독립 계획 검토 뒤 실행한다. M5-T25의 실행 자료 계약과 M5 독립 마감은 유지하며 OAuth 보완으로 대체하지 않는다.

## 1. 목표와 핵심 결정

Studio가 직접 OAuth 계정을 연결하고 token을 자기 보호 저장소에 보관·갱신하며 선택한 계정으로 provider HTTP endpoint를 호출한다. Native CLI credential 파일, 환경 변수 API key, 브라우저 cookie나 provider CLI process를 인증 공급원으로 사용하지 않는다.

공통 요청·응답 포맷은 **Theora가 정의한다.** OpenAI Responses의 schema를 Studio loop, journal, Tool broker의 정본으로 가져오지 않는다. 각 adapter가 Theora 계약과 해당 provider wire 사이를 변환한다. 인증도 모두 자체 OAuth를 목표로 하지만 authorization-code/device flow, principal 검증, refresh protocol은 provider별이다.

OAuth와 HTTP API는 대립하는 개념이 아니다. 전환 대상은 API key 기반 Platform 경로이며, 새 경로도 OAuth로 인증하는 HTTP API다. 이번 수정은 token 교체만이 아니라 endpoint, model 접근, response/event, Tool과 usage의 의미를 함께 다룬다.

사용자 선택(2026-09-06)으로 M6 이전 실제 활성 provider는 Codex(OpenAI) 하나로 확정했다. 공통 계약은 처음부터 OpenAI/xAI/Anthropic의 차이를 수용하고 다른 provider의 서로 다른 wire fixture로 conformance를 검증한다. 다른 provider를 Codex 형식으로 강제하거나 미구현 provider를 지원한다고 표시하지 않는다. xAI/Anthropic/기타 provider의 실제 OAuth 연결·활성화는 후속 추가다.

Flow/Crew/Studio의 기존 소유권, durable dispatch, Tool authority, effect reconciliation과 count-unbounded 실행은 유지한다. 별도 account manager subsystem, RPC 서버, scheduler나 capacity 정본은 추가하지 않는다.

## 2. 비교 기준과 source evidence

이번 조사에서는 source와 문서를 읽었다. 실제 credential 파일 열람, OAuth 로그인·refresh·inference는 수행하지 않았다.

| 저장소 | 고정 revision | 의미 |
| --- | --- | --- |
| Theora 최초 비교 | `e95a1f2d0ec1e7fc1c1457410e25bf46de04e82a` | API key/Chat Completions 기반 M5와 T25 계획. 보완 중 HEAD에서 T25 구현 commit `68eba409833dc587671c4eca721552acefba0741`도 확인; 이 문서가 해당 작업의 독립 마감을 대신하지 않음 |
| Igor-sir | `36eebe5586220d4a556bfa7e21c4e7209c1b32a9` | `codex/archive-rpc-current-20260803`: post-RPC planning archive와 managed OAuth 구현 |
| Igor-thrago | `78d8d064ebd34e62e99d9e6adbe1a50cb385ca11` | clean checkout의 Go account/OAuth/refresh/provider HTTP와 UI 연결 |

Sir의 로컬 branch와 로컬에 기록된 origin archive는 같은 `36eebe5`였다. 원격 전체 branch의 최신성을 새 fetch로 보증한 것은 아니다. 현재 checkout `eddc11b`는 별도 계보이므로 날짜만 보고 참고하지 않았다. `codex/archive-ig52-wip-20260803` (`ada6b2c`)와 비교한 `src/bootstrap`, `src/providers`, `src/rpc`에는 차이가 없어 IG52 WIP는 이번 기준에서 제외했다.

### 주요 source

| 영역 | Sir archive | Thrago Go |
| --- | --- | --- |
| OAuth transaction | [codex-oauth.ts](https://github.com/almightie0214/igor-sir/blob/36eebe5586220d4a556bfa7e21c4e7209c1b32a9/src/bootstrap/codex-oauth.ts) | [oauth.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/oauth.go), 같은 디렉터리 `oauth_attempt.go`, `exchange.go` |
| identity 검증·활성화 | `src/bootstrap/managed-provider-login.ts`, `codex-token-verifier.ts` | [login.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/login.go), `token_verifier.go` |
| 저장·갱신 | [active-account-store.ts](https://github.com/almightie0214/igor-sir/blob/36eebe5586220d4a556bfa7e21c4e7209c1b32a9/src/bootstrap/active-account-store.ts), `managed-codex-refresh.ts` | [managed_refresh.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/account/managed_refresh.go), `refresh_claim.go`, `refresh.go`, provider의 `refresh.go` |
| provider wire | [codex.ts](https://github.com/almightie0214/igor-sir/blob/36eebe5586220d4a556bfa7e21c4e7209c1b32a9/src/providers/codex.ts), `invocations.ts` | [responses_profile.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/responses_profile.go), `chat_http.go`, `internal/provider/responses/` |
| catalog·quota | provider catalog/usage 경로 | provider의 `chat_models.go`, `usage.go`, `usage_parse.go` |
| 운영 조작 | `src/rpc/operations.ts`의 account login/list/label/logout | `internal/webui/accounts_api.go`, `docs/igor-account-contract.md` |

| Provider | 확인한 범위 | 적용 판단 |
| --- | --- | --- |
| Codex | Sir의 PKCE/OIDC·Responses, Thrago Go login/refresh/HTTP/UI | 첫 concrete adapter의 reference. 공통 schema의 authority는 아님 |
| xAI | Sir의 device OAuth/token/userinfo, Thrago `internal/provider/xai`의 OAuth/refresh/Responses | 별도 OAuth/HTTP adapter로 연결. Codex client/claim을 재사용하지 않음 |
| Anthropic/Claude | Sir `claude-oauth.ts`, native OAuth login method와 profile 조회. 같은 archive에 CLI acquisition도 공존 | 자체 OAuth 부분만 참고. 조사한 Thrago `internal/provider`에는 Claude concrete driver가 없으므로 Go 구현 완료로 간주하지 않음 |
| OpenCode Go | Sir의 명시적 API credential 검증 | OAuth 근거가 아니므로 이번 목표의 fallback으로 가져오지 않음 |

Thrago의 [live fixture closure](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/docs/experiments/r0.5-provider-request-lab/live-fixture-review-closure.md)는 과거 effect-free probe의 HTTP 200, `response.completed`와 cleanup을 기록한다. 공개 fixture는 live-derived이지만 식별자·usage 등을 합성 값으로 치환했다. 과거 wire/parser evidence이며 현재 계정·모든 모델·Tool·Theora 실호출 성공을 보증하지 않는다. Sir README의 일부 provider 설명은 source보다 오래돼 source를 우선했다.

공식 [Authentication](https://learn.chatgpt.com/docs/auth)은 구독 로그인과 API key 인증을 구분하며, [App Server](https://learn.chatgpt.com/docs/app-server)는 host가 token lifecycle을 소유하는 experimental 외부 token 모드도 설명한다. 이 문서들이 Theora의 backend endpoint/client ID 사용과 장기 호환성을 확정하지는 않는다. 구체적인 wire는 source 관찰과 새 live 검증을 구분한다. App Server를 Theora runtime으로 도입한다는 제안은 아니다.

## 3. 초기 비교 시점 Theora와 목표의 차이 (historical evidence)

| 항목 | 현재 구현 | 목표 |
| --- | --- | --- |
| 계정 연결 | `PublishAccount`와 `ReplaceCredential` | Studio-owned OAuth attempt→provider별 principal 검증→활성화 |
| secret | opaque byte buffer를 Bearer 값으로 사용 | provider별 보호 OAuth grant, token 기한·갱신 provenance |
| identity | local AccountID·수동 QuotaGroup | local ID, 검증된 remote identity, auth generation, credential revision 분리 |
| 인증 상태 | required/ready/revoked; metadata command로 ready 설정 가능 | trusted acquisition/refresh evidence만 ready 전이 |
| 복수 계정 | 전역 적격 계정과 세 rotation 정책 구현 | 재사용. 각각 자체 OAuth grant로 호출 |
| refresh | 없음 | 계정별 single-flight·durable claim·CAS·rotation 원자 저장 |
| native file | 현재도 읽지 않음 | 이 성질을 유지하며 자체 acquisition 추가 |
| 공통 요청 | `ChatInput`, `EncodeChat`에 context/budget 결합 | Theora InvocationRequest와 adapter별 실제 wire admission |
| wire | Chat Completions 고정 JSON | provider별 endpoint/headers/request/response/stream |
| Tool | 일반 text JSON의 `kind:tool` 해석 | provider-native 요청→Theora ToolCall→기존 Tool broker |
| 결과 | assistant text choice/ChatOutcome | 공통 ordered content/ToolCalls/usage/effect evidence |
| catalog | `openai` 두 snapshot static 허용 | auth/endpoint별 model evidence와 구현 capability 교집합 |
| usage | Chat Completions token과 API 가격 | provider meter 의미, 구독 quota, 운영 budget을 구분 |
| 운영 surface | 계정 관리 production entrypoint 미연결 | 자체 연결·목록·이름 변경·사용 중지·재연결·연결 해제 |

현재 source: [accounts.go](../../internal/studio/accounts.go), [credentials.go](../../internal/studio/credentials.go), [dispatch_store.go](../../internal/studio/dispatch_store.go), [protocol.go](../../internal/studio/protocol.go), [catalog.go](../../internal/studio/catalog.go), [loop_protocol.go](../../internal/studio/loop_protocol.go), 현재 [budget_invocation.go](../../internal/studio/budget_invocation.go) (초기 `budget_meter.go`는 제거됨).

Codex adapter 예시는 `chatgpt.com/backend-api/codex/responses`, access-token Bearer 및 검증된 `ChatGPT-Account-ID`, Responses input/tools와 SSE다. 이는 Codex wire 예시이며 Theora 전체나 다른 provider의 필수 형식이 아니다. Chat Completions 자체도 streaming/function calling을 지원하며 현재 Theora가 text-only로 구현한 것이다.

## 4. Theora 공통 요청·응답 계약

```text
Flow execution request + Crew contract
                   ↓
Studio: context / 계정 선택 / budget / Flow 호출 예약
                   ↓
Theora InvocationRequest + 별도 opaque credential binding
       ┌───────────┼────────────┐
       ↓           ↓            ↓
OpenAI adapter  xAI adapter  Anthropic adapter  …
OAuth + HTTP    OAuth + HTTP OAuth + HTTP
       ↓           ↓            ↓
각 provider의 request / endpoint / response / stream
       └───────────┼────────────┘
                   ↓
Theora InvocationEvent / InvocationResult
                   ↓
Studio: evidence 저장 / Tool broker / 역할 결과 검증
                   ↓
Flow result / settlement command
```

공통 포맷은 typed Go 계약과 journal의 명시적 serialization이다. 모든 모델에게 공통 JSON을 일반 답변으로 출력시키는 prompt protocol과 구분한다. Native Tool 요청과 결과는 adapter가 양방향 변환한다. Native capability가 없으면 admission에서 거부하며 text Tool 우회는 별도 검증·명시적 선택 없이는 제공하지 않는다.

| 계약 | 공통 의미 |
| --- | --- |
| InvocationRequest | 호출 identity, 고정 route/capability revision, protected instructions, ordered typed context, 허용 Tool 정의, 역할 output contract, 명시 budget 요구 |
| InvocationEvent | Studio invocation/event identity·순서, partial/complete content, Tool 요청 관찰, meter 관찰, provider 종료/실패 evidence |
| InvocationResult | 조립한 ordered content와 ToolCalls, 정규화된 종료 사유, delivery/remote effect 상태, dimension별 known/unknown usage, durable evidence reference |
| ToolCall | Studio 발급 call ID, 이름, structured arguments, source invocation과 내부 provider call mapping |
| ToolResult | 동일 Studio call ID, 실행 상태, bounded output와 exact source/effect receipt. Adapter가 provider Tool result로 역변환 |

`InvocationResult`는 모델 호출 한 번의 결과다. Agent Run 최종 제출이나 Flow acceptance가 아니다. Remote 종료·인자 완성·Tool 정산·역할 결과 검증을 `success:true` 하나로 합치지 않는다. 모델 최종 제출은 Crew의 역할별 output contract에 맞게 별도 검증한다.

내부 Tool 요청 event의 설명용 예시는 다음과 같다. 정확한 field/schema와 영속 version은 O1에서 고정한다. Provider로 그대로 전송하는 JSON이 아니다.

```json
{
  "kind": "tool_request_ready",
  "invocation_id": "inv-17",
  "tool_call": {
    "id": "tool-17-1",
    "name": "workspace.read",
    "arguments": {"path": "README.md"}
  }
}
```

`ready`는 인자 조립 완료 관찰이며 실행 허가가 아니다. Studio가 terminal/effect 상태와 Crew authority를 검증한다. Native response/item/call ID는 provider+invocation scope의 내부 mapping으로 저장하며 외부 ID 하나를 전역 멱등 키로 쓰지 않는다. 누락·중복 ID는 adapter가 검증해 정규화 실패로 처리한다.

공통 계약은 최소 공통분모에 기능을 가두지 않는다. Text/Tool/effect의 기본 의미를 공유하고 reasoning effort, structured output, parallel Tool, continuation 등은 구현된 capability로 admission한다. 지원하지 않는 요구를 삭제하거나 비슷한 값으로 바꾸지 않는다. 서로 다른 provider의 effort/tier 이름이 같은 품질·비용을 뜻한다고 추정하지 않는다.

Provider-private continuation, 서명된 thinking block, encrypted reasoning 등 재전송 material은 scoped reference로 보존한다. 같은 principal/model/protocol에서만 사용하며 공통 loop는 wire를 해석하지 않는다. 공개 reasoning summary와 숨은/암호화 material을 구별하고 후자를 text·일반 로그로 노출하지 않는다. Provider 전환 시에는 허용된 portable context를 다시 구성한다.

SSE는 공통 event schema가 아니다. SSE adapter는 native event를 변환하고 non-streaming adapter는 완성된 결과 event를 낸다. Transport가 달라도 Studio loop와 settlement는 동일 계약을 소비한다. 모델 이벤트마다 Flow Node를 만들지 않는다.

Common request digest와 실제 HTTP body digest를 각각 기록한다. Context/budget admission은 최종 encoded body를 대상으로 하며 admission 후 wire를 바꾸지 않는다. 같은 공통 요청이라도 provider마다 token 수·output bound·가격은 다를 수 있다. 과거 evidence는 당시 protocol revision으로 해석한다.

## 5. Adapter와 Studio의 책임

| 책임 | Owner |
| --- | --- |
| 로그인·grant 갱신·계정/credential 저장 lifecycle | Studio |
| OAuth authorize/device/token wire와 provider principal 검증 | 해당 provider adapter |
| request encoding, 인증 header, HTTP/stream decoding | 해당 provider adapter |
| model/capability/quota 응답 해석 | 해당 provider adapter; 관측 evidence 저장은 Studio |
| context 구성·정책 admission·계정 선택·canonical event persistence | Studio |
| Tool 권한 정본 | Crew; Studio가 effective authority를 검사·집행 |
| 호출 capacity·replay/retry·NodeRun lifecycle | Flow; Studio evidence와 command로 연결 |
| 운영자 인증과 command 전달·공개 projection | Bridge |

Adapter는 protocol 모듈이며 별도 subsystem owner가 아니다. OAuth, 모델 호출, persistence를 하나의 거대한 adapter 객체로 합치지 않는다. 명시적인 composition으로 필요한 구현을 연결하고 generic plugin registry/framework는 만들지 않는다. Flow/Crew table 직접 쓰기, 숨은 account rotation·모델 요청 retry를 adapter에 넣지 않는다.

Provider profile은 endpoint/client/redirect/scopes/header와 capability evidence를 고정한다. Model이나 외부 request가 credential 수신 endpoint를 지정할 수 없다. Proxy 환경 비상속·redirect 금지·transport replay 금지 규칙은 token/OIDC/catalog/usage까지 일관되게 적용한다. 테스트용 endpoint seam과 production 권한을 분리한다.

Provider별 payload 검증을 공통 schema 검증으로 대체하지 않는다. 알려진 미지원 effect, malformed/잘린 frame은 실패 폐쇄하고 unknown metadata 허용 범위는 profile에 명시한다. Thrago의 광범위 unknown-event 허용을 그대로 복사하지 않는다.

## 6. 계정·OAuth·token lifecycle

### Identity와 연결

AccountID는 Theora의 stable opaque identity다. 검증된 issuer/subject/provider workspace는 내부 PrincipalRef로 구분한다. AuthGeneration은 재연결·권한 회수 경계를, CredentialRevision은 동일 grant 내 token 갱신을 나타낸다. 표시 이름은 권한 identity가 아니다. 설정 revision과 secret revision도 혼동하지 않는다.

Ready 전이는 metadata command에서 제거하고 trusted acquisition/refresh 결과가 담당한다. 같은 `(provider, verified principal/workspace)`의 중복 연결은 감지해 기존 계정 안내/명시적 재연결로 처리한다. Label이 달라도 quota를 늘리지 않는다. 기존 AccountID 재연결에서 다른 principal을 선택하면 계정을 바꿔치기하지 않고 거부 또는 별도 신규 연결로 처리한다.

공통 로그인 상태는 시작→대기→검증→활성화/실패/취소다. Provider별 browser authorization 또는 device flow가 이 상태를 구현한다. Bridge는 운영자 인증, same-origin JSON command, request idempotency와 안전한 상태 조회를 제공한다. Secret을 직접 입력·조회하는 모델 Tool은 만들지 않는다.

Codex reference는 Authorization Code + PKCE S256, state, single-use loopback callback, OIDC/JWKS signature·issuer·audience/azp·expiry·subject/account 검증을 사용한다. Callback은 URL 공개 전에 bind한다. 참고 port 1455/1457, TTL 5분, client ID/scopes/originator는 관찰값이며 O1에서 실제 등록 계약을 재검증한다. Provider가 nonce를 지원하면 발급·검증한다.

xAI reference는 device authorization/polling과 userinfo principal 검증이다. Anthropic도 자기 OAuth/profile 계약을 구현한다. ID token, JWT, loopback callback을 모든 adapter에 요구하지 않는다. Access expiry와 ID token identity expiry를 혼동하지 않으며 provider-specific token response에서 검증 가능한 기한을 기록한다.

계정별 protected grant와 verified identity는 같은 transaction으로 활성화한다. 실패한 신규 연결은 active account를 만들지 않고, 실패한 재연결은 원래 grant를 덮어쓰지 않는다. 여러 계정 등록 시 provider 브라우저가 직전 계정을 자동 선택할 수 있으므로 완료 화면에 선택 계정/workspace의 안전한 표시를 제공한다.

Login URL/state/verifier/code/token은 journal·로그·브라우저 영구 저장에 넣지 않는다. 공개 attempt ID와 상태만 재조회한다. Restart로 listener/poll owner를 잃으면 interrupted로 닫아 새 연결을 시작하고 이미 소비한 code를 재교환하지 않는다. Remote/headless 지원은 해당 provider의 검증된 login flow 범위로 명시한다.

### 갱신과 회수

Windows CurrentUser DPAPI와 Studio SQLite는 재사용한다. Non-Windows는 보호 backend 구현 전 unavailable을 유지한다. Grant는 provider별 envelope이며 ID token은 선택적인 provider-private material이다.

Refresh는 account별 process 내 single-flight와 durable DB claim으로 합친다. 네트워크 동안 transaction을 잡지 않는다. Token 교환은 inference가 아니며 Model Invocation slot을 소비하지 않지만 자체 timeout/cancel/evidence를 가진다.

갱신은 account/auth generation/principal/old credential revision CAS로 commit한다. 회전된 access/refresh token은 원자 저장하며 provider가 반환한 identity가 바뀌지 않았는지 검증한다. Refresh token 누락/null/빈 문자열은 provider 계약에 따라 구분한다. CAS loser는 같은 유효 grant의 winner만 사용한다. Logout/disable/재연결 뒤 late refresh가 계정을 되살리지 못한다.

Refresh 응답 유실이나 새 token 수신 후 저장 전 crash는 `refresh_unknown`이다. Claim TTL 만료는 remote rotation 미발생 증거가 아니다. 유효 winner가 없으면 재연결을 요구하고 원래 refresh token을 blind replay하지 않는다. 로컬 fencing으로 원격 rotation exactly-once까지 보장한다고 주장하지 않는다.

사용 중지는 새 dispatch 제외, 취소는 진행 중 효과에 대한 별도 command, 연결 해제는 새 인증 사용 차단과 secret 폐기다. AccountID·history·Flow hold는 남기며 remote 취소/revoke 성공을 추정하지 않는다.

현재 `studio_credentials_no_delete`는 과거 secret까지 영구 보존한다. OAuth에서는 불변 revision metadata와 폐기 가능한 protected payload를 분리하고 기존 ciphertext도 폐기 정책에 포함한다. Reference·사유·정산 이력은 남긴다. SQLite page/WAL/backup 물리 소거까지 보장하지 않으며 백업 정책은 별도 명시한다.

## 7. Dispatch·Tool·context 경계

현재 `dispatchCredential`은 selection AccountRevision/CredentialRevision과 현재 값이 같아야 한다. 중간에 refresh만 끼우면 정상 갱신도 stale로 거부되고 이미 남긴 intent 때문에 불필요한 unknown hold가 생길 수 있다.

```text
고정 route·현재 account eligibility
→ 후보 grant 준비/필요시 refresh
→ 계정 선택 + Flow reserve
→ 공통 request를 adapter wire로 구성·측정
→ 현재 auth generation·실제 credential revision pin
→ common/wire digest와 durable dispatch intent
→ 현재 권한·Flow reservation 최종 확인 후 HTTP
→ canonical evidence 저장 → Flow 정산
→ 공통 Tool 실행 / 다음 invocation
```

Selection의 관찰 revision은 보존한다. 같은 auth generation에서 허용된 refresh winner를 사용하는 별도 binding과 실제 credential revision을 intent에 기록한다. 재로그인/principal/권한 변경을 refresh로 통과시키지 않는다. 전송 전임이 durable하게 증명된 abort는 trusted no-dispatch evidence로 정산하고, intent 뒤 crash 등 전송 가능성이 남으면 unknown hold를 유지한다.

401/refresh가 모델 호출의 내부 재전송을 허가하지 않는다. 실패 replacement 권한은 Flow 경계를 따른다. 원격 종료 여부, usage 완전성, Agent output 유효성을 분리한다. 유효 remote terminal이 있어도 meter 미보고는 unknown이며 provider slot 정산과 budget 처리는 별도다. EOF, `[DONE]`, text delta만으로 completion을 만들지 않는다.

Adapter I/O는 header/idle/read/event/전체 수집량과 cancellation을 명시하고 close/join을 검증한다. Stream activity는 작업 진전이 아니다. HTTP idle timeout과 Run wall budget, Progress Lease를 구분하며 기존 2분 HTTP 제한을 숨은 Run 제한으로 옮기지 않는다.

Studio loop는 provider 분기 없이 공통 ToolCall을 받는다. Provider의 native 이름/인자를 내부 Tool 이름/schema에 매핑하고 Crew effective authority를 검사한다. 초기에는 순차 실행을 제공하고 미승인 parallel/async capability는 광고하지 않는다. Partial arguments 또는 필요한 terminal/effect 검증 이전에는 실행하지 않는다.

Tool source invocation과 durable receipt를 보존해 중복/restart가 재실행을 만들지 않게 한다. ToolResult는 해당 adapter가 native result로 역변환한다. 역할 최종 제출과 Flow acceptance는 그대로 분리한다. 자체 response 포맷을 사용해도 provider가 로컬 Tool을 직접 실행하는 구조가 되지 않는다.

Context는 최종 provider wire 기준으로 Tool schema·escaping·reasoning material·framing을 포함해 측정한다. 현재 byte 상한 추정의 타당성은 endpoint/model별로 다시 검증한다. T25의 claimed 작업 목표와 Artifact는 protected material로 보존한다. Room/Lane은 provider session/response ID와 독립이며 다른 principal/provider로 전환할 때 portable history와 완료 Tool receipt만 재구성한다. Foreign scope의 private continuation이나 미정산 effect를 재사용하지 않는다. 현재 동일 admitted Run/account/auth generation/principal/model/protocol의 정산된 private material은 [보호 reference 계약](../studio-codex-private-continuation.md)에 따라 원 순서·bytes로 재전송한다.

## 8. Catalog·quota·budget

Catalog는 provider/auth/endpoint별 model ID와 실제 effort/tier/capability evidence를 가진다. 구현된 capability와 교집합을 취하고 source/시각/revision을 저장한다. Run에는 exact wire selection을 고정하며 unsupported 요구를 삭제하거나 다른 모델로 fallback하지 않는다. Provider가 immutable snapshot을 주지 않으면 alias를 snapshot이라고 주장하지 않는다.

Thrago Codex의 `/models?client_version=...`, `/backend-api/wham/usage`는 provider-specific 예시다. 다른 provider에게 같은 경로나 quota window를 요구하지 않는다. Quota 관측은 Studio의 source/scope/시각/reset evidence이며 Flow의 atomic capacity 예약을 대체하지 않는다. Shared principal/workspace alias는 canonical quota group을 공유한다. 동시성 headroom과 구독 잔여율을 구분한다.

Usage는 input/output/cache/reasoning의 단위·포함 관계·known/unknown과 source를 보존한다. Provider간 cache 및 reasoning token 정의가 같다고 가정하지 않는다. 미보고를 0으로 만들거나 합계로 임의 복원하지 않는다. 동일 grant/account를 바꿔도 Run 누적 budget과 unknown history는 초기화하지 않는다.

API USD/token 가격을 구독 OAuth 실제 청구액으로 계산하지 않는다. Billing basis를 명시하고 actual cost 근거가 없으면 unknown/해당 없음으로 표시한다. API 등가 비용은 별도 명시적 추정이며 actual hard cost cap을 충족시키지 않는다. Meter가 없는 monetary hard cap 조합은 admission에서 거부한다.

Token/time/Tool/process budget은 유지한다. 현재 `max_completion_tokens`를 모든 endpoint에 전송하지 않는다. Output bound 지원을 provider별로 확인하며 remote 상한을 강제할 수 없으면 검증된 최악 상한으로 admission하거나 보장 불가능한 hard cap 조합을 거부한다. 로컬 stream 종료로 원격 소비 중단을 추정하지 않는다. 미지정 step cap은 count-unbounded다.

### T46의 현재 local estimate 지원 subset

[현재 production 계약](../studio-codex-production.md)은 `codex-oauth` / `studio-invocation` 단일 경로다. 제거된 `ContextPolicy`, version별 profile/policy, opt-in 또는 percentage 선택 경로는 없다. Studio가 관측 창에서 `min(ceil(window/8), 16000)` 여유분을 계산한다. 시간 한도는 미지정할 수 있으며 별도로 명시한 한도는 집행한다. 최종 encoded JSON의 schema/escaping/framing을 포함한 empirical estimate를 관측 window − local reserve와 비교하며 equality는 허용한다. Missing/invalid window, 2 미만 또는 2^31 초과 창과 overflow는 실패 폐쇄한다. Percentage 누락은 default로 채우지 않으며 admission의 필수 근거도 아니다.

보호된 private reference는 정상 지원한다. Opaque bytes도 envelope 추정에는 포함하지만 decoded contribution은 `PrivateContext: unknown`, `EstimateScope: encoded_envelope_only`로 남긴다. Local estimate/reserve/wall은 원격 context 수용·token/output/reasoning 상한·actual currency 보장이 아니다. 해당 hard cap 요구는 삭제하지 않고 거부하며 provider reject·stream loss의 unknown usage/effect/settlement를 보존한다. 구현 근거는 [capacity](../../internal/studio/codex_capacity.go), [reserve fixture](../../internal/studio/codex_local_reserve_test.go), [private fixture](../../internal/studio/codex_private_encode_test.go)다. Private reference만 있고 owner-held body가 없는 음성 fixture의 거부를 private 지원 전체의 거부로 해석하지 않는다.

## 9. 작업 분해와 M6 진입

| 제안 | 작업 | 완료 경계 |
| --- | --- | --- |
| O1 | 공통 request/event/result·Tool 계약과 adapter 경계 | OpenAI/xAI/Anthropic wire·OAuth·capability 차이를 비교해 공통 의미/private material 분리. Schema·billing·output bound·secret 폐기 계약 고정 |
| O2 | 자체 OAuth + Bridge 최소 조작 | 두 계정 연결·목록/reopen; provider별 state/identity/취소/중복/label/principal 검증. Native auth file 없이 동작 |
| O3 | Refresh·재연결·연결 해제 | 병렬 갱신 winner 공유, rotation CAS, logout/late refresh, response loss/commit crash와 secret 폐기 |
| O4 | Adapter별 catalog·usage와 공통 admission | 잘못된 model/effort/tier 거부, quota/capacity·비용 unknown·output bound·누적 budget 검증 |
| O5 | HTTP adapter + canonical evidence / Flow 정산 | 첫 concrete adapter의 common/wire digest, native terminal/error/단절 정규화, no-dispatch/unknown 구분과 cancel/join |
| O6 | 공통 Tool loop·portable context | Vendor 분기 없이 읽기 Tool→결과 역변환→역할 제출. Partial/권한/replay/provider 전환·T25 material 검증 |
| O7 | Production NodeRun composition·기존 상태 전환 | selection/refresh/reserve/dispatch/settle. Old Run 재열람·새 OAuth admission·restart·두 계정 격리 |
| O8 | 독립 검토·구조 gate·live evidence | 활성 provider별 자체 로그인→재기동→HTTP→공통 Tool loop→정산. 실패/미실행/skip 분리 후 M5 독립 마감 |

O1/O5/O6에서는 적어도 두 provider의 서로 다른 실제 wire shape fixture로 동일 의미의 text/Tool/terminal/usage를 정규화하는 contract test를 수행한다. 모든 기능이 동일하다는 테스트가 아니라 capability 차이와 unknown 보존을 확인한다. Native event 이름만 바꾼 복제 fixture로 대체하지 않는다. 이후 provider 추가도 같은 검증 기준을 따른다.

M6 전에 활성화할 provider는 Codex(OpenAI)로 확정했다. 공통 계약과 이 concrete end-to-end 경로는 M5 보완으로 닫고, 아직 활성화하지 않은 xAI/Anthropic/기타 provider의 live 검증까지 선행 조건으로 확대하지 않는다. 미검증 adapter는 unavailable이다. 전체 계정 화면은 M8에서 확장하되 M6 전에 최소 운영 연결 command는 제공한다. O1–O8은 [T26–T39](M5-STUDIO-OAUTH-TASKS.md)로 세분화해 소유권·visible behavior와 구조 상한을 유지한다.

O2는 수동 DB seed/ready 변경으로 대체하지 않는다. Live 로그인은 사용자가 provider 화면에서 수행하고 검증 범위가 정해진 호출만 실행한다. 이 계획 작성 중에는 로그인·유료 호출을 하지 않았다.

주요 회귀는 ambient credential 부재/상충 dummy, 복수 provider·계정 격리와 shared group, concurrent refresh/selection, logout/disable 경합, 전송·terminal 저장·Flow 정산 crash, duplicate Tool, meter missing, private continuation 분리, protected claimed context, secret 비노출이다.

## 10. 구현·전환 범위

| 영역 | 수정 |
| --- | --- |
| Studio `accounts*`, `credentials*` | verified activation, auth generation·grant revision, provider OAuth composition, refresh CAS와 secret 폐기. DPAPI 재사용 |
| `selection*`, `dispatch_store.go` | stable resource와 실제 credential binding, no-dispatch evidence |
| `catalog.go`, `protocol.go`, `protocol_usage.go` | 공통 Invocation 계약과 provider별 encoding/decoding/catalog/meter 분리 |
| `dispatch.go`, `dispatch_schema.sql` | bounded provider I/O와 공통 durable event/terminal |
| `loop*`, `context*`, `budget*`, `meter.go` | 공통 Tool/context, 실제 encoded envelope, provider별 의미를 보존하는 budget |
| Bridge `agent_http.go`, `agent_dispatch.go`, 운영 surface | Studio command·Flow 예약/정산 연결; cross-subsystem 직접 쓰기 없음 |
| Crew route | provider/auth/protocol·모델·pool 요구의 immutable revision |

Provider 추가 시 loop/store/Flow 전반에 provider switch를 누적하지 않는다. 공통 lifecycle은 기존 owner에 한 번 두고 provider wire는 adapter 안에서 끝낸다. 단순 forwarding wrapper·generic manager 없이 책임 단위로 나누며 production file 400/600, 함수 60/100 logical lines, cyclomatic 15, nesting 4 기준을 적용한다.

Old API key 계정·Run을 OAuth로 자동 변환하지 않는다. 과거 manifest/receipt는 당시 protocol로 읽고 미정산 호출은 원래 identity로 reconciliation한다. 새 production admission은 자체 OAuth route를 명시하며 old API key를 숨은 fallback으로 활성화하지 않는다. Pending/running protocol을 덮어쓰지 않고 새 admission을 만든다. 현재 계약은 schema migration이나 old→new request 변환을 제공하지 않는다. Reopen은 원 bytes와 미정산 authority를 보존하며 obsolete 요청을 현재 실행으로 승격하지 않는다.

참고 저장소의 RPC/Actor lifecycle, file-based store, native import, account hard-delete, 독립 capacity lease, 광범위 event 무시, 임의 timeout/history count ceiling을 복사하지 않는다. Reference의 128-message 제한을 Agent step cap으로 가져오지 않는다.

구현과 함께 account/runtime 정본, `studio-provider-protocol.md`, `studio-accounts.md`, `studio-http-dispatch.md`, `studio-meter-evidence.md`, M5 acceptance/handoff와 M8 계정 UI를 갱신한다. As-built와 목표 지원표를 구별하고 이 문서 수정만으로 Task 완료표를 전진시키지 않는다.

외부 계약의 미확정 항목은 provider별 OAuth client/redirect/scopes, endpoint/model/effort/tier, output bound, token expiry/rotation, quota scope와 revoke 지원이다. 확인 전에는 unsupported/unknown으로 표시한다. Theora 공통 계약은 이 차이를 보존하며 어느 provider의 response 포맷도 전체 runtime의 정본으로 삼지 않는다.
