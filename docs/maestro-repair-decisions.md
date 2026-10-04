# Maestro conflict 결정 — common Investigation plan

Integration conflict의 의미적 복구 방향은 이제 별도 Maestro repair controller/table이 아니라 common
Investigation의 Conductor proposal로 표현된다. 이 문서는 그 bounded decision 경계를 설명한다.

## Conductor가 결정하는 것

Conflict source는 `InvestigationSource.Conflict`로 Flow에 이미 보존되어 있다. Maestro의
`ReconcileInvestigations`는 일반 Investigation과 같은 경로로 source를 요청하고, Crew의
`maestro-conductor` Role을 Studio normal loop에서 실행한다.

Conductor의 accepted output은 일반 `repair_proposal` Artifact 안의 `InvestigationPlan`이다.
Conflict에서는 `InvestigationPlan.Conflict.Action`만 추가로 가진다.

현재 bounded action은 policy가 허용한 범위 안의 다음 의미다.

- `reprepare`: 기존 implementation을 유지하고 최신 target으로 새 Prepare부터 시작한다.
- `original_implementer_resume`: 원 Implementer lineage/workspace를 이어받는 ordinary Fix를 요청한다.
- `isolated_fixer`: 독립 Fixer Lane/workspace의 ordinary Fix를 요청한다.
- common `observe` / `user_decision`: 새 repair branch를 만들지 않고 재관측 또는 사용자 판단을 기다린다.

모델은 raw Graph delta, node ID, 새로운 scope/authority, Git ref mutation이나 Reviewer pass를 지정하지 않는다.

## 현재 owner proof

Accepted proposal을 Flow에 적용할 때 Bridge는 Flow가 직접 읽을 수 없는 현재 owner observation만
조합한다.

- current target head
- Fix action의 source Studio implementation/finalizer lineage
- 현재 Crew/delegation authority에 맞는 provenance

Flow는 이 proof를 자기 store의 source notification, accepted analysis/proposal, graph revision,
ConflictRepairPolicy, scope, remaining repair budget와 effect state에 다시 대조한다. Head, revision,
lineage나 authority가 달라졌으면 stale proposal을 실행하지 않고 common `revise_plan`으로 돌린다.

Bridge나 Maestro가 이 검사를 대신하거나 conflict stage를 전진시키지 않는다.

## Fix assignment는 별도 Maestro 명령이 아니다

Fix action이 수락되면 Flow workflow가 기존 deterministic `development.triage` producer를 추가해 real
`flow.development.fix_assignment` Artifact를 만든다. Assignment는 accepted common Investigation과
proposal digest를 pin하며 가짜 Review를 사용하지 않는다.

Studio의 실제 Fix admission/workspace/model/finalization은 일반 개발 owner 경계를 그대로 사용한다.
따라서 Maestro 결정은 Fix 성공, Gate pass, Review pass, Publish 또는 Task 성공이 아니다.

## Durability와 replay

Common Investigation의 source/analysis/proposal/decision과 command receipt가 durable authority다.
Maestro process가 재시작돼도 별도 `maestro_conflict_repairs` row나 sealed repair command를 복원하지 않는다.
`ReconcileInvestigations`가 기존 common state를 읽고 같은 command receipt를 회수한다.

이미 owner receipt가 존재하는 Studio 실행은 원 실행의 reconciliation에서 먼저 소비한다. 새 model/tool/Git
effect를 시작하기 전에 현재 Flow execution authority와 Studio authority를 다시 확인한다.

## 안전 경계

- current H가 바뀐 Fix proposal: stale Fix를 적용하지 않는다. policy가 허용하면 새 `reprepare` plan을
  만들 수 있지만 이전 plan receipt를 수정하지 않는다.
- unknown target effect: reconciliation 우선이며 새 repair/publish authority를 만들지 않는다.
- exhausted repair/round 또는 policy 밖 action: source는 incomplete/parked로 남고 새 Fix를 만들지 않는다.
- Goal 의미/scope/authority/integration policy 확대: 자동 conflict repair 범위 밖이다.
- independent Review와 fresh Gate는 repair 이후에도 필수다.

## 회귀 근거

- `TestInvestigationConflictUnsafeFixReplansWithoutGraphMutation`
- `TestInvestigationConflictPolicyAndEffectFencesReplan`
- `TestInvestigationRejectsUnverifiedPlansAndReplans`
- `TestInvestigationApplyStorageFailureAndReopenReplay`
- `TestSessionConflictCommonInvestigationPipeline`
- `TestConflictProductionReceiptTakeover`

Legacy `incident.DecideRepair`, `DeliverRepair`, `ReconcileRepairs`, `maestro_conflict_repairs`와 dedicated
repair controller/delivery/peer lifecycle은 현재 contract에 없다.
