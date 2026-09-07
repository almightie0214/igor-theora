# Studio grant 갱신과 회수

Studio가 refresh claim·credential payload·account authority를 소유한다. 이 문서는 현재 [production composition](studio-codex-production.md)의 refresh 경계와 [OAuth 설계](design/M5-STUDIO-OAUTH-REMEDIATION.md#갱신과-회수)의 안전 불변을 설명한다.

## 준비와 회전

- `Store.prepareGrant`는 account별 single-flight 결과를 공유한다. Owner 취소는 교환에 전달하고 waiter 취소는 owner를 취소하지 않는다. 다른 Store/process는 SQLite의 credential별 unique claim으로 추가 교환을 막는다.
- `claimRefresh`는 I/O 전에 `studio_refresh_claims`에 `refresh_unknown`을 저장한다. 네트워크 중 transaction을 유지하지 않는다. 전송 전 crash도 보수적으로 unknown이며 TTL/reclaim은 없다.
- `commitRefresh`는 account/AuthGeneration/PrincipalRef/old CredentialRevision과 claim command를 CAS한다. 새 protected payload, 불변 metadata, account history, committed winner를 한 transaction에 저장하고 이전 payload만 폐기한다. Refresh는 configuration revision과 auth generation을 변경하지 않는다.
- 응답 유실, malformed response, 보호 실패 또는 commit 실패는 원 claim을 unknown으로 유지한다. 동일 authority의 직접 committed winner만 재사용하며 새 refresh가 이미 unknown이면 winner 재사용도 거부한다. 원 token을 자동 재교환하지 않는다.
- `BindPreparedGrant`는 selection 관찰과 별도인 actual authorization binding이다. 현재 account와 prepared snapshot의 active/ready·AuthGeneration·PrincipalRef·CredentialRevision이 유효해야 한다. 저장된 불변 `oauth` credential metadata의 account/principal/generation과 verified principal의 account/provider/issuer가 일치하고 subject/workspace가 비어 있지 않아야 한다. 공개 DTO 문자열이나 legacy ready 상태만으로 OAuth 권한을 만들지 않는다. `refresh_unknown` credential도 거부한다.
- Historical readback은 actual authorization과 다르다. Legacy ready account의 조회와 기존 persisted request/snapshot bytes·digest·credential metadata는 보존하지만 새 OAuth binding은 거부한다. 거부는 account/history/payload/receipt/refresh claim/Flow hold를 수정하거나 삭제하지 않으며 API-key 요청을 OAuth로 재전송하지 않는다. 실제 HTTP intent/최종 전송 검사는 현재 dispatch composition 책임이다. Historical readback은 legacy/API-key 실행이나 request-byte 호환 경로를 제공하지 않는다.

## Codex wire와 검증 한계

`codexExchange.refresh`는 acquisition과 동일한 token transport를 사용한다. Proxy 비상속, redirect 금지, 재시도 없음, 5초 header/TLS 제한, 15초 전체 timeout, 8 KiB header와 32 KiB body 제한이 있다. Model reservation이나 Flow table을 사용하지 않는다.

초기 profile의 unknown은 과거 관찰이지 별도 실행 계약이 아니다. 현재 구현은 [공식 caller/persistence 계약](studio-codex-client-contract.md)에 따라 JSON refresh와 새 access 필수, missing/null ID·refresh retention을 같은 verified grant 안에서 지원한다. Empty/잘못된 값과 principal 변경은 거부한다. `PrepareCodexGrant`가 운영 preparation/winner 경로를 제공하며, 실패한 token POST나 POST 전 metadata 실패의 durable unknown은 자동 retry로 해소하지 않는다. 실제 provider refresh 성공은 합성 fixture의 주장에 포함되지 않는다.

## 운영 command

Bridge의 기존 인증·same-origin·single-use request 경계에서 `disable`, `disconnect`를 제공한다. 둘 다 AccountID와 expected revision을 요구하고 AuthGeneration을 증가시킨다.

- `disable`: 새 admission을 막는다. 진행 중 원격 효과를 취소했다고 주장하지 않는다.
- `disconnect`: 새 인증 사용을 막고 모든 account payload를 같은 transaction에서 폐기한다.
- 재연결: 기존 `begin` → verified activation을 사용한다. 실패한 acquisition은 기존 grant를 변경하지 않으며, 시작 이후 disable/disconnect/다른 activation이 있으면 late activation CAS가 실패한다.

AccountID, principal, history, immutable credential metadata, Flow hold는 삭제하지 않는다. SQLite page/WAL/backup 물리 소거와 원격 revoke 성공은 보장하지 않는다.

## 회귀 증거

`grant_binding_test.go`는 legacy ready readback·bytes/digest 보존과 새 binding 거부를 파일 DB reopen 전후로 검증한다. `grant_binding_windows_test.go`는 trusted activation·refresh winner의 정상 binding과 metadata/principal 손상·누락 및 authority fence 거부를 reopen 전후로 검증한다. 손상 fixture는 test-only이며 native credential이나 production DB seed를 사용하지 않는다. Historical evidence: T31 `0fe2ce404938920b7d5534e4de3acbb0a18d5c27`의 F-T31-01은 empty principal 양쪽의 equality만으로 legacy ready binding이 성공한 finding이며 [보완 계약](design/M5-OAUTH-BINDING-REMEDIATION.md)에서 추적한다.

`grant_refresh_windows_test.go`는 concurrent winner, unknown 재교환 금지, reopen, CAS loser, disable/disconnect/reconnect 후 late refresh와 principal 변경을 검증한다. `codex_refresh_test.go`는 local JSON HTTP와 missing/null retention·empty/rotated/실패 응답을 검증한다. 기존 acquisition, grant disposal, operator 인증 회귀는 그대로 유지한다.
