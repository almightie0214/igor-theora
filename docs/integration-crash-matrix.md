# Integration / conflict crash matrix

이 문서는 현재 integration publication과 common conflict recovery의 crash 경계를 요약한다.
정본은 [단일 실행·복구 계약](execution-recovery-contract.md), [conflict source](integration-conflict-notifications.md),
[common Investigation](flow-conflict-analysis.md), [conflict workflow](flow-conflict-repair.md),
[publish](integration-publish.md)다.

DB transaction의 idempotency만으로 외부 Git/model/tool 효과가 exactly-once라고 가정하지 않는다.
각 owner의 intent/receipt와 현재 ExecutionID authority, expected-old-head/ref를 함께 사용한다.

## Conflict source와 common Investigation

| 경계 | 보존해야 할 authority | 복구 규칙 | 대표 회귀 |
| --- | --- | --- | --- |
| Prepare conflict notification/source commit 전 | 원 Prepare Run/result, target/implementation 입력, effect state | 부분 notification/source/receipt를 남기지 않고 원 settlement를 재조정 | `TestIntegrationConflictRollback` |
| common source commit 후 응답 유실 | `InvestigationSource.Conflict`, notification, sealed conflict receipt | 동일 result replay는 같은 source/receipt를 반환; 두 번째 consumer를 만들지 않음 | `TestIntegrationConflictCreatesCommonInvestigationAndReleasesSettledReservation` |
| unknown target effect | 원 operation/intent bytes와 실제 live writer | 실제 writer 종료 전 점유 유지, retired 예약은 join 뒤 release; unknown 이력은 보존 | `TestIntegrationConflictUnknownEffectKeepsTargetProtected` |
| common Investigation apply write 중 crash | accepted proposal/digest와 원 graph revision | decision/Graph/receipt를 한 transaction으로 rollback/replay | `TestInvestigationConflictApplyRollsBackGraphWhenDecisionWriteFails`, `TestInvestigationApplyStorageFailureAndReopenReplay` |
| current head/revision/lineage 변화 | 원 conflict bytes와 accepted proposal은 immutable | stale Fix plan은 common replan; 새 head는 fresh Prepare에서 다시 관측 | `TestInvestigationConflictUnsafeFixReplansWithoutGraphMutation` |
| non-resuming decision / successor 없음 | parked source와 original Task history | 새 Fix를 만들지 않아도 settled conflict reservation은 release된 상태 유지; Task success 합성 금지 | `TestConflictInvestigationParkReleasesSettledReservationWithoutSuccessor` |

Known-settled conflict reservation은 common source settlement에서 release한다. 이 release는 conflict가 해결됐다는
뜻이 아니라, 이미 effect가 settled인 과거 Prepare가 target queue를 장기간 독점하지 않게 하는 것이다.
Unknown은 결과 이력이며 durable lock이 아니다. 현재 round의 queue 순서와 실제 live writer의 exact key 경합은 유지한다.

## Fix / finalization의 원 receipt와 새 시도

Conflict Fix는 normal assignment와 Studio finalization을 사용한다. Receipt 저장 뒤 Flow
관찰 전에 중단되면 원 receipt를 원 실행 이력에 정산한다. 종료된 ID를 재획득하거나 늦은
결과로 현재 WorkUnit acceptance를 바꾸지 않는다. 필요한 복구는 현재 Start·scope·retry·누적
예산에 따라 새 ID로 승인한다. 원 model/Tool/Git 효과는 재실행하지 않는다.

과거 takeover 테스트 기록은 당시 candidate의 근거다. 현재 candidate는 동일 ID 중복 dispatch
거절, 새 ID의 자동 복구, E1 늦은 결과·usage의 원 예약 한정 정산과 E2 무변경을 검증해야 한다.

## Fresh candidate / head movement

Fix/reprepare 뒤에는 항상 fresh Prepare → Gate → independent Review가 필요하다.

| 시점 | 금지되는 재사용 | 대표 회귀 |
| --- | --- | --- |
| Investigation 중 target H 변화 | stale conflict Fix plan | `TestInvestigationConflictUnsafeFixReplansWithoutGraphMutation/moved head` |
| Fix 중 target H 변화 | Fix 이전의 conflict H를 publication validation으로 사용 | `TestInvestigationConflictFixUsesCommonAnalysisAndOwnerLineage`, `TestSessionConflictCommonInvestigationPipeline`의 fresh Prepare/Gate/Review chain |
| Review 뒤 H 변화 | old candidate/Gate/Review pass | `TestIntegrationHeadChangePlansFreshReviewRound`, `TestIntegrationHeadChangeSameTreeRequiresNewHeadReview`, `TestIntegrationHeadChangeRejectsOldRoundArtifactBindings` |

같은 tree라도 target head가 달라지면 이전 Review를 publication authority로 재사용하지 않는다.

## Same-target concurrency

Conflict source가 known-settled 상태로 Investigation/model을 기다리는 동안 같은 target의 독립 Task는 candidate
Prepare/Gate/Review까지 진행할 수 있다. 실제 ref publication은 normal integration reservation과
expected-old-head로 직렬화된다.

`TestConflictWaitAllowsSameTargetSiblingPrepareAndReview`는 원 conflict Task가 incomplete/parked인 상태에서
same-target sibling이 Prepare → Gate → independent Review readiness까지 전진하고, Publish claim에서 target
reservation을 얻는 것을 검증한다.

## Publish / confirmation

Publication은 exact reviewed candidate와 expected old target head에 묶인 one-shot mutation authority다.

- intent/receipt write failure: `TestIntegrationIntentAtomicReceiptFailure`
- head-change atomic replay: `TestIntegrationHeadChangeAtomicSettlementAndReplay`
- Git response lost after actual ref mutation: `TestDevelopmentLostPublishResponseReconcilesAfterReopen`
- confirmation write failure: `TestIntegrationConfirmationRollback`
- confirmed conflict source completion fences: `TestConfirmedCommonConflictSourceRequiresExactActionTargetAndEffects`,
  `TestConfirmedCommonConflictFixActionsRequireTheirTriageLineage`,
  `TestConfirmedCommonConflictSourceKeepsParkedSourceWithPendingEffects`

Unknown publication은 blind push retry를 허용하지 않는다. 원 intent와 실제 ref를 먼저 관측하고, exact target
confirmation 뒤에만 Task/completion projection을 전진시킨다.

Exact M은 효과 확인, exact H는 현재 Start와 원 intent 권한 아래 expected-old CAS 재시도,
foreign commit은 새 candidate/review chain으로 전환한다. 관측 불가·symbolic ref·남은 crash fence는
미확정 상태와 해당 자원 보호를 유지한다. 재관측을 최초 dispatch의 `NotStarted`로 바꾸지 않는다.
`TestProjectPublicationExpectedHeadRetriesOriginalIntentOnStart`, `TestIntegrationRefConflictCreatesFreshCandidatePreservingResult`,
`TestRetryIntegrationRejectsAuthorityRevocationAndExpectedOldRace`가 이 경계를 검증한다.

## Owner 분리

- Flow: Project/ExecutionID/Graph/result/integration reservation/confirmation과 common Investigation receipt.
- Studio: model/tool/process/workspace/Git operation와 usage/finalization receipt.
- Crew: Agent/Role/Tool authority.
- Maestro: Watchdog + common Investigation orchestration. conflict 전용 repair progress writer가 아님.
- Bridge: typed owner proof와 transport/composition. crash 뒤 stage를 해석하거나 DB를 고치지 않음.

Legacy `flow_conflict_analyses`, `flow_conflict_repairs`, conflict 전용 Maestro repair table/runner,
`AcknowledgeIntegrationConflict`, `RequestConflictAnalysis`, `ApplyConflictRepair`, `ReadConflictRepair`는 현재
crash recovery contract의 authority가 아니다.
