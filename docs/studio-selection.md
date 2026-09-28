# Studio provider rotation과 선택 receipt

Studio의 versioned 정책과 Studio-native operation identity를 설명한다. 의미 정본은 [provider 선택 정책](provider-accounts-and-rotation.md#4-provider별-선택-정책)이다.

## 정책 command와 admission

- `Store.PublishRotation(ctx, PolicyCaller, RotationCommand)`은 provider별 immutable revision을 발행한다. 최초 expected revision은 0이고 update는 최신 revision CAS다. 지원 catalog가 있는 `openai`만 받는다.
- `PolicyCaller`는 인증된 서버 composition이 구성한다. client JSON이나 Model/Tool payload에서 만들지 않는다. principal과 administrator 권한을 검사하고 `(principal, command)`의 동일 payload에는 원래 snapshot을 반환한다. 다른 payload와 stale CAS는 `ErrConflict`다.
- `Store.Rotation`은 같은 관리자 경계를 요구한다. revision 0은 최신, 양수는 보존된 revision 조회다. 초기 정책을 발행할 때 `RotationContinuity`를 사용한다. 미발행 정책을 자동 생성하지 않는다.
- Crew `Route.Policy.ID`는 provider identity (`openai`), `Revision`은 양의 십진 revision 문자열이다. `SelectCall`은 저장된 RunManifest의 Crew route를 읽으므로 provider/model/approved pool/fixed account/policy revision을 현재 설정으로 덮어쓰지 않는다. 새 revision을 사용하는 새 Run은 새 Crew 설정과 admission을 거친다.
- account의 현재 active/auth/credential/model/capability/운영 cap을 후보 단계에서 검사한다. dispatch 직전의 재검사와 secret 회수는 HTTP executor가 별도로 수행해야 한다.

## 선택과 operation 소유권

`Store.SelectCall(ctx, SelectionCommand)`은 Lane/Run scope를 확인하고 선택과 Studio operation identity를 한 transaction에서 저장한다. Bridge reservation callback이나 Flow call hold는 없다. HTTP intent 작성 전에는 같은 Studio evidence와 현재 NodeRun claim guard를 다시 검사한다.

- 연속성 우선: 같은 Run의 직전 계정이 현재 후보이면 유지한다. 아니면 priority 내림차순, stable AccountID 오름차순이다.
- 순차 분산: stable AccountID 순서의 현재 후보에 provider/policy revision별 cursor를 적용한다.
- 여유 우선: Flow account hold/capacity의 비율을 비교하고 동률은 priority, stable AccountID 순서다. provider/group/model도 모두 가용해야 한다. 원격 quota를 추정하지 않는다.
- 고정 계정: admission의 `FixedAccount`만 검사하며 pool/provider/model fallback을 하지 않는다. 후보가 없으면 `ErrAccountUnavailable`이다.

Studio는 실제 provider quota/reset, catalog, account, credential, authority와 budget을 검사한다. 선택 receipt는 dispatch 권한이 아니며, committed HTTP intent와 current claim guard가 전송 경계를 이룬다.

## Crash와 중복 요청

1. Studio transaction에서 선택 intent, account/credential revision, policy revision, cursor와 immutable operation binding을 함께 저장한다.
2. binding은 Project/NodeRun/AgentRun/invocation/dispatch/route/epoch/token을 모두 포함한다.
3. 재시작은 같은 Studio receipt를 읽고, intent가 있으면 HTTP를 다시 보내지 않는다.

동일 selection의 concurrent replay는 cursor를 한 번만 전진시킨다. receipt는 증거이지 두 번째 dispatch 권한이 아니다.

예약 경쟁에서 `capacity_wait`가 durable하게 연결되면 같은 invocation/dispatch의 `Attempt`를 정확히 1 증가시키고 실패한 계정을 제외해 현재 후보의 다음 계정을 즉시 검사한다. 이 시도는 HTTP retry나 availability wait가 아니며 현재 계정 수를 넘겨 반복하지 않는다. 예약 성공, 미확인 응답 또는 미저장 receipt에는 attempt 증가를 거부한다. 후보를 모두 소진하면 계정별 auth·quota·catalog·capacity·quarantined 정산 근거를 Studio에 보존하고 Flow의 기존 Task 취소 경계로 반환한다.

## 검증 evidence

M5-T08 base: `7c3bb92386c150a6405d371ea307acea66deb828`. 변경은 `internal/studio/rotation*`, `selection*`, `store.go`, `internal/flow/call_availability.go`, `internal/bridge/selection*`와 이 문서다. 최종 tree identity와 integration은 relay가 소유한다.

- `TestRotationPolicyRevision`: 권한 거부, CAS, command replay, stale update, pinned/latest reopen.
- `TestSelectionLoweredCapRejectsConcurrentAdmissions`: 양수 cap 감소 뒤 기존 hold/replay 보존과 동시 새 선택 거부. atomic reservation port를 사용하는 local fixture다. Review 수정 전에는 hold가 1에서 2로 증가하는 실패를 확인했다. 수정 gate 로그는 같은 tmp의 `fix-red.log`, `fix-go-test.log`, `fix-go-vet.log`, `fix-structure-report.json`, `fix-structure-stderr.log`다.
- `TestSelectionCrashReplayAndPinnedPolicy`, `TestSelectionBeforeReserveCrashAndFixedUnavailable`: SQLite reopen, reserve 전·후 fault injection, immutable invocation/policy, 고정 계정 대기.
- `TestSelectionPolicies`, `TestSelectionConcurrentReplayAdvancesOnce`, `TestSelectionRaceWaitRefreshAndUnknownBlocks`: stable tie, headroom, concurrent cursor, race 후 refresh와 unknown 교체 거부.
- `TestCallOperationEvidence*`: no-send, intent-only, response replay, retry record와 supervisor purpose가 Studio operation evidence에 남고 HTTP가 재전송되지 않음을 검증한다.

Windows native `go test ./...`, `go vet ./...`, gofmt와 freshly built `structurecheck -root .`를 실행한다. 로그는 relay session `M5-T08-7c3bb92386c1/tmp/`의 `red.log`, `focused.log`, `go-test.log`, `go-vet.log`, `structure-report.json`, `structure-stderr.log`다. 다른 OS와 실제 provider 호출은 미수행이다. 다음 HTTP 작업은 이 binding과 reservation을 소비하되 durable dispatch intent, 현재 credential 재검사와 Flow 정산을 추가해야 한다.
