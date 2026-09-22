# Flow conflict workflow 적용

Conflict 복구의 Graph 적용은 별도 `ApplyConflictRepair` lifecycle이 아니라 common
`Root.ApplyInvestigation` transaction 안에서 수행된다. Domain-specific validation은 남지만 lifecycle writer,
receipt와 progress owner는 common Investigation/Flow kernel 하나다.

## 입력과 authority

Trusted development graph는 `ConflictRepairPolicy`에 policy/scope/authority/budget reference와
허용 action을 고정한다. 횟수 count는 repair admission authority가 아니며 실제 resource budget과 current scope·effect·authority를 각각 검증한다.

accepted conflict plan은 다음을 임의로 바꿀 수 없다.

- source Project/Goal/Task/Prepare Run과 immutable conflict notification/evidence
- accepted common Investigation Run/proposal Artifact/digest
- current execution graph revision과 policy/scope membership
- unresolved target effects와 reservation ownership
- source implementation/finalization provenance
- Fix action에 필요한 current Studio lineage

Bridge의 owner proof는 현재 target head와 Studio provenance를 공급한다. Flow는 이 값과 자기 store의
source/policy/graph/effect를 함께 검증한다. 모델 proposal이나 Bridge 판단만으로 Graph를 바꾸지 않는다.

`ConflictRepairCommand`/`ConflictRepairMaterial` 같은 내부 타입은 bounded domain validation packet으로
남을 수 있지만 public repair lifecycle이나 두 번째 progress store를 의미하지 않는다.

## Common Apply 결과

### `reprepare`

accepted Investigation에서 source semantic round를 유지한 fresh Prepare → Gate → Review → Publish attempt를 만든다. source conflict의
implementation/evidence는 보존하며 이전 preparation/gate/review Artifact를 새 attempt에 재사용하지 않는다.

### `original_implementer_resume` / `isolated_fixer`

accepted Investigation 뒤 기존 deterministic `development.triage` producer를 연결한다.

```text
common Investigation
→ development.triage
   inputs: exact repair_proposal + original implementation
   output: flow.development.fix_assignment
→ ordinary DevelopmentFix
→ ordinary finalization
→ fresh Prepare → Gate → independent Review → Publish
```

triage의 sealed `fix_assignment`가 수락되고 Fix successor가 설치되는 transaction에서만 semantic round가 증가한다.

Fix Node의 input contract는 항상 `flow.development.fix_assignment`다. Conflict 때문에
`repair_proposal`을 직접 Fix assignment로 사용하지 않고, `Node.ConflictRepair` metadata도 만들지 않는다.

### 비재개 결정

`user_decision`/observe 등 common non-resuming decision은 새 Fix/Prepare branch를 만들지 않는다.
원 conflict source/Task는 incomplete/parked로 남는다. 이미 settled임이 증명된 target reservation은 source
settlement에서 release되어 있으므로 successor가 없다는 이유로 다시 점유하지 않는다. Unknown effect는
반대로 release하지 않는다.

## Atomicity와 replay

accepted proposal 검증, Graph revision, common Investigation decision과 command receipt는 같은 Flow
transaction에 있다. write 실패는 graph mutation까지 rollback한다. Exact replay는 기존 decision을 반환하며
새 branch/producer를 중복 생성하지 않는다.

별도 `flow_conflict_repairs` table, repair delivery receipt, Bridge/Maestro progress loop는 없다.

## 완료와 publication

원 parked conflict source는 Fix 성공만으로 completed가 되지 않는다. 이후 exact branch가 fresh
Prepare/Gate/Review를 통과하고 normal non-force publish가 target ref에서 확인된 뒤에만 Flow가 current
projection에서 historical source를 skip할 수 있다.

그 completion도 다음을 인증한다.

- accepted common Investigation source/decision/action
- successor round/branch/target
- Fix action이면 deterministic assignment producer → Fix lineage
- source 및 target effect가 settled인지
- exact publication confirmation

pending/unknown effect가 남으면 source를 완료 처리하지 않는다.

## 회귀 근거

- `TestInvestigationConflictReprepareApplyReplayUsesCommonReceipt`
- `TestInvestigationConflictFixUsesCommonAnalysisAndOwnerLineage`
- `TestInvestigationConflictApplyRollsBackGraphWhenDecisionWriteFails`
- `TestConfirmedCommonConflictRepairCompletesWithoutRewritingSource`
- `TestConfirmedCommonConflictSourceRequiresExactActionTargetAndEffects`
- `TestConfirmedCommonConflictFixActionsRequireTheirTriageLineage`
- `TestConfirmedCommonConflictSourceKeepsParkedSourceWithPendingEffects`
- `TestConflictInvestigationParkReleasesSettledReservationWithoutSuccessor`
- `TestConflictWaitAllowsSameTargetSiblingPrepareAndReview`

Legacy `ApplyConflictRepair`, `ReadConflictRepair`, `Node.ConflictRepair`와 `flow_conflict_repairs`는 현재
실행 계약에 없다.
