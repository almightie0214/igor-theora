# Studio 전역 account와 credential 저장 경계

Studio의 account metadata와 write-only credential 저장 API를 설명한다. 의미 정본은 [provider account 계약](provider-accounts-and-rotation.md)이다. HTTP dispatch, Flow reservation, rotation과 UI 인증 wiring은 제공하지 않는다.

## Public boundary

- `Store.PublishAccount(ctx, AccountCommand)`는 전역 `AccountID`와 append-only `AccountSnapshot.Revision`을 발급한다. Project별 registry를 만들지 않으며 Bridge의 단일 서버 DB를 사용한다. 호출자는 인증된 서버 관리자여야 하고 model/Tool 입력에서 이 API를 호출해서는 안 된다.
- `AccountSpec`은 provider, 표시 이름, canonical `QuotaGroup`, 활성/auth 상태, model/capability 접근 범위, priority와 운영 `Concurrency`를 저장한다. 모델은 `ResolveModel`로 검증한다. 원격 RPM/TPM/지출·잔여 quota 관측은 아직 없으며 운영 cap을 원격 한도로 표시해서는 안 된다. cap 0은 새 admission을 허용하지 않는 값이지 무제한이 아니다.
- 같은 provider 제한을 공유하는 account/key alias는 동일 `QuotaGroup`을 사용한다. 이 값은 관리자가 검증된 provider evidence에 근거해 제공해야 한다. 등록 성공은 원격 quota 검증이 아니다. Flow는 provider/group/account/model 차원의 canonical identity를 함께 예약해야 한다.
- 생성은 빈 ID/expected revision 0으로 요청한다. 변경은 현재 ID/expected revision을 요구한다. 동일 command/payload는 같은 snapshot을 반환하고 다른 payload와 stale update는 `ErrConflict`다. `Store.Account`는 현재 metadata만 조회한다.
- Provider와 group은 생성 뒤 불변이다. hard delete API가 없고 SQL UPDATE/DELETE도 차단한다. disable, credential 교체와 cap 감소는 과거 snapshot을 삭제하지 않는다. 따라서 미정산 evidence를 계정 삭제/group 이동으로 잃지 않는다. 향후 이동 기능은 Flow 정산 authority와 별도로 설계해야 한다.

## Credential

`NewCredentialInput(bytes)`와 `Store.ReplaceCredential(ctx, id, expectedRevision, input)`은 비밀을 입력 전용으로 소비한다. 호출자는 원래 입력 buffer를 지워야 한다. input의 formatting/JSON은 redacted이고 보유 buffer는 성공/실패 모두 지운다. secret을 process environment에서 전달하거나 Tool 자식에게 상속해서는 안 된다.

Windows는 `CryptProtectData`의 사용자 범위 DPAPI와 `CRYPTPROTECT_UI_FORBIDDEN`으로 보호한 ciphertext만 SQLite `studio_credentials`에 보관한다. plaintext key나 별도 암호화 key를 DB/config/environment에 저장하지 않는다. OS logon identity의 손상·동일 identity의 악성 코드를 막는 sandbox는 아니다. 서버 계정/profile의 안전한 유지·백업은 운영 책임이다. 다른 OS는 `ErrUnavailable`로 실패 폐쇄한다.

Ciphertext 삽입과 새 account snapshot/reference 발행은 같은 transaction이다. credential reference는 secret digest가 아닌 random opaque revision이다. 실패 시 reference만 발행되지 않는다. 교체는 expected revision CAS이며 재전송이 두 번째 교체를 만들지 않는다(stale 요청은 conflict). 교체 직후 auth는 `required`다. `PublishAccount`는 이제 `required → ready`를 허용하지 않으며 trusted 내부 grant activation만 새 인증을 확립한다. `revoked`는 새 credential 교체 없이 `ready`로 돌아갈 수 없다.

일반 query, Room journal, manifest, log, environment로 secret을 반환하는 API는 없다. HTTP executor의 내부 복호화/현재 활성·auth·credential revision 재검사는 후속 dispatch 작업이다. 과거 snapshot을 현재 dispatch 권한으로 사용하지 않는다.

## 자체 OAuth grant 저장

`oauth_grants.go`의 `activateVerifiedGrant`는 provider adapter만 사용하는 package-private command다. 공개 DTO나 `verified: true` 플래그를 받지 않는다. 현재 production verifier/호출자는 없으며 acquisition이 실제 검증 결과를 연결할 때까지 운영 로그인은 unavailable이다. fixture는 신뢰 경계 안에서만 `verifiedGrant`를 만든다. payload는 access/refresh/선택적 private material을 담는 provider envelope이며 token wire 해석은 저장 계층의 책임이 아니다.

- `AccountID`는 그대로 유지한다. `Revision`은 전체 snapshot CAS, `ConfigurationRevision`은 metadata 설정 변경, `AuthGeneration`은 credential 교체·재연결·active/auth 권한 변경의 fence, `CredentialRevision`은 opaque secret revision이다. legacy 필드의 0은 unknown/미도입이며 `omitempty`로 과거 serialization을 보존한다.
- 검증된 provider/issuer/subject/workspace는 내부 `studio_principals`에 보관한다. 공개 snapshot에는 random `PrincipalRef`만 보인다. 동일 principal/workspace의 다른 AccountID 등록과 기존 계정의 principal 변경은 거부한다. 실패한 재연결은 원래 grant를 보존한다.
- activation은 expected snapshot/auth generation/credential CAS와 principal binding, DPAPI payload, 불변 metadata, ready snapshot, 이전 payload 폐기를 한 transaction으로 수행한다. command는 one-shot이며 재전송은 conflict다. 응답 유실은 account readback으로 확인하고 원 grant를 다시 소비하지 않는다. acquisition attempt의 single-use/상태 처리는 후속 lifecycle 책임이다.
- `studio_credential_metadata`는 불변 reference를, 기존 `studio_credentials`는 폐기 가능한 ciphertext를 소유한다. OpenStore의 기존 schema transaction에서 legacy ciphertext reference를 metadata로 복사한다. account/admission/receipt bytes를 재작성하거나 unresolved reference를 자동 인증하지 않는다. reopen migration은 멱등이다.
- 재연결은 이전 payload를, revoked metadata command는 해당 계정의 legacy/OAuth payload 전부를 원자 폐기한다. history와 principal reservation은 유지한다. SQLite page/WAL/backup의 물리 소거를 보장하지 않는다. backup에 남은 ciphertext의 보존·폐기는 별도 운영 정책이다.
- OAuth 계정의 `ReplaceCredential` API-key 덮어쓰기를 거부하고 legacy `dispatchCredential`은 OAuth envelope를 전달하지 않는다. 신규 production OAuth route 활성화는 별도 composition 작업이다. Native auth file/API-key environment import, refresh wire, 운영 UI는 추가하지 않았다. non-Windows는 보호 backend 미구현으로 실패 폐쇄한다.

검증: `TestMetadataCannotActivateCredential`의 red/green, `TestVerifiedGrantIdentityAndDisposal`, `TestGrantActivationRollback`, `TestGrantMigrationPreservesLegacyBytes`가 metadata 우회·두 계정·중복/바꿔치기·CAS·reopen·DPAPI readback·폐기·실패 rollback·old bytes/replay를 고정한다. non-Windows 테스트는 compile-only와 현지 실행을 구분한다. 기존 API-key admission fixture는 test-only 역사 snapshot으로 유지하며 production 인증 API로 승격하지 않는다.

## 검증과 소비 지점

M5-T05 base는 `49e0f4da297294e509fd16f3224b436678e1e7fd`다. 변경은 `internal/studio/accounts*`, `credentials*`, `store.go`와 이 문서다. 최종 tree와 integration은 relay 소유다.

- `TestAccountsReopenAndImmutableQuota`: replay, stale update, group 이동 거부, disable/reopen, SQL 삭제 차단.
- `TestCredentialWriteOnlyReopen`: Windows DPAPI native 보호/복원, opaque revision reopen, formatting/JSON/query/environment/DB plaintext 비노출.
- `TestRevokedCredentialRequiresReplacement`: reopen 뒤 `revoked → required` 및 `revoked → ready` 거부와 실패 시 snapshot 보존을 검증한다. legacy ready 상태는 test-only historical snapshot으로 만들며 metadata 활성화는 더 이상 production API가 아니다. `ReplaceCredential`은 legacy 계정만 새 revision과 함께 required로 전환한다. Review 수정의 red/전체 test/vet/구조 로그는 같은 tmp의 `fix-red.log`, `fix-go-test.log`, `fix-go-vet.log`, `fix-structure-report.json`, `fix-structure-stderr.log`다.
- 기존 journal/manifest migration과 전체 `go test ./...`, `go vet ./...`, gofmt 및 freshly built `structurecheck -root .` 통과. 구조 검사에는 기존 Flow soft warning만 남는다.
- 로그: relay session `M5-T05-49e0f4da2972/tmp/`의 `red.log`, `go-test.log`, `go-vet.log`, `structure-report.json`, `structure-stderr.log`. 다른 OS native/compile-only 및 실제 provider 호출은 미수행이다.

다음 Flow reservation 작업은 `AccountSnapshot.ID`, `Spec.Provider`, `Spec.QuotaGroup`, model과 운영 cap을 소비한다. Studio는 capacity counter/settlement authority를 복제하지 않는다. 외부 호출/effect나 미정산 예약은 이번 작업에서 생성하지 않았다.
