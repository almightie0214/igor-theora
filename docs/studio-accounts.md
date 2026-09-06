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

Ciphertext 삽입과 새 account snapshot/reference 발행은 같은 transaction이다. credential reference는 secret digest가 아닌 random opaque revision이다. 실패 시 reference만 발행되지 않는다. 교체는 expected revision CAS이며 재전송이 두 번째 교체를 만들지 않는다(stale 요청은 conflict). 교체 직후 auth는 `required`이고 신뢰된 provider 검증 뒤에만 `ready`로 publish한다. `revoked`는 새 credential 교체 없이 `ready`로 돌아갈 수 없다.

일반 query, Room journal, manifest, log, environment로 secret을 반환하는 API는 없다. HTTP executor의 내부 복호화/현재 활성·auth·credential revision 재검사는 후속 dispatch 작업이다. 과거 snapshot을 현재 dispatch 권한으로 사용하지 않는다.

## 검증과 소비 지점

M5-T05 base는 `49e0f4da297294e509fd16f3224b436678e1e7fd`다. 변경은 `internal/studio/accounts*`, `credentials*`, `store.go`와 이 문서다. 최종 tree와 integration은 relay 소유다.

- `TestAccountsReopenAndImmutableQuota`: replay, stale update, group 이동 거부, disable/reopen, SQL 삭제 차단.
- `TestCredentialWriteOnlyReopen`: Windows DPAPI native 보호/복원, opaque revision reopen, formatting/JSON/query/environment/DB plaintext 비노출.
- `TestRevokedCredentialRequiresReplacement`: reopen 뒤 `revoked → required` 및 `revoked → ready` 거부, 실패 시 snapshot 보존, 실제 credential 교체 후 `required → ready` 성공. `PublishAccount`는 폐기 상태를 해제하지 않고 `ReplaceCredential`만 새 revision과 함께 해제한다. Review 수정의 red/전체 test/vet/구조 로그는 같은 tmp의 `fix-red.log`, `fix-go-test.log`, `fix-go-vet.log`, `fix-structure-report.json`, `fix-structure-stderr.log`다.
- 기존 journal/manifest migration과 전체 `go test ./...`, `go vet ./...`, gofmt 및 freshly built `structurecheck -root .` 통과. 구조 검사에는 기존 Flow soft warning만 남는다.
- 로그: relay session `M5-T05-49e0f4da2972/tmp/`의 `red.log`, `go-test.log`, `go-vet.log`, `structure-report.json`, `structure-stderr.log`. 다른 OS native/compile-only 및 실제 provider 호출은 미수행이다.

다음 Flow reservation 작업은 `AccountSnapshot.ID`, `Spec.Provider`, `Spec.QuotaGroup`, model과 운영 cap을 소비한다. Studio는 capacity counter/settlement authority를 복제하지 않는다. 외부 호출/effect나 미정산 예약은 이번 작업에서 생성하지 않았다.
