# Flow integration conflict source와 receipt

Flow가 소유하는 durable integration conflict evidence와 common Investigation source 경계를 설명한다.
Conflict 알림은 별도 Maestro delivery queue가 아니라 원 Prepare settlement의 history이며, 현재 복구 consumer는
common Investigation 하나다.

## Source 기록

`PrepareIntegrationArtifact`는 Studio가 보존한 `PreparationFailureReference`와
`IntegrationConflictEvidence`를 preparation Artifact에 담는다. H, implementation commit C, merge bases,
strategy, preparation Run과 effect 관측을 정규화하고 원본 conflict 종류·경로·Git 진단은 digest-bound
Studio reference에 남긴다.

Target-managed Prepare가 `conflict`를 정산하면 Flow transaction은 다음을 원자적으로 기록한다.

- source Project/Goal/Task/Node/Run/result digest와 graph revision에 묶인
  `IntegrationConflictNotification`
- exact target key/ref, H/C/merge-base와 원 evidence reference
- parked source Run/Node/Task projection
- `InvestigationSource.Conflict` in `flow_investigations`
- source identity에 seal된 `IntegrationConflictReceipt`
- result/event/command receipt
- effect가 settled인 경우 해당 conflict target reservation release

Unknown effect 결과는 source/evidence는 보존하지만 target reservation과 quarantined resource를 해제하지
않는다. Conflict를 알리기 위해 effect를 settled로 바꾸거나 성공 Artifact를 합성해서는 안 된다.

Notification identity는 동일 result replay에서 안정적이며, 원 evidence bytes/digest는 이후 target head가
바뀌어도 rewrite하지 않는다.

## Query는 history다

`QueryIntegrationConflicts(ctx, project, pendingOnly)`는 durable conflict history/query다.

- `pendingOnly=true`는 현재 common receipt가 없는 record만 반환한다. 정상 common settlement 뒤에는
  두 번째 consumer가 없으므로 보통 비어 있다.
- `pendingOnly=false`는 sealed receipt가 있는 history까지 반환한다.
- query는 runtime 초기화 없이 reopen 뒤 읽을 수 있고 다른 Project source를 노출하지 않는다.

별도 `AcknowledgeIntegrationConflict` command는 없다. 과거의 “Maestro incident를 만든 뒤 ack” 흐름은
같은 conflict에 두 consumer를 만들고 receipt/order를 중복 정의하므로 제거됐다.

## Reservation과 다음 단계

Known-settled conflict의 target reservation은 common source/receipt와 같은 transaction에서 release된다.
따라서 Investigation/model 대기 중에도 다른 Task는 같은 target의 candidate preparation/Gate/Review까지
진행할 수 있다. 실제 Publish는 normal target reservation과 expected-old-head/ref CAS로 직렬화된다.

Unknown target mutation은 반대로 release하지 않는다. Receipt가 존재하거나 Investigation이 시작됐다는
사실은 effect settlement 증거가 아니다.

Conflict source의 다음 단계는 [common Investigation](flow-conflict-analysis.md)이며, Fix/reprepare 적용은
[Flow conflict workflow](flow-conflict-repair.md)를 따른다.

## 회귀 근거

- `TestIntegrationConflictRollback`
- `TestIntegrationConflictCommonReceiptIsSealedWithSource`
- `TestIntegrationConflictCreatesCommonInvestigationAndReleasesSettledReservation`
- `TestIntegrationConflictUnknownEffectKeepsTargetProtected`
- `TestIntegrationReleaseConflictAllowsIndependentTask`
- `TestConflictWaitAllowsSameTargetSiblingPrepareAndReview`

Legacy acknowledgment API와 별도 conflict-consumer receipt lifecycle은 현재 contract에 없다.
