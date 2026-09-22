---
title: Semantic Round and Operational Attempt Separation - Plan
type: refactor
date: 2026-09-23
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Semantic Round and Operational Attempt Separation - Plan

## Goal Capsule

- **Objective:** 운영자와 Agent가 실제 진전·권한·자원 예산이 남아 있는 개발 작업을 임의의 round 횟수 때문에 중단하지 않고 복구·재검증·수정까지 이어간다.
- **Means:** correction assignment가 정산된 시점만 semantic round를 증가시키고, 운영 재검증은 exact lineage를 가진 same-round attempt로 만든다. (KTD1–KTD4)
- **Authority:** [GitHub issue #323](https://github.com/almightie0214/igor-theora/issues/323), `AGENTS.md`, `docs/agent-run-budget.md`, 현재 Flow/Studio/Bridge owner 계약 순으로 적용한다.
- **Execution profile:** 현재 내부 계약 하나를 source, fixture, 문서, UI/API에 함께 반영한다. migration, compatibility branch, 새 manager와 대체 횟수 cap은 만들지 않는다.
- **Stop conditions:** unknown effect, 살아 있는 child/process, 취소·scope/control 철회, stale authority, Gate hard violation, 명시적 token/cost/provider budget과 no-progress incident는 기존 owner가 계속 차단한다.
- **Delivery:** 이 계획의 U1–U6을 구현·검증하고 독립 리뷰, fresh 구조 gate, non-force 통합과 target ref 확인을 거쳐 #323 PR을 merge한다.

---

## Product Contract

### Summary

개발 workflow에서 `Round`를 correction lineage와 telemetry로만 남긴다. Review·Gate·conflict에서 새 correction assignment가 정산되어 Fix successor가 설치될 때만 round가 증가한다. head change, owner-confirmed Gate continuation, 명시적 integration re-entry와 conflict reprepare는 같은 semantic round 안에 fresh Prepare/Gate/Review/Publish attempt를 만든다.

### Problem Frame

현재 `DevelopmentTemplatePolicy.MaxRounds`는 의미적 수정과 운영 재검증을 같은 횟수 예산으로 취급한다. Gate 미시작 복구나 head 변화 같은 운영 사건이 round를 소비하면 실제 findings를 수정할 권한과 자원 예산이 남아 있어도 `round_exhausted`로 작업이 멈춘다.

같은 round의 여러 attempt를 허용하면 기존 `(BranchID, Round, Stage)` 조회가 더 이상 node를 유일하게 고르지 못한다. cap 삭제와 함께 exact Node, receipt, reservation과 typed edge lineage를 권위로 바꾸지 않으면 과거 candidate·Gate·Review를 재사용하거나 다른 conflict source를 완료 처리할 수 있다.

### Requirements

**Correction lineage**

- R1. `Round`는 accepted correction assignment와 그 assignment를 소비하는 Fix successor가 같은 durable transition에 설치될 때만 1 증가한다.
- R2. Review `changes_requested`, Gate `gate_violation`, conflict Fix action은 각각 새 sealed `fix_assignment`를 생산하고 exact assignment producer를 Fix input으로 고정한다.
- R3. 15회를 넘는 semantic correction도 진전, 현재 권한, settled effect와 명시적 자원 예산이 남아 있으면 계속 진행한다.
- R4. assignment settlement의 exact replay, lost acknowledgement, rollback, reopen과 concurrent duplicate는 round, Graph revision, node chain, Artifact 또는 charge를 중복 생성하지 않는다.

**Operational attempts**

- R5. head change, proven no-start/settled Gate recovery, 현재 `ReenterIntegration`이 허용하는 운영 원인과 conflict `reprepare`는 source semantic round를 유지한 fresh attempt를 만든다.
- R6. fresh attempt는 새 Node/Run, integration reservation, candidate, preparation, Gate와 independent Review evidence를 사용하며 과거 attempt의 publication authority를 재사용하지 않는다.
- R7. 반복된 same-round attempt는 exact Prepare/reservation과 typed control·Artifact edge로 식별하고, `(BranchID, Round, Stage)` 또는 node-local retry ordinal을 attempt identity로 사용하지 않는다.

**Authority, budget, and presentation**

- R8. scope/control, cancellation, Crew authority, effect settlement, live child/process, target reservation과 cumulative Studio resource budget 검사는 cap 제거 뒤에도 독립적으로 유지한다.
- R9. conflict repair는 allowed action, scope, authority, effect와 실제 resource budget으로 판단하며 `MaxRounds`, 파생 `MaxRepairs` 또는 remaining count로 admission하지 않는다.
- R10. public 실행 projection과 UI는 semantic round, derived operational-attempt reference, cumulative/unknown budget, 실제 interruption cause, owner, wake condition과 allowed action을 구분해 표시한다.
- R11. 사용자의 mutation은 기존 Task-scoped `/api/development/wake`를 유지하고 Run, reservation, Gate proof, `BudgetReference`, `MaxRounds`와 cancellation을 public 입력으로 받지 않는다.
- R12. `round_exhausted`와 존재하지 않는 `review_round_exhausted` 계약을 제거한다. `operational_recovery_exhausted`는 owner가 안전한 action 부재를 입증한 경우 외에는 새 replacement reason으로 만들지 않는다.

### Acceptance Examples

- AE1. **Covers R1–R4.** Given Review findings가 수락되고 triage가 assignment를 정산할 때, when response가 유실되어 같은 command를 재전송하면, then 하나의 `Round+1` Fix chain과 원 receipt만 남는다.
- AE2. **Covers R1–R3.** Given 16개 이상의 유효한 correction이 연속 수락될 때, when 각 Fix 뒤 fresh Gate와 Review가 진행되면, then `round_exhausted` 없이 round가 correction마다 정확히 한 번 증가한다.
- AE3. **Covers R5–R8.** Given 한 semantic round에서 head change 또는 settled operational stop이 여러 번 발생할 때, when owner가 매번 현재 근거로 continuation을 허용하면, then 각 attempt는 새 Prepare/reservation/evidence를 갖고 round와 누적 사용량은 유지된다.
- AE4. **Covers R5–R9.** Given conflict `reprepare` 뒤 same-round re-entry가 이어질 때, when exact successor Publish가 확인되면, then accepted Investigation ancestry를 보존한 source만 완료되고 sibling conflict는 parked 상태를 유지한다.
- AE5. **Covers R6–R8.** Given 과거 same-round Review pass와 candidate가 존재할 때, when 새 attempt가 publication을 준비하면, then stale Artifact와 released reservation은 거부되고 최신 head의 fresh Gate/Review만 수락된다.
- AE6. **Covers R8, R11–R12.** Given unknown Git/process effect, live child, 취소 또는 scope/control 철회가 있을 때, when 사용자가 Task wake를 요청하면, then owner projection은 실제 blocker와 action을 표시하고 자동 continuation은 거부한다.
- AE7. **Covers R10–R11.** Given 두 same-round workflow attempt의 각 node retry ordinal이 모두 1일 때, when 실행 이력을 열면, then UI는 두 attempt를 exact derived reference로 구분하고 ordinal을 workflow attempt로 표기하지 않는다.

### Scope Boundaries

**In scope**

- Flow의 correction settlement, same-round attempt 생성, exact lineage 검증, conflict completion과 현재 schema/fixture.
- Bridge/Studio의 correction assignment·delegated repair current contract와 기존 Task wake composition.
- 실행 query, run detail, briefing과 browser의 round/attempt/budget/blocker 표현.
- `MaxRounds`, 파생 count와 obsolete reason을 설명하는 현재 문서.

### Deferred to Follow-Up Work

- 사람이 읽기 좋은 전역 attempt 번호와 고급 history navigation은 실제 사용성 요구가 생길 때 추가한다. 이번 작업은 exact Prepare/reservation reference로 구분한다.
- #326의 종료 후보 예약 해제와 #327의 후보 병렬화는 각 이슈에서 처리한다.

**Outside this change**

- node-local `RetryPolicy`, conflict analysis `MaxAnalyses`, token/cost/provider budget과 no-progress 보호 제거.
- public stage-specific recovery API, 새 recovery manager/table, 자동 effect 정리 또는 publication 권한 확대.
- 과거 개발용 row 변환, dual read/write와 schema compatibility fallback.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Assignment settlement is the round commit point.** Review result settlement은 immutable finding과 pending triage만 설치한다. triage의 `fix_assignment` result를 Flow가 수락하는 transaction이 exact Fix chain, replacement closure와 `Round+1`을 함께 설치한다. Gate violation과 conflict Fix도 같은 assignment-backed boundary를 사용한다. Governs R1–R4.
- KTD2. **Gate violation gets a typed correction source.** 기존 Review/conflict 양자택일 `FixAssignment` 계약을 Gate correction evidence까지 확장하고 Flow·Bridge·Studio가 같은 current payload를 검증한다. 과거 assignment producer를 재사용하지 않는다. Governs R2, R8.
- KTD3. **Correction chain과 operational attempt builder를 분리한다.** 두 경로는 `developmentWorkflowPath`와 deterministic node identity를 재사용하되 correction은 `source.Round+1`, operational path는 `source.Round`를 명시한다. `ownerGateAttemptNodes`의 검증된 패턴을 공통 위치로 옮기며 별도 attempt manager를 만들지 않는다. Governs R3, R5–R6.
- KTD4. **Attempt authority is exact topology.** integration stage의 attempt anchor는 exact Prepare Node와 그 reservation이며 downstream node는 typed control·Artifact edge로 그 anchor에 연결한다. round/stage scan, round ordering과 `Ordinal`은 authority가 아니다. Governs R4, R6–R7.
- KTD5. **Conflict count authority is deleted, not renamed.** `MaxRepairs`, `RemainingRepairs`와 usage count는 `MaxRounds` 파생 계약이므로 제거한다. allowed action과 policy/scope/authority/budget reference, current scope, source/effect validation은 유지한다. Governs R8–R9.
- KTD6. **Public action remains Task-scoped.** Bridge/UI는 현재 wake command와 exact response-loss journal을 유지한다. 내부 `ReenterIntegration`은 owner reconciliation primitive로 남고 `MaxRounds`만 제거한다. Governs R8, R11.
- KTD7. **Operational attempt is a derived read model.** Flow query는 current graph topology에서 semantic round와 exact attempt reference를 계산해 Run history/detail에 싣는다. 새 counter나 mutable projection owner를 추가하지 않는다. Governs R7, R10.

### High-Level Technical Design

Correction과 operational event는 같은 graph revision writer를 사용하지만 round 규칙이 다르다.

```mermaid
stateDiagram-v2
  [*] --> SourceSettled
  SourceSettled --> TriagePending: review findings
  TriagePending --> CorrectionInstalled: fix_assignment accepted
  SourceSettled --> CorrectionInstalled: gate violation assignment accepted
  SourceSettled --> CorrectionInstalled: conflict Fix assignment accepted
  CorrectionInstalled --> Fix: Round N + 1
  SourceSettled --> OperationalAttempt: head change / owner recovery / re-entry / conflict reprepare
  OperationalAttempt --> Prepare: Round N, fresh identity
  Fix --> Prepare: exact assignment chain
  Prepare --> Gate
  Gate --> Review
  Review --> Publish
```

Owner와 presentation 경계는 low-level recovery authority를 UI로 올리지 않는다.

```mermaid
sequenceDiagram
  participant UI
  participant Bridge
  participant Flow
  participant Studio
  UI->>Bridge: Task wake + current revisions
  Bridge->>Flow: request current owner re-observation
  Flow->>Studio: validate exact operation/effect/budget evidence
  Studio-->>Flow: owner receipt and cumulative usage
  Flow->>Flow: install exact correction or same-round attempt once
  Flow-->>Bridge: receipt + structured projection
  Bridge-->>UI: round, attempt reference, blocker owner and allowed action
```

### Assumptions

- 현재 `validateIntegrationReentry`가 수락하는 `parked`, `budget_exhausted`, `head_changed` 원인은 모두 operational same-round continuation이다. 새 semantic correction은 assignment-backed 경로로만 들어온다.
- public operational-attempt reference는 exact Prepare Node identity를 기본으로 하고 reservation identity가 있을 때 함께 제공한다. 이 값은 read-only 식별자이며 실행권이 아니다.
- Gate hard violation은 새 typed correction assignment를 만든다. 기존 `DevelopmentBinding.Assignment`를 다음 Fix의 authority로 재사용하지 않는다.
- 기존 DB row를 변환하지 않는다. 현재 개발 계약의 source와 fixture를 함께 바꾸며 새 초기화에 필요한 독립 schema 변경이 없으면 migration을 추가하지 않는다.

### System-Wide Impact

- **Flow:** Graph/Node/Run writer로서 correction commit point, attempt topology, conflict completion과 public execution evidence를 소유한다.
- **Studio:** exact assignment와 cumulative budget lineage를 검증하며 round 숫자로 admission하지 않는다.
- **Bridge:** owner evidence와 current wake intent를 조합하지만 Flow/Studio table이나 stage 선택을 대신하지 않는다.
- **UI/API:** owner projection을 표시하며 `Ordinal`을 node retry로 유지한다. attempt 선택과 현재/과거 evidence 구분은 derived reference를 사용한다.

### Risks and Mitigations

- **Stale same-round evidence:** 이전 Review/Gate/candidate가 새 attempt에 연결될 수 있다. 모든 lookup을 exact Prepare/reservation과 typed ancestry로 바꾸고 두 번 이상의 same-round attempt fixture로 검증한다.
- **Partial correction install:** assignment Artifact만 남거나 Fix chain만 설치될 수 있다. triage result, Artifact, graph revision, replacement와 receipt를 한 Flow transaction으로 정산하고 fault-injection rollback을 검증한다.
- **Budget reset:** same-round continuation이 무료 재시도로 보일 수 있다. 기존 continuation/replaced Run과 `BudgetReference`, Studio 누적 usage를 유지하고 중복 charge 회귀를 추가한다.
- **Safety flattening:** cap 제거가 모든 park를 재실행 가능 상태로 오해하게 할 수 있다. cancellation, scope/control, unknown effect, live child, hard Gate, resource/provider와 no-progress reason을 각각 유지한다.
- **Structure growth:** `internal/flow/owner_gate_continuation.go`는 권장 file budget에 근접했다. 공통 chain helper는 기존 책임 파일에 두고 forwarding wrapper나 새 manager를 만들지 않는다.

---

## Implementation Units

### U1. Commit semantic corrections at assignment acceptance

- **Goal:** correction assignment 정산과 `Round+1` Fix chain 설치를 하나의 Flow transaction으로 만든다.
- **Requirements:** R1–R4, R8; KTD1–KTD2.
- **Dependencies:** none.
- **Files:** `internal/flow/development_expansion.go`, `internal/flow/development_settle.go`, `internal/flow/development_workflow.go`, `internal/flow/review_triage.go`, `internal/flow/review_corrections.go`, `internal/flow/fix_assignment.go`, `internal/flow/execution_operation_gate.go`, `internal/bridge/session_triage.go`, `internal/bridge/development_dispatch.go`, `internal/studio/fix_admission.go`, corresponding `*_test.go` fixtures.
- **Approach:**
  1. Review finding settlement은 source result와 exact triage producer만 설치하고 old integration closure를 안전하게 parked 상태로 유지한다.
  2. accepted triage result가 sealed assignment를 검증한 뒤 replacement closure와 Fix→Finalize→Prepare→Gate→Review→Publish chain을 설치하도록 ordinary settlement의 typed expansion seam을 연다.
  3. Gate violation용 typed assignment source를 current `FixAssignment`/Studio material에 추가하고 recovered Gate path도 동일 transaction을 사용한다.
  4. conflict Fix action도 accepted common Investigation과 exact triage assignment를 거친 뒤 같은 commit point에서 round를 증가시킨다.
- **Patterns to follow:** `SettleDevelopmentResult`의 replay-before-plan 순서, `persistDevelopmentRevision`의 atomic Graph/receipt write, `ReviewTriage`의 deterministic producer와 `ReadFixAssignment` validation.
- **Test scenarios:**
  - Covers AE1. Review settlement 뒤 triage가 아직 pending이면 새 Fix와 `Round+1` binding이 없고 Task는 correction 대기 상태다.
  - Valid Review triage assignment settlement은 exact assignment producer를 소비하는 하나의 `Round+1` chain을 설치한다.
  - Gate hard violation과 recovered Gate violation은 이전 assignment가 아니라 새 Gate-backed assignment를 가진 Fix를 설치한다.
  - Conflict Fix assignment는 accepted Investigation/proposal/implementation lineage와 일치할 때만 round를 증가시킨다.
  - triage write fault는 Artifact, graph revision, replacement, nodes와 receipt를 모두 rollback한다.
  - exact replay, response loss와 concurrent duplicate는 동일 receipt를 돌려주고 두 번째 round/Artifact/charge를 만들지 않는다.
- **Verification:** source result, assignment Artifact, Graph revision, Fix input과 persisted receipt가 하나의 exact lineage를 이루며 correction마다 round가 한 번만 증가한다.

### U3. Replace round-wide lookup with exact attempt ancestry

- **Goal:** 여러 same-round attempt가 존재해도 re-entry, artifact binding, claim과 conflict completion이 정확한 path만 선택한다.
- **Requirements:** R4, R6–R9; KTD4.
- **Dependencies:** U1.
- **Files:** `internal/flow/integration_reentry.go`, `internal/flow/integration_reentry_analysis.go`, `internal/flow/conflict_repair_graph.go`, `internal/flow/conflict_completion.go`, `internal/flow/integration_claim.go`, `internal/flow/integration_topology.go`, `internal/flow/integration_readiness_projection.go`, related safety and completion tests.
- **Approach:**
  1. `integrationReentryRound`, `uniqueDevelopmentRoundBinding`과 branch/round/stage scan을 exact source reservation의 Prepare와 typed edge traversal로 교체한다.
  2. re-entry prerequisite는 accepted Investigation receipt에서 exact Prepare로 이어지는 edge를 인증하고 후속 attempt가 그 prerequisite를 보존하는지 확인한다.
  3. conflict input binding과 completion은 exact Analysis→Triage/Fix 또는 Analysis→Prepare ancestry에서 Publish까지 추적한다.
  4. reservation owner와 readiness projection은 exact Prepare identity를 포함해 sibling/superseded attempt를 권위에서 제외한다.
- **Patterns to follow:** `developmentArtifactProducer`, exact `IntegrationEntry.Prepare`, command/result digest binding과 typed `Consumes`/`RequiresSuccess` edges.
- **Test scenarios:**
  - Covers AE4–AE5. 같은 round에 두 Prepare/Gate/Review/Publish set이 있어도 current reservation의 exact node만 claim된다.
  - stale same-round preparation, Gate, Review와 candidate binding은 새 attempt input이나 publication evidence로 수락되지 않는다.
  - conflict reprepare 후 추가 same-round re-entry가 있어도 exact Investigation ancestry를 보존한 Publish만 source를 완료한다.
  - sibling conflict와 unrelated branch는 다른 attempt의 성공으로 retire되지 않는다.
  - duplicate command와 CAS conflict는 second topology delta를 만들지 않는다.
- **Verification:** round-wide uniqueness나 ordering에 의존하는 production lookup이 남지 않고 source-to-Publish ancestry가 한 path로 증명된다.

### U2. Create operational work as same-round fresh attempts

- **Goal:** head change, integration re-entry, Gate continuation과 conflict reprepare가 round를 소비하지 않고 fresh validation path를 만든다.
- **Requirements:** R3, R5–R8; KTD3, KTD6.
- **Dependencies:** U3.
- **Files:** `internal/flow/development_expansion.go`, `internal/flow/integration_head_change.go`, `internal/flow/integration_reentry.go`, `internal/flow/owner_gate_continuation.go`, `internal/flow/conflict_repair_graph.go`, `internal/flow/development_expansion_validation.go`, corresponding head-change/reentry/owner-gate/conflict tests.
- **Approach:**
  1. 공통 workflow path에서 correction chain은 다음 round, operational chain은 source round를 부여하는 두 명시적 builder를 둔다.
  2. `ownerGateAttemptNodes`의 deterministic identity, fresh nodes, parked Publish와 replay pattern을 head change와 re-entry에 재사용한다.
  3. conflict `reprepare`는 Fix/assignment 없이 accepted Investigation prerequisite를 exact new Prepare로 복사한다. conflict Fix action은 U1 경로만 사용한다.
  4. old Run/result, reservation settlement와 cumulative budget lineage는 immutable history로 보존한다.
- **Patterns to follow:** `ContinueOwnerGate`, `ownerGateReplacements`, `ownerGatePrerequisites`, `developmentWorkflowPath`.
- **Test scenarios:**
  - Covers AE3. 동일 round에서 연속 두 번의 head change가 각각 fresh Prepare/reservation/Gate/Review path를 만들고 old publication intent를 재사용하지 않는다.
  - budget-backed re-entry는 새 trusted budget reference를 lineage에 연결하되 round와 누적 usage를 초기화하지 않는다.
  - no-start/settled Gate continuation은 기존 반복 회귀를 통과하고 hard violation, unknown effect와 cancellation은 거부한다.
  - conflict reprepare는 original round를 유지하고 accepted Investigation→Prepare prerequisite를 보존한다.
  - rollback, exact replay와 reopen은 각각 no-write, same receipt, new owner event의 구분을 유지한다.
- **Verification:** 모든 operational 원인이 source round 안에서 새 node/run/evidence를 사용하고 correction-only round 규칙을 침범하지 않는다.

### U4. Remove round and repair count authority from the current contract

- **Goal:** `MaxRounds`, 파생 repair count와 exhaustion reason을 source, authoring, delegation과 fixtures에서 함께 제거한다.
- **Requirements:** R3, R8–R9, R12; KTD5.
- **Dependencies:** U1–U3.
- **Files:** `internal/flow/development_expansion.go`, `internal/flow/development_graph.go`, `internal/flow/development_expansion_validation.go`, `internal/flow/development_snapshot.go`, `internal/flow/conflict_repair.go`, `internal/flow/conflict_repair_validation.go`, `internal/flow/conflict_repair_query.go`, `internal/bridge/goal_authoring_template.go`, `internal/bridge/goal_repair_policy.go`, `internal/bridge/process_delegation.go`, `internal/studio/repair_delegation.go`, affected tests and fixtures.
- **Approach:**
  1. 단일 필드 wrapper인 `DevelopmentTemplatePolicy`, Graph/Snapshot/Plan의 policy copies, authoring 기본값과 round ceiling validation을 제거한다.
  2. `ReenterIntegrationCommand.MaxRounds`, policy rewrite와 `round_exhausted` production branches를 제거한다.
  3. `ConflictRepairPolicy.MaxRepairs`, delegated field, `RemainingRepairs`, usage count와 `MaxRounds-1` derivation을 제거한다.
  4. allowed action, scope/authority/budget references, effect settlement와 actual resource admission은 유지하고 확대 command를 대체 수단으로 만들지 않는다.
- **Patterns to follow:** current-contract replacement rule in `AGENTS.md`; fields are deleted across all owners instead of leaving empty compatibility structs.
- **Test scenarios:**
  - Covers AE2. 16개 이상의 accepted correction이 monotonic round와 fresh verification을 유지한다.
  - conflict repair admission is unaffected by round value and still rejects disallowed action, stale scope/authority, unknown effect and exhausted real budget.
  - Graph validation accepts any positive semantic round represented by valid lineage and rejects zero/malformed round independently of a ceiling.
  - serialized current fixtures contain no `MaxRounds`, `MaxRepairs`, `RemainingRepairs` or `round_exhausted` expectation.
- **Verification:** repository search finds no production count authority or obsolete reason while independent safety and budget tests remain green.

### U5. Project semantic round and exact operational attempts

- **Goal:** API와 UI가 semantic correction round, workflow attempt, node retry와 실제 blocker를 혼동하지 않게 한다.
- **Requirements:** R7–R12; KTD6–KTD7.
- **Dependencies:** U3–U4.
- **Files:** `internal/flow/execution_query.go`, `internal/flow/run_detail.go`, `internal/flow/execution_briefing.go`, `internal/flow/execution_briefing_query.go`, `internal/bridge/execution_briefing.go`, `internal/bridge/execution_projection.go`, `web/run-detail-model.js`, `web/run-detail.js`, `web/run-evidence.js`, `web/activity-view.js`, related Go and browser tests.
- **Approach:**
  1. Run history/detail에 current graph에서 derived한 semantic Round와 exact Prepare-based attempt reference를 추가한다. reservation은 공개 가능한 opaque reference로만 연결한다.
  2. exact Prepare topology와 current reservation에서 각 workflow attempt의 `current` 또는 `historical` 상태를 파생한다. selector와 선택된 상세 heading은 attempt reference와 상태를 함께 표시한다.
  3. `Ordinal`은 node-local retry로 유지하고 run selector와 labels는 exact workflow attempt를 사용한다.
  4. cumulative/unknown budget, interruption cause/owner/wake/allowed action은 기존 structured projection을 재사용하며 reason string으로 recovery eligibility를 재계산하지 않는다.
  5. Task wake payload와 response-loss journal은 현재 contract를 유지하고 owner-only fields를 계속 거부한다.
- **Patterns to follow:** `RunDetail.Round`, `ExecutionBriefing.History`, `OperationProtection.AllowedActions`, sanitized `ExecutionEvidenceReference`.
- **Test scenarios:**
  - Covers AE7. 같은 round와 같은 ordinal을 가진 두 workflow attempt가 API와 browser selector에서 서로 다른 reference로 표시된다.
  - 같은 round의 두 attempt 중 current marker는 exact current reservation을 가진 하나에만 표시되고, 각 선택은 그 attempt의 evidence만 보여 준다.
  - Retry ordinal label은 node retry로 표현되고 semantic round/operational attempt와 별도 필드로 노출된다.
  - Covers AE6. budget, unknown effect, live child, hard Gate, cancellation과 scope/control blocker가 각각 owner·wake·action을 유지한다.
  - lost wake response는 저장된 exact CommandID를 재전송하고 새 source/attempt를 선택하지 않는다.
  - public wake는 owner-only `Run`, `SourceRun`, reservation, Gate, budget reference, round와 cancellation fields를 계속 거부한다.
- **Verification:** UI에서 현재 attempt와 historical evidence를 구분할 수 있고 public projection이 mutation authority를 노출하지 않는다.

### U6. Replace current-contract documentation and close with focused evidence

- **Goal:** 설계 문서와 검증 근거가 새 단일 계약을 설명하고 merge admission을 충족한다.
- **Requirements:** R1–R12.
- **Dependencies:** U1–U5.
- **Files:** `docs/development-template.md`, `docs/integration-reservation-settlement.md`, `docs/flow-conflict-repair.md`, `docs/development-session.md`, `docs/bridge-development-execution.md`, 관련 code-structure evidence under `.theora/scratch/` only.
- **Approach:**
  1. Round를 correction lineage/telemetry로 정의하고 same-round attempt identity와 correction commit point를 문서화한다.
  2. `MaxRounds`, approved-more-rounds, `round_exhausted`, 파생 repair count와 fresh-round operational wording을 제거한다.
  3. current Task wake, owner evidence, cumulative budget와 독립 safety blockers는 유지된 계약으로 연결한다.
  4. focused lifecycle/browser tests, fresh structure gate, reviewed tree identity, non-force integration과 target ref confirmation을 PR에 한 번 기록한다.
- **Patterns to follow:** `docs/code-structure-policy.md`, `docs/agent-run-budget.md`, `AGENTS.md`의 개발 상태 기록과 Bootstrap merge policy.
- **Test scenarios:** Test expectation: none — 이 unit은 U1–U5에서 검증된 current contract를 문서와 merge evidence에 반영한다.
- **Verification:** 문서와 source 용어가 일치하고 PR evidence가 exact reviewed tree와 실행한 검사만 보고한다.

---

## Verification Contract

| Scope | Command or check | Proves | Applies to |
| --- | --- | --- | --- |
| Flow correction | `go test ./internal/flow -run 'Test(Development|ReviewTriage|FixAssignment|IntegrationFinding|InvestigationConflict)' -count=1` | assignment-backed round increment, replay, rollback, >15 corrections | U1, U4 |
| Flow attempts | `go test ./internal/flow -run 'Test(OwnerGate|IntegrationHeadChange|IntegrationBudgetReentry|IntegrationConflict|ConfirmedCommonConflict|IntegrationReadiness)' -count=1` | same-round fresh attempts, exact lineage, conflict completion | U2, U3 |
| Bridge/Studio contract | `go test ./internal/bridge ./internal/studio -run 'Test(Goal|Development|Session|Workspace|Gate|Conflict|Fix|Repair|Execution)' -count=1` | authoring/delegation cleanup, assignment and cumulative budget boundaries | U1, U4, U5 |
| Browser projection | `node --test web/test-execution-wake.mjs web/test-run-browser.mjs web/test-run-detail.mjs web/test-status-browser.mjs web/test-task-status.mjs` | Task wake replay, round/attempt labels, blocker presentation | U5 |
| Structure gate | Build `./cmd/structurecheck` to `.theora/scratch/issue-323/structurecheck.exe`, then run it with `-root .` | no hard file/function/complexity violation on the exact tree | U1–U6 |
| Full suite | `go test ./...` with a 40-minute timeout, or package groups with equivalent total coverage | only when focused tests or compile impact show unresolved cross-package risk | U1–U6 |

Focused failures are fixed at their owning boundary before widening verification. Full-suite execution is conditional, and any run uses the requested 40-minute timeout or smaller package groups.

---

## Definition of Done

- U1: Review, Gate and conflict correction each advance semantic round only when a new sealed assignment and Fix successor are durably installed once.
- U2: every operational cause produces a same-round fresh Prepare/Gate/Review/Publish attempt with immutable prior history and cumulative budget lineage.
- U3: exact topology and receipt identity disambiguate repeated same-round attempts through confirmed publication and conflict completion.
- U4: production source, current fixtures and serialized contracts contain no `MaxRounds`, derived repair count or `round_exhausted` admission path.
- U5: API/UI distinguish semantic round, workflow attempt and node retry while retaining Task-scoped action and structured blocker evidence.
- U6: current docs, focused tests, fresh structure gate, independent review and PR evidence match the exact candidate tree.
- All acceptance examples pass without weakening cancellation, scope/control, Crew authority, effect settlement, resource/provider budget, no-progress or publication safety.
- Abandoned experimental code, compatibility branches, temporary debug output and unneeded scratch artifacts are absent from the shipped diff.
- The PR is merged non-force into the confirmed target ref and #323 is linked to the merged implementation and verification evidence.

---

## Appendix

### Sources and Research

- [GitHub issue #323](https://github.com/almightie0214/igor-theora/issues/323) — scope, acceptance and explicit exclusions.
- `internal/flow/owner_gate_continuation.go` — existing same-round continuation and replay reference.
- `internal/flow/development_expansion.go`, `internal/flow/review_triage.go`, `internal/flow/development_settle.go` — current early round installation and correction transaction boundaries.
- `internal/flow/integration_reentry_analysis.go`, `internal/flow/conflict_completion.go`, `internal/flow/conflict_repair_graph.go` — current round-wide uniqueness and ordering assumptions.
- `internal/flow/run_detail.go`, `internal/flow/execution_query.go`, `web/run-detail-model.js` — current Round, node-local Ordinal and UI attempt presentation.
- `.theora/scratch/ce-plan-323/repo-research.md`, `.theora/scratch/ce-plan-323/agent-native.md`, `.theora/scratch/ce-plan-323/spec-flow.md` — bounded planning dossiers; local scratch evidence, not shipped product documentation.
