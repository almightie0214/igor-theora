# Conflict Fix 실행과 새 후보

이 문서는 integration conflict에서 **수정 실행 자체**가 기존 개발 Fix 계약을 어떻게 재사용하는지 설명한다.
Conflict의 조사·복구 방향은 [common Investigation](flow-conflict-analysis.md), Graph 적용과 안전 fence는
[Flow conflict workflow](flow-conflict-repair.md), 일반 Fix의 Run/Lane 계약은 [Fix assignment](fix-assignment.md)를 따른다.

Conflict 때문에 별도 Studio runner, 별도 Fix lifecycle, 별도 ReviewVerdict를 만들지 않는다.

## 배정 생산

accepted common Investigation이 `original_implementer_resume` 또는 `isolated_fixer`를 선택하면 Flow는
기존 deterministic `development.triage` producer를 Graph에 추가한다. 이 producer는 exact
`repair_proposal`과 원 `implementation`을 고정 입력으로 소비하고 실제
`flow.development.fix_assignment` Artifact를 만든다.

`FixAssignment`는 source union이다.

- Review source: 기존 accepted Review와 finding coverage를 인증한다.
- Conflict source: `Source`, `Incident`, `Notification`, `AnalysisRun`, `ProposalArtifact`,
  `ProposalDigest`와 `FixLineage`를 인증한다.
- 둘을 동시에 가지거나 둘 다 없으면 invalid다.
- Conflict source에는 가짜 `ReviewVerdict`, finding disposition, `Verification="required"`를 넣지 않는다.

Producer 자체도 일반 Flow Run이다. 이미 settle된 Investigation Run에 나중에 assignment Artifact를
추가하지 않는다. 그렇게 하면 이미 봉인된 결과 digest/output contract와 producer provenance가 바뀐다.

## Admission과 workspace

Bridge는 normal Fix claim에서 `Root.ReadFixAssignment`를 호출하고 그 결과를 Studio `AdmitFix`에 전달한다.
Flow는 assignment Artifact와 producer Run, accepted common Investigation, proposal digest, 원
implementation/finalizer lineage를 다시 인증한다. Bridge는 이 검증을 대신하지 않는다.

Studio는 source 종류와 무관하게 일반 Fix admission/workspace/capture 경계를 사용한다.

- `original_implementer_resume`: 실제 predecessor manifest가 가리키는 원 Implementer의 Lane과 owned
  workspace를 이어받아 **새 Run**을 만든다. terminal predecessor를 rewrite하지 않고 checkpoint와
  cumulative budget lineage를 유지한다.
- `isolated_fixer`: Fixer의 독립 Lane과 독립 owned workspace를 만든다. 원 Implementer의 private
  checkpoint/workspace를 복사하지 않는다.
- park/reopen 뒤 새 시도는 기존 `ContinuationRun`, assignment digest, Crew/workspace/budget fence를 사용한다.

현재 lease와 process/tool authority는 Studio가 계속 검증한다. 과거 allocation receipt나 Flow의
assignment가 physical workspace lease를 대신하지 않는다.

## Capture와 provenance

Fix 모델은 submission만 만든다. 비모델 finalization이 기존 `CaptureFixImplementation` 경로로 clean
commit과 immutable implementation reference를 확정한다. Conflict용 별도 capture 함수나 별도 result
envelope authority는 없다.

새 implementation provenance는 수정 Run/finalizer에 고정되고, 원 implementation tag/object와 terminal
manifest는 바꾸지 않는다. Conflict source에서는 Review correction evidence가 `nil`이며, 그 대신 sealed
Conflict assignment가 source authority다.

## 새 후보와 게시 fence

Fix 성공은 게시 권한이 아니다. 수정 implementation은 반드시 정상 개발 workflow의 fresh
Prepare → Gate → independent Review → Publish를 다시 지난다.

- Prepare가 현재 target head를 다시 관측한다.
- Gate와 Review는 새 candidate/tree에 exact-binding된다.
- Reviewer는 Fixer/Implementer의 private Lane이나 checkpoint를 승인 근거로 사용하지 않는다.
- target head가 바뀌면 이전 Gate/Review는 재사용하지 않는다.
- Publish는 expected-old-head/ref reservation을 가진 normal non-force admission만 사용하고,
  확인되지 않은 ref mutation은 reconciliation 전까지 unknown으로 남긴다.

따라서 Conductor 결정, Fix 성공, implementation capture 어느 것도 Task 성공이나 Publish 허가가 아니다.

## 회귀 근거

현재 경로의 핵심 회귀는 다음 테스트가 고정한다.

- `TestConflictFixConsumesSealedAssignment`, `TestConflictFixActualResolutionAndFreshCandidate`:
  generic assignment 소비, 원/독립 workspace, 새 implementation과 fresh candidate를 검증한다.
- `TestConflictFixRejectsChangedSealedBindings`, `TestConflictFixWorkspaceAndEffectFences`:
  forged source/workspace/effect를 거부한다.
- `TestInvestigationConflictFixUsesCommonAnalysisAndOwnerLineage`:
  common Investigation → deterministic assignment producer → ordinary Fix topology를 검증한다.
- `TestSessionConflictCommonInvestigationPipeline`:
  실제 local Git conflict에서 원 Implementer와 isolated Fixer 모두 fresh Gate/independent Review 및
  non-force publication confirmation까지 정식 product path를 지난다.
- `TestConflictProductionReceiptTakeover`:
  finalization owner receipt 이후 Flow settlement 전 crash/reopen에서도 원 Flow Run의 이력을 정산하고 필요한 새 ID의 시도를 승인하며
  저장된 receipt만 재사용해 model/tool/Git/artifact/usage를 중복하지 않는다.

Legacy `Node.ConflictRepair`, `ReadConflictRepair`, conflict 전용 Studio admission/capture와 별도 repair
progress table은 현재 실행 계약에 존재하지 않는다.
