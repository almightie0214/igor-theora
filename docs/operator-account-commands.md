# 최소 운영 계정 command

Bridge의 `NewOperatorCommands`는 기존 호스트가 연결할 `http.Handler`와 일회성 session bearer를 반환한다. 별도 HTTP 서버나 production route를 시작하지 않는다. [OAuth 작업 계약](design/M5-STUDIO-OAUTH-TASKS.md)의 production composition은 T38 소유다. Studio의 미검증 Codex client/JWKS 계약 때문에 현재 production `begin`은 503 unavailable이며 fixture 성공은 실제 로그인 성공이 아니다.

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

## 검증

- `internal/bridge/operator_accounts_test.go`: 인증·origin·query 차단, 일회성 provider URL handoff fixture, 중복 command, foreign attempt, 안전한 status/cancel, session 종료.
- `internal/studio/operator_accounts_test.go`: 신규 계정 command, rename, reopen/idempotency, 변경된 request 거부, 공개 목록.
- `internal/studio/codex_acquisition_windows_test.go`: 실제 acquisition 구현의 두 계정 검증 fixture. 운영 handler fixture는 HTTP 전달 경계만 검증하고 외부 provider 성공을 주장하지 않는다.
