# Codex acquisition 경계

Studio OAuth lifecycle의 현재 구현과 운영 composition 인계다. 권한은 [OAuth 수정안](design/M5-STUDIO-OAUTH-REMEDIATION.md)과 [고정 profile](studio-codex-profile.md)을 따른다. 실제 로그인, provider 등록 승인 및 production 활성화는 이 구현의 검증 결과가 아니다. 공개 discovery/JWKS 검증은 [2026-09-07 evidence](studio-codex-identity-source.md)에 별도로 기록한다.

## 운영 boundary

[CodexAcquisition](../internal/studio/codex_acquisition.go)의 `Begin`은 기존 stable AccountID의 revision/generation을 고정하고 listener bind 후 일회성 `OAuthLogin`을 반환한다. `URL`은 JSON serialization에서 제외되고 formatting은 redacted다. Bridge는 인증된 운영자에게 최초 응답에서만 URL을 명시적으로 전달해야 하며 브라우저 저장·로그에 넣지 않는다. `Status`/`Cancel`은 ID와 안전한 상태만 반환한다. 운영자 소유권, same-origin, command idempotency는 Bridge composition 책임이며 모델 Tool로 노출하지 않는다.

상태는 `waiting`, `verifying`, `activated`, `failed`, `cancelled`, `timed_out`이다. 메모리에 없는 ID는 `interrupted`로 취급한다. Restart 뒤 code/verifier/token을 복구하거나 교환하지 않는다. 모든 시도는 메모리에만 있고 인스턴스당 최대 128개이며 자동 eviction하지 않는다. `Close`는 모든 시도를 취소하고 listener/exchange owner 종료를 기다린다. Store shutdown 전에 호출한다. 취소와 activation commit이 경합하면 이미 commit된 activation이 승리할 수 있으며 완료 상태로 반환한다.

`NewCodexAcquisition`은 Windows 보호 저장소에서 고정 public PKCE client를 구성한다. [T44 client 계약](studio-codex-client-contract.md)과 [운영 콘솔](studio-codex-production.md)을 따른다. 시작 자체가 provider 로그인 성공이나 inference admission은 아니다. [2026-09-07 identity-source revision](studio-codex-identity-source.md)에서 고정 discovery/JWKS source는 실제 확인하고 구현했다. Code/refresh 교환은 token POST 전에 이를 읽어 기존 signature/claim verifier에 전달한다. 내부 fixture만 로컬 endpoint/신뢰된 RSA public key 또는 전체 metadata→token HTTP transport를 주입한다. 환경/API 설정으로 endpoint/key를 주입하는 production 우회가 없다. Remote/headless flow와 Theora live 로그인 성공은 검증 범위 밖이다.

## 검증·secret 경계

- 256-bit random state/verifier, S256, exact redirect와 client binding; listener bind 실패 시 URL을 반환하지 않는다.
- Exact callback host/path/method, bounded query, 중복 state/code 및 provider error 거부. Callback은 한 번만 교환한다.
- [Token exchange](../internal/studio/codex_exchange.go)는 proxy 비상속, redirect 금지, keep-alive 비활성화, timeout/header/body 상한을 사용한다. 오류 응답이나 transport 실패를 재시도하지 않는다.
- [Identity verifier](../internal/studio/codex_identity.go)는 RS256/kid와 trusted key, signature, issuer/audience/azp/expiry/sub/workspace를 검증한다. JWT URL은 신뢰하지 않는다. 중복 JSON member, 과도한 depth, 대문자 member alias를 거부한다. Nonce 지원은 profile에서 여전히 unknown이다.
- Code는 nonempty access/refresh와 검증된 ID token을 요구한다. token_type 생략은 지원하며 명시된 non-Bearer/null/empty는 거부한다. Access expiry가 빠지면 unknown을 저장한다. ID-token exp를 access expiry로 쓰지 않는다. ID token 자체는 저장하지 않는다.
- 검증된 결과만 기존 `activateVerifiedGrant`로 전달한다. CAS와 principal binding 및 DPAPI 보호/원자 저장이 실패하면 기존 grant는 유지된다. 공개 오류는 raw provider response나 credential을 포함하지 않는다.

## 검증 evidence

`go test ./internal/studio -count=1` 및 `go vet ./internal/studio`가 통과했다. `TestCodex*`는 로컬 합성 RSA-signed token/HTTP fixture이며 provider 발급 token 또는 live evidence가 아니다. Windows의 두 계정 activation과 실패한 재연결, 취소/timeout/restart, consumed callback replay, 잘못된 claims/state와 bounded transport를 검증한다. 기존 `TestVerifiedGrant*`는 reopen·principal 중복·바꿔치기·payload disposal을 고정한다.

새 exact-tree structure checker의 hard/blocking finding은 0이다. `TestCodexAcquisitionTwoAccounts`는 79 logical lines로 soft 상한을 넘는다. 동일 listener와 token endpoint에서 두 계정의 PKCE→activation→replay·격리를 연속 관찰하는 단일 integration scenario여서 유지한다. 재연결 실패/취소 검증은 별도 helper로 분리했다. 전체 repository suite나 live 로그인은 수행하지 않았다.
