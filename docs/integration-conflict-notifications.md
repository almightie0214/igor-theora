# Flow integration conflict 알림

Flow가 소유하는 durable conflict outbox와 receipt의 현재 public boundary를 설명한다.
Maestro incident 생성, Conductor dispatch, repair admission과 resource 해제는 이 API의 권한이 아니다.
설계 정본은 [Maestro bootstrap conflict 복구](maestro.md#bootstrap-integration-conflict-복구)다.

## Source 기록

[PrepareIntegrationArtifact](../internal/bridge/preparation.go)는 Studio가 보존한
`PreparationFailureReference`와 `IntegrationConflictEvidence`를 preparation Artifact에 담는다.
H, C, merge bases, strategy, preparation Run과 effect 관측을 정규화하며 원본 conflict 종류·경로·Git
진단은 digest-bound Studio reference에 남긴다. Flow는 Git object를 열거나 Maestro store를 쓰지 않는다.

Target-managed Prepare의 `conflict` 결과를 정산하면
[settleFreshResult](../internal/flow/settle_transaction.go)가 다음을 한 transaction에 저장한다.

- source Project/Goal/Task/Node/Run/Result와 graph revision에 묶인 notification
- 현재 target 예약 identity, physical target, H/C/merge-base 및 원본 evidence reference
- Run/Node park와 Task projection, result digest, event, command receipt

`Class=success, EffectState=settled`의 business result는 정상 경로에서 `SettleDevelopmentResult`로 처리한다.
검증된 expansion revision과 evidence는 저장하지만 Prepare/Run을 성공으로 바꾸지 않는다.
미정산 effect는 `Class=effect_unknown, EffectState=unknown, Outcome=conflict`와 동일 preparation
output을 `Settle`로 전달한다. 이 경로는 기존 slot quarantine을 보존하며 Artifact 성공 게시나
새 development revision을 만들지 않는다. 알리기 위해 effect를 `settled`로 위조하면 안 된다.

Notification identity는 `commandDigest("integration_conflict", [project, run, result])`의 hex다.
동일 result의 재전송은 기존 settlement receipt를 반환하므로 notification을 다시 만들지 않는다.
Development template은 Git 통합 대상을 필수로 가지며 같은 대상의 예약과 정규화 conflict 계약을 따른다. 일반 Node의 outcome 이름이 conflict인 경우에는 개발 통합 경로로 승격하지 않는다.

## 조회와 acknowledgment

[QueryIntegrationConflicts / AcknowledgeIntegrationConflict](../internal/flow/integration_conflict_delivery.go)는
Flow reopen 직후 runtime initialization 없이 사용할 수 있다.

```go
pending, err := root.QueryIntegrationConflicts(ctx, project, true)
// 각 source를 소비자가 자기 store에 durable하게 수락한 뒤:
receipt, err := root.AcknowledgeIntegrationConflict(ctx,
    flow.AcknowledgeIntegrationConflictCommand{
        Project: project, CommandID: commandID,
        Identity: notification.Identity, Revision: notification.Revision,
        Incident: maestroIncidentID,
    })
```

`pendingOnly=true`는 아직 receipt가 없는 source를 event 순서로 반환한다. `false`는 ack된 source도
receipt와 함께 반환한다. 조회는 read-only이고 다른 Project의 record를 반환하지 않는다.
소비자는 source의 immutable revision과 별도로 `QueryBundle`의 최신 revision을 확인한다.
notification의 H는 원본 관측이며 현재 Git head를 다시 읽었다는 증거가 아니다.

Ack는 source revision과 opaque Maestro incident identity를 한 번 고정한다. 동일 command 또는
새 command ID로 재전송해도 같은 receipt를 반환한다. 다른 Project/source/revision 또는 이미
고정된 incident 변경은 거부한다. Receipt/event/command 저장 실패는 함께 rollback한다.
Ack는 incident 해결, Task 성공, repair dispatch 또는 effect 정산의 증거가 아니다.
Target 예약은 계속 보존하며 해제·quarantine 정산은 별도 effect-aware 경계가 담당한다.

## 검증과 후속 경계

M7-T06 기준 base는 `94974e2307445f7843f63d3cb8888815aa03b511`이다.

- `go test ./internal/flow ./internal/bridge`: restart, 재전송, forged evidence, ack scope,
  notification/receipt 실패 주입, Node/Task park와 slot/target 예약 보존을 검증한다.
- `go test ./internal/studio -run TestDeveloperLoopReviewedPublicationReady`: 현재 target-managed
  개발 경로의 정규화 conflict와 Flow 예약 정산 뒤 독립 후보 진행을 검증한다. Bridge preparation test는 실제 Git conflict 원본과 정규화 evidence를 대조한다.
- `go vet ./...`와 `structurecheck -root .`를 실행한다.

검증 로그와 structure JSON/stderr는 relay가 제공한 M7-T06 session `tmp`에 저장한다.
전체 `go test ./...`는 Studio suite 시간 제한과 Bridge lease timing 실패가 있어, Bridge를 재실행하고
Studio를 `^Test[A-M]`, `^Test[N-Q]`, `^Test[R-Z]`로 나누어 모두 통과시켰다. Windows native 검증이며
다른 플랫폼 실행을 의미하지 않는다.

[Flow conflict 분석 admission](flow-conflict-analysis.md)은 이 source identity/receipt를 소비하여
analysis Node를 원자적으로 연결한다. M7-T08의 Maestro incident 저장과 repair 실행은 별도 owner 경계다.
