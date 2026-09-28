# Studio provider rotation과 선택 receipt

Studio의 versioned 정책과 Studio-native operation identity를 설명한다. 의미 정본은 [provider 선택 정책](provider-accounts-and-rotation.md#4-provider별-선택-정책)이다.

## 정책 command와 admission

- `Store.PublishRotation(ctx, PolicyCaller, RotationCommand)`은 provider별 immutable revision을 발행한다. 최초 expected revision은 0이고 update는 최신 revision CAS다. 지원 catalog가 있는 `openai`만 받는다.
- `PolicyCaller`는 인증된 서버 composition이 구성한다. client JSON이나 Model/Tool payload에서 만들지 않는다. principal과 administrator 권한을 검사하고 `(principal, command)`의 동일 payload에는 원래 snapshot을 반환한다. 다른 payload와 stale CAS는 `ErrConflict`다.
- `Store.Rotation`은 같은 관리자 경계를 요구한다. revision 0은 최신, 양수는 보존된 revision 조회다. 초기 정책을 발행할 때 `RotationContinuity`를 사용한다. 미발행 정책을 자동 생성하지 않는다.
- Crew `Route.Policy.ID`는 provider identity (`openai`), `Revision`은 양의 십진 revision 문자열이다. `SelectCall`은 저장된 RunManifest의 Crew route를 읽으므로 provider/model/approved pool/fixed account/policy revision을 현재 설정으로 덮어쓰지 않는다. 새 revision을 사용하는 새 Run은 새 Crew 설정과 admission을 거친다.
- account의 현재 active/auth/credential/model/capability와 실제 provider 관측을 후보 단계에서 검사한다. dispatch 직전의 재검사와 secret 회수는 HTTP executor가 별도로 수행해야 한다.

## 선택과 operation 소유권

`Store.SelectCall(ctx, SelectionCommand)`은 Lane/Run scope를 확인하고 선택과 Studio operation identity를 한 transaction에서 저장한다. Bridge reservation callback이나 Flow call hold는 없다. HTTP intent 작성 전에는 같은 Studio evidence와 현재 NodeRun claim guard를 다시 검사한다.

- 연속성 우선: 같은 Run의 직전 계정이 현재 후보이면 유지한다. 아니면 priority 내림차순, stable AccountID 오름차순이다.
- 순차 분산: stable AccountID 순서의 현재 후보에 provider/policy revision별 cursor를 적용한다.
- 고정 계정: admission의 `FixedAccount`만 검사하며 pool/provider/model fallback을 하지 않는다. 후보가 없으면 `ErrAccountUnavailable`이다.

Studio는 실제 provider quota/reset, catalog, account, credential, authority와 budget을 검사한다. 선택 receipt는 dispatch 권한이 아니며, committed HTTP intent와 current claim guard가 전송 경계를 이룬다.

## Crash와 중복 요청

1. Studio transaction에서 선택 intent, account/credential revision, policy revision, cursor와 immutable operation binding을 함께 저장한다.
2. binding은 Project/NodeRun/AgentRun/invocation/dispatch/route/epoch/token을 모두 포함한다.
3. 재시작은 같은 Studio receipt를 읽고, intent가 있으면 HTTP를 다시 보내지 않는다.

동일 selection의 concurrent replay는 cursor를 한 번만 전진시킨다. receipt는 증거이지 두 번째 dispatch 권한이 아니다.

선택 뒤 실제 account/auth/catalog/provider 조건이 비전송 실패로 확정되면 같은 operation evidence에
사유를 남기고 현재 허용 후보 안의 다음 계정을 검사할 수 있다. Committed HTTP intent, 미확인 응답 또는
미저장 receipt가 있으면 새 계정으로 보내지 않는다. 후보를 모두 소진하면 계정별 blocker와 정산 근거를
Studio에 보존하고 Flow의 기존 Task 중단 경계로 반환한다. 계정 수나 priority는 동시 작업 상한이 아니다.

## 검증 evidence

Focused 검증은 rotation revision/CAS, deterministic selection, concurrent cursor replay, fixed-account
거절과 `TestCallOperationEvidence*`의 no-send·intent-only·response/usage replay를 포함한다. 검사는
Studio operation evidence가 restart 뒤 같은 HTTP 요청을 다시 보내지 않고, current claim/credential
재검사가 새 효과 직전에 유지되는지를 확인한다.
