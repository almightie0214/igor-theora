# M5-T40 — 검증된 OAuth grant만 실행 바인딩으로 수락

GitHub 추적: [M5-T40 #126](https://github.com/almightie0214/igor-theora/issues/126).

이 보완은 T31의 새 `BindPreparedGrant` 경계에서 historical API-key ready 계정도 성공하는 F-T31-01을 해소한다. T32 완료 뒤 T33 앞에 수행하며 기존 완료 체크와 ID는 유지한다. 담당 owner는 Studio의 grant authorization이다. 전체 M5 마감이나 실제 OAuth HTTP 송신 성공의 판정이 아니다.

## 근거와 범위

- Finding 원본: T31 `0fe2ce404938920b7d5534e4de3acbb0a18d5c27`, `internal/studio/grant_refresh.go`의 `BindPreparedGrant`와 `sameGrant`. 후자는 equality와 AuthReady만 확인하여 양쪽 PrincipalRef가 비어 있어도 통과한다. `claimRefresh`는 같은 상황을 거부한다.
- Supported legacy account snapshot은 active/ready와 CredentialRevision을 가지지만 verified principal이 없다. 그런 snapshot의 조회·과거 실행 기록은 계속 허용하되, 새 OAuth actual authorization binding으로 승격해서는 안 된다.
- 먼저 읽기: [OAuth Task 계약](M5-STUDIO-OAUTH-TASKS.md)의 T28/T31/T35, [grant 갱신 정본](../studio-grant-refresh.md), [OAuth 수정안](M5-STUDIO-OAUTH-REMEDIATION.md), `accounts_schema.sql`, `oauth_grants.go`, `grant_refresh.go`, 현재 `BindPreparedGrant` 소비자.

## 완료 조건

1. 현재 stored account와 prepared snapshot의 기존 active/auth/generation/principal/credential·unknown-refresh 검증을 유지하고, verified OAuth principal 및 불변 OAuth credential metadata가 일치하는 경우에만 새 binding을 반환한다. Empty principal, legacy credential kind, metadata 누락·account/principal/generation 불일치는 거부한다. 공개 DTO의 문자열만으로 검증된 OAuth 상태를 새로 만들지 않는다.
2. 기존 legacy ready account의 Account 조회와 persisted bytes/digest/readback은 보존한다. 거부를 위해 옛 계정·metadata·receipt·refresh claim·Flow hold를 수정/삭제하거나 API-key 실행을 OAuth로 재전송하지 않는다.
3. 좁은 red/green 회귀로 legacy ready readback 성공과 새 OAuth binding 거부를 함께 확인한다. 실제 trusted activation fixture의 정상 grant와 refresh winner binding은 성공을 유지하며, revoke/disable/stale/refresh_unknown 거부도 보존한다. Corrupt/missing metadata fixture는 test-only이며 production DB seed나 native credential 사용을 허용하지 않는다.
4. 파일 DB reopen에서도 동일 경계를 확인한다. 변경한 grant/binding 관련 focused 회귀와 새 exact-tree checker build/direct run의 stdout JSON·stderr·명시 exit를 보존하고 독립 검토를 받는다. 전체 suite는 새 구체적 근거가 없으면 반복하지 않는다.
5. `docs/studio-grant-refresh.md`에 actual authorization과 historical readback의 구분을 갱신한다. T31 원 finding과 고정 재현·수정 source hashes를 인계한다. Worker가 TASKS/CURRENT_STATE의 완료 체크를 직접 갱신하지 않는다.

## 제외와 인계

OAuth acquisition/refresh 프로토콜 변경, provider 활성화, 일반 계정 UI, Flow capacity·scheduler, T33 budget/T35 dispatch의 선행 구현과 generic abstraction 추가는 제외한다. Single-flight winner ancestry 우려는 유해 동작이 확인되지 않아 이번 보완에 포함하지 않는다. 기존 파일/함수/CC/nesting 상한을 지킨다.

T40 개별 검토·구조 gate·exact reviewed tree·non-force 통합/ref 확인 뒤 T33–T39로 이어간다. 마지막 실행 종료선은 T39다. 모든 보완을 포함한 전체 M5 검토 뒤 사용자 마감 승인을 다시 받으며 M6는 자동 시작하지 않는다.
