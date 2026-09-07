# 최소 운영 계정 command

이 문서는 호스트 운영자를 위한 최소 계정 command와 로그인 실패 경계를 설명한다. 현재 동작의 정본은 [Bridge `NewOperatorCommands`](../internal/bridge/operator_accounts.go)와 [Studio `NewCodexAcquisition` / `Begin`](../internal/studio/codex_acquisition.go)이며, 추론 실행 admission은 이 문서의 범위 밖이다. `NewOperatorCommands`는 기존 호스트가 연결할 `http.Handler`와 일회성 session bearer를 반환하고 별도 HTTP 서버나 production route를 시작하지 않는다. Windows production `begin`은 조건이 충족되면 일회성 `ID`·`URL` 로그인 handoff를 제공한다. 이는 provider 동의·token 검증·계정 활성화나 추론 성공을 뜻하지 않으며, fixture 성공도 실제 로그인 성공의 근거가 아니다.

## 인증과 지원 범위

호스트는 운영자가 신뢰하는 로컬 채널로 bearer를 전달하고 `http://127.0.0.1:<port>`의 지정 origin에만 handler를 mount한다. 공개 token 발급 endpoint는 없다. Session bearer 소지가 운영자 권한이며, 모든 command는 정확한 `Authorization: Bearer <token>`, `Origin`, Host, `Content-Type: application/json`을 요구한다. CORS 허용, cookie 인증, URL 인증, proxy header 신뢰는 없다. 호스트는 요청 body/header와 응답을 access log에 기록하지 않고 서버의 timeout/header limit을 설정해야 한다.

지원 대상은 Bridge와 브라우저가 같은 로컬 호스트에 있는 세션이다. Remote browser, SSH forwarding, device flow, headless 자동 로그인은 지원하지 않는다. 인증된 headless 클라이언트는 안전한 목록/상태 command를 사용할 수 있지만 실제 provider 로그인에는 검증된 로컬 브라우저 flow가 필요하다.

## JSON command

모든 호출은 `POST /operator/accounts`이며 query string은 거부한다. `RequestID`는 1–100자의 영숫자 또는 `-`다.

| Action | 추가 필드 | 결과 |
| --- | --- | --- |
| `create` | `Name` | inactive/auth-required OAuth 계정. model이나 quota readiness를 만들지 않는다 |
| `list` | 없음 | 안전한 계정 목록 |
| `rename` | `Account`, `Revision`, `Name` | revision CAS 이름 변경 |
| `begin` | `Account` | `ID`, `URL` 일회성 로그인 handoff |
| `status` | `Attempt` | 소유 attempt의 ID와 상태 |
| `cancel` | `Attempt` | 취소 및 callback worker 종료를 기다린 상태 |

`begin`의 URL은 메모리에서 provider 로그인 화면으로 전달하고 journal, 로그, localStorage/sessionStorage 등에 저장하지 않는다. 재조회 응답에는 URL/state/code/token이 없다. 모든 응답은 `no-store`, `no-referrer`다. 로그인 후 `list`로 선택 AccountID, 표시 이름, Auth, Workspace를 확인한다. Workspace는 검증된 principal/workspace의 opaque reference이며 실제 provider 조직 이름이 아니다. 표시 이름은 권한 identity가 아니다.

세션당 RequestID는 성공/실패와 무관하게 한 번 소비한다. 중복/변경된 재사용은 409이고 URL을 재전달하거나 부수효과를 반복하지 않는다. 유실된 begin 응답은 새 세션/새 로그인으로 회복하고 과거 code를 재교환하지 않는다. 최대 1024개 command 뒤 새 세션이 필요하다. 다른 세션의 attempt는 404이며 restart 후 bearer도 유효하지 않다. Store의 create/rename receipt는 원자적이며 reopen replay를 지원한다. Close는 acquisition 취소/종료를 join하므로 Store shutdown 전에 호출한다.

## Production 로그인 순서와 실패 경계

1. `create` 또는 `list`로 대상 OpenAI AccountID를 확인한 뒤 새 RequestID로 `begin`을 보낸다. [Bridge `loginCommand`](../internal/bridge/operator_login.go)는 acquisition을 지연 생성한다. Studio constructor는 Windows와 non-nil Store를 요구하며, source에 고정된 public PKCE client를 사용한다. constructor나 `begin`에서 discovery/JWKS를 미리 조회하지 않는다.
2. `Begin`은 계정을 확인하고 무작위 attempt ID·state·PKCE verifier를 만든 뒤 `127.0.0.1:1455` callback listener를 연다. 5분 수명의 `waiting` attempt와 S256 로그인 URL을 반환한다. 운영자는 같은 호스트의 브라우저에서 URL을 열고 provider 로그인을 진행한다. Callback은 고정 redirect의 method·path·Host와 state/code를 검증하며 유효한 code를 한 번만 수락한다. 잘못된 callback은 400이고 대기를 계속하며, 이미 소비한 callback은 409다. Callback의 “Login received”는 활성화 완료가 아니다.
3. 유효한 callback 뒤 상태는 `verifying`이 된다. [`codexExchange.exchange`](../internal/studio/codex_exchange.go)는 [`withSigningKeys`](../internal/studio/codex_jwks.go)를 먼저 호출한다. 고정 issuer의 discovery를 확인하고 허용된 고정 JWKS에서 signing key를 얻은 **뒤에만** authorization code를 token endpoint에 보낸다. Metadata/key 검증 실패 시 token POST를 하지 않으며, 임의 discovery URL·redirect·unknown-kid 재시도나 code 자동 재교환을 허용하지 않는다.
4. Token 응답과 [ID token 서명·issuer·audience·expiry·principal/workspace](../internal/studio/codex_identity.go)를 검증하고 [`activateVerifiedGrant`](../internal/studio/oauth_grants.go)가 보호된 credential 저장과 계정 변경을 완료해야 `activated`가 된다. `status`로 완료를 확인하고 `list`로 계정 연결을 확인한다. `activated`는 model·quota readiness나 추론 admission을 보장하지 않는다.

`begin`의 503은 무조건적인 production 차단이 아니다. Non-Windows/nil Store의 constructor 실패, 닫힌 acquisition, acquisition당 128개 attempt 한도, 계정 조회 실패·OpenAI가 아닌 계정, 난수 생성 실패, callback port 점유 등은 `ErrUnavailable`로 반환되어 Bridge가 503으로 응답한다. Port 충돌 시 다른 프로세스를 강제 종료하지 말고 기존 로그인 상태를 확인한다.

Handoff 이후 discovery/JWKS·token 교환·identity 검증·계정 활성화 실패는 이미 반환한 `begin` 응답을 503으로 바꾸지 않는다. `status`에서 `failed`를 확인하며, 수명 만료는 `timed_out`, 취소는 `cancelled`로 나타난다. 유실된 in-memory attempt는 Studio에서 `interrupted`이고, Bridge에서는 현재 세션 소유가 아닌 attempt를 404로 거부한다. 실패 상태를 성공으로 간주하거나 과거 code/token을 replay하지 않는다.

## 검증

- `internal/bridge/operator_accounts_test.go`: 인증·origin·query 차단, 일회성 provider URL handoff fixture, 중복 command, foreign attempt, 안전한 status/cancel, session 종료.
- `internal/studio/operator_accounts_test.go`: 신규 계정 command, rename, reopen/idempotency, 변경된 request 거부, 공개 목록.
- [codex_acquisition_windows_test.go](../internal/studio/codex_acquisition_windows_test.go): 실제 acquisition 구현의 두 계정 검증 fixture. 운영 handler fixture는 HTTP 전달 경계만 검증하고 외부 provider 성공을 주장하지 않는다.
- [codex_chain_windows_test.go](../internal/studio/codex_chain_windows_test.go)의 `TestCodexProductionChainRestartAndRetention`: private HTTP fixture로 discovery → JWKS → token 순서와 활성화·reopen을 검증한다. 외부 provider를 호출하는 live 검증이 아니다.
- 문서 변경은 위 constructor·`Begin`·callback·exchange·activation·Bridge 오류 매핑과 상대 링크를 대조한다. 문서 확인을 위해 추가 로그인이나 추론 실호출을 수행하지 않는다.
