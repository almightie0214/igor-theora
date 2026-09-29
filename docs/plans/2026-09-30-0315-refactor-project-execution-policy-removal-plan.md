---
title: Project Execution Policy Removal - Plan
type: refactor
date: 2026-09-30
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Project Execution Policy Removal - Plan

## Goal Capsule

- **Objective:** 사용자는 fresh data directory에서도 실행 범위 승인과 한 번의 Start만으로 연속 Task를 실행하며, 별도 예산 설정을 저장하지 않는다.
- **Means:** Project `ExecutionPolicy` 계약을 모든 surface에서 제거하고, Flow의 실행 제어와 workflow Run별 token allocation, Studio의 누적 usage 감독을 직접 연결한다. (KTD1-KTD4)
- **Authority:** GitHub Issue #427과 `AGENTS.md`가 제품·저장소 계약이며, #446·#447과 merged PR #449가 workflow Run·Session 연속성의 현재 구현 기준이다.
- **Execution profile:** 삭제 범위별 focused Go/Node/browser 검증을 먼저 실행하고, 실제 LocalAPI supervised A→B 경로와 fresh `structurecheck`로 마감한다.
- **Stop conditions:** 기존 미정산 effect·usage·checkpoint를 변환하거나 초기화해야 하거나, Flow 외 writer가 allocation 또는 실행 lifecycle을 바꿔야만 진행할 수 있으면 중단해 설계를 재검토한다.
- **Delivery:** 구현·독립 리뷰·구조 gate·PR 검증을 통과한 뒤 PR을 병합하고 Issue #427을 완료 처리한다.

---

## Product Contract

### Summary

Project 실행 정책 승인 lifecycle을 제거한다. Flow는 현재 실행 범위와 Start 의도 아래에서 실제 dependency, pause, authority, resource, effect blocker만 검사한다. Budget Conductor는 작업량을 평가하고 Flow는 workflow Run별 allocation receipt를 발행하며, Studio는 실제 usage와 provider/account 상태를 계속 소유한다.

### Problem Frame

현재 claim은 승인된 실행 범위가 있어도 `flow_execution_policies` revision이 0이면 `execution_policy_required`로 멈춘다. UI가 저장하는 빈 제한은 실행 결과를 바꾸지 않지만 operator receipt, API, schema, Bridge budget cap, Studio payload와 복구 UI를 유지시킨다. 이 중복 승인 때문에 fresh Project는 의미 없는 설정 저장을 거쳐야 하고, A가 완료돼 B가 ready가 되어도 같은 policy gate가 자동 admission을 막을 수 있다.

### Requirements

**실행 admission과 authority**

- R1. Fresh data directory에서 operator가 실행 범위를 승인하고 Start하면 별도 Project policy command 없이 첫 ready Task가 claim된다.
- R2. 범위 안 A의 accepted result가 B를 dependency-ready로 만들면 같은 current execution에서 두 번째 Start나 설정 저장 없이 B가 자동 admission된다.
- R3. scope 밖 Task, pause, Stop/cancel, authority 부족, dependency, 중복 Run, mutable ref, resource, integration, 미정산 effect blocker는 그대로 새 효과를 막는다.
- R4. Start, Stop, pause/resume와 관련 query는 Project-bound operator identity를 요구하지만 budget ceiling이나 policy revision을 요구하지 않는다.

**자동 token 감독과 연속성**

- R5. 첫 모델 업무는 기존 Crew `budget-conductor`의 tool-free 평가를 거쳐 Flow의 첫 `TokenAllocation` receipt를 만든다.
- R6. `advancing` 또는 `repeated_error` 평가는 Flow의 `AllocateTokens`를 통해 stale·duplicate fencing이 적용된 후속 receipt 하나를 만들고 같은 workflow Run을 계속한다.
- R7. `recovery_required`는 checkpoint, remaining work, Session/workspace, 누적 usage, allocation position을 보존한 기존 Flow continuation/retry로 이어지며 Budget Conductor가 Run을 만들거나 성공 처리하지 않는다.
- R8. allocation identity는 `(project, workflow_run, account, policy)`다. 구현·독립 리뷰·수정 Session은 같은 workflow Run의 usage와 allocation을 공유하고 다른 Task workflow와 섞이지 않는다.
- R9. provider/account 제한, unknown usage와 미정산 effect에 대한 Studio 판정은 Project policy 제거와 무관하게 유지된다.

**현재 계약과 public surface**

- R10. `ExecutionPolicyReceipt`, update/query command, policy table/schema, policy admission reason, preview digest, request/material snapshot과 policy 전용 오류를 current source에서 제거한다.
- R11. Bridge의 policy API, Project ceiling/default config, `claimBudget` 연결과 Studio admission policy payload를 제거한다.
- R12. 설정 UI, draft/recovery storage, allow-listed policy routes와 `execution_policy_required`, `execution_budget_exhausted`, `review_execution_policy`, `policy_changed`, `예산 설정 저장` 안내를 제거한다.
- R13. current docs, fixtures와 tests는 policy 없는 단일 계약으로 전환하고 compatibility shim, dual read/write, 자동 revision, migration 또는 대체 approval abstraction을 만들지 않는다.
- R14. 기존 `budgetplan.Policy{Reference: "project-execution:<project>"}`, Crew Budget Conductor material, Flow allocation writer, Studio accounting/effect fence와 `BudgetReference`의 독립적인 continuation 용도는 유지한다.

### Key Decisions

- **Project policy lifecycle 제거** `(session-settled: user-directed — chosen over retaining the lifecycle or auto-issuing revision 1: 빈 승인 receipt는 실행 제한을 추가하지 않고 fresh 실행만 막는다.)` Governs R1, R2, R10-R13.
- **Project hard maximum 미도입** `(session-settled: user-directed — chosen over user-saved token/cost caps or a replacement BudgetIssuer: 자동 감독과 실제 account/provider 제한이 현재 실행 안전 경계다.)` Governs R5-R7, R9, R14.
- **workflow Run 단위 누적** `(session-settled: user-directed — chosen over Project-wide or Session/NodeRun-local allocation lineage: 구현·리뷰·수정은 한 workflow 수행이고 다른 Task와는 분리돼야 한다.)` Governs R8.

### Key Flows

- F1. **Fresh Start와 연속 admission**
  - **Trigger:** fresh Project에서 operator가 scope를 승인하고 Start한다.
  - **Steps:** Flow가 current execution을 설치하고 A를 claim한다. A의 accepted result가 runner wake를 만들고 Flow가 같은 scope에서 B를 다시 평가한다.
  - **Outcome:** policy 저장 없이 A와 B가 순서대로 실행된다.
  - **Covered by:** R1-R4
- F2. **최초 및 초과 allocation**
  - **Trigger:** workflow Run의 첫 모델 업무 또는 누적 usage가 현재 allocation을 넘는다.
  - **Steps:** Studio가 frozen evidence를 Budget Conductor에 전달한다. Flow가 live claim과 allocation position을 검사하고 receipt를 append한다.
  - **Outcome:** 최초 또는 정확히 한 번의 후속 allocation이 같은 workflow Run에 연결된다.
  - **Covered by:** R5, R6, R8, R9
- F3. **감독 복구와 Session 교체**
  - **Trigger:** Budget Conductor가 `recovery_required`를 반환하거나 구현→리뷰→수정 단계가 Session을 교체한다.
  - **Steps:** Flow가 기존 retry/continuation과 workflow checkpoint를 사용하고 Studio가 Session/workspace와 누적 accounting head를 보존한다.
  - **Outcome:** lifecycle 또는 usage를 초기화하지 않고 같은 workflow Run이 계속된다.
  - **Covered by:** R7-R9, R14

### Acceptance Examples

- AE1. **Covers R1, R2.** Given 빈 DB와 A→B dependency가 있는 approved scope, when operator가 한 번 Start하고 A result가 accepted되면, then A와 B가 policy command나 두 번째 Start 없이 차례로 dispatch된다.
- AE2. **Covers R5, R6, R8.** Given 같은 workflow Run의 구현·리뷰·수정 Session, when 최초 평가와 `advancing`/`repeated_error` 초과 평가가 발생하면, then allocation position과 누적 usage가 workflow Run 안에서 증가하고 다른 Task workflow에는 보이지 않는다.
- AE3. **Covers R7, R9.** Given `recovery_required`와 보존된 checkpoint/workspace, when Flow가 continuation을 admission하면, then 같은 workflow Run과 accounting lineage가 재사용되고 unknown effect나 provider/account blocker는 여전히 새 효과를 막는다.
- AE4. **Covers R10-R13.** Given current API와 UI, when settings와 public task status를 조회하면, then policy route·field·저장 UI·wake guidance가 존재하지 않고 제거된 config 입력은 strict validation에서 거부된다.

### Scope Boundaries

**In scope**

- Flow policy owner/storage/admission/projection 제거와 execution-control authority 축소
- workflow Run-scoped allocation identity와 기존 Budget Conductor/Studio accounting 연결
- Bridge/Studio/API/setup/web/docs/fixtures의 current-contract 전환
- fresh A→B, overrun, recovery와 denial matrix의 focused·실제 경로 검증

**Outside this product change**

- Project hard maximum, 사용자 사전 token/cost cap, 새 budget owner·issuer·manager
- Crew Budget Conductor, Flow allocation 원장 또는 Studio usage/provider/account/effect accounting 제거
- Budget Conductor와 Maestro Conductor 통합 또는 일반 Maestro recovery 재설계
- 과거 policy row migration·삭제, 기존 Run/Session/usage/effect 초기화, 관련 없는 UI 개편

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Policy owner를 삭제하고 execution-control authority만 남긴다.** `(session-settled: user-directed — chosen over keeping ExecutionPolicyCaller as an alias or empty wrapper: policy 이름과 ceiling 필드는 제거된 owner를 계속 노출한다.)` `ExecutionPolicyCaller`를 Project, principal, operator, authority revision만 가진 `ExecutionControlCaller`로 교체한다. Scope/Start/Stop/pause/query가 이 값을 사용하며 compatibility alias는 두지 않는다. Covers R3, R4, R10, R13.
- KTD2. **Claim은 current scope와 독립 blocker만 원자적으로 검사한다.** `scopeClaimAdmission`, preview snapshot/digest, execution control resume, work requirement, conflict repair, investigation과 public briefing에서 policy snapshot/reason을 제거한다. 기존 hold/pause/dependency/resource/effect/claim fence의 순서와 transaction 경계는 유지한다. Covers R1-R4, R10.
- KTD3. **Project policy ceiling 없이 workflow 누적 observation을 감독한다.** Bridge의 `validClaimAdmission` policy 검사와 `claimBudget` cap을 삭제하고 `AgentBinding.Budget`, `BudgetSnapshot.Allocation`, supervisor material과 predecessor head를 직접 보존한다. Studio는 authenticated `WorkflowRun`에서 안정적인 allocation account를 만들고 `studio_workflow_budget_totals`의 누적 used/unknown/unsettled state를 감독하되 현재 work evidence는 assessment 입력으로 유지한다. 기존 workflow totals가 없거나 account coverage를 입증할 수 없으면 0으로 재구성하지 않고 unavailable/unknown으로 새 allocation을 막는다. `NodeRunRequest`/admission material은 Project policy JSON을 받지 않는다. Covers R5-R9, R11, R14.
- KTD4. **Flow allocation 원장을 workflow Run별로 분리한다.** `(session-settled: user-directed — chosen over Project/account-wide or Session-local allocation chains: #427 requires cross-Session accumulation within one workflow and isolation across Task workflows.)` current schema의 key와 lookup/replay identity에 `workflow_run`과 policy identity를 포함한다. 기존 row migration이나 fallback lookup은 만들지 않는다. Covers R6-R8, R13.
- KTD5. **UI/API 삭제는 current surface 제거로 끝낸다.** policy route, config ceiling, settings controller/view/assets/recovery key와 error mapping을 제거한다. 새 empty settings receipt나 자동 승인 record를 만들지 않는다. Covers R11-R13.

### High-Level Technical Design

**Owner topology after removal**

```mermaid
flowchart TB
  Operator[Operator] -->|scope + Start/Stop/pause| Flow[Flow execution control]
  Flow -->|claim with workflow identity| Bridge[Bridge composition]
  Bridge -->|budget snapshot + supervisor| Studio[Studio runtime]
  Studio -->|usage observation + assessment request| Conductor[Budget Conductor]
  Conductor -->|advice only| Studio
  Studio -->|authenticated grant request| Flow
  Flow -->|append allocation receipt| Studio
  Studio --> Provider[Provider account and effects]
```

**Fresh A→B sequence**

```mermaid
sequenceDiagram
  participant O as Operator
  participant F as Flow
  participant R as ExecutionRunner
  participant S as Studio
  O->>F: approve scope and Start once
  F->>R: wake current execution
  R->>F: claim A
  F-->>R: A request with workflow Run
  R->>S: execute supervised work
  S-->>F: accepted A result
  F->>R: wake after settlement
  R->>F: claim B
  F-->>R: B request in same current execution
```

**Budget supervision outcomes**

```mermaid
stateDiagram-v2
  [*] --> Observed: cumulative workflow usage
  Observed --> Allocated: first assessment
  Allocated --> Continuing: advancing
  Allocated --> Corrected: repeated_error
  Allocated --> Recovery: recovery_required
  Continuing --> Observed: same workflow Run
  Corrected --> Observed: corrected plan appended
  Recovery --> Observed: Flow continuation preserves lineage
  Allocated --> Blocked: stale advice, provider/account unavailable, unknown usage, or unsettled effect
```

### Sequencing

1. Flow types/schema와 request/projection 계약을 먼저 줄여 compiler가 남은 policy 소비처를 정확히 드러내게 한다.
2. Bridge/Studio composition과 allocation identity를 새 Flow 계약에 맞춘다.
3. Local API/setup과 web surface를 삭제하고 fixtures를 policy-free setup으로 전환한다.
4. current docs와 end-to-end 검증을 갱신한 뒤 repository-wide 잔존 reference와 구조 gate를 확인한다.

### System-Wide Impact and Risks

- **Allocation isolation:** 현재 `(project, account)` 조회를 그대로 두면 다른 Task workflow가 allocation position을 공유한다. U3가 schema와 stale/replay tests를 함께 바꾼다.
- **Authority regression:** caller rename 중 operator validation이 느슨해질 수 있다. Scope/Start/Stop/pause/query의 unauthorized Project·principal cases를 유지한다.
- **Budget supervision loss:** `claimBudget` 삭제가 `BudgetSnapshot.Allocation`이나 supervisor material 삭제로 번지면 첫 평가와 overrun이 사라진다. Bridge/Studio regression은 policy 부재와 conductor 존재를 동시에 검사한다.
- **Over-broad cleanup:** `BudgetReference`는 continuation과 effect/accounting에도 쓰인다. 제거된 policy 전용 소비처만 삭제하고 독립 reference는 유지한다.
- **False acceptance:** direct `Claim` 두 번만 호출하면 runner wake/deactivation 회귀를 잡지 못한다. Fresh A→B는 실제 ExecutionRunner/LocalAPI path로 확인한다.

### Sources and Research

- `internal/flow/execution_policy.go`, `internal/flow/execution_policy_store.go`, `internal/flow/scope_claim.go`, `internal/flow/claim_store.go` — 현재 policy gate와 claim transaction 경계
- `internal/bridge/project_development.go`, `internal/bridge/budget_conductor.go`, `internal/bridge/claim_policy.go`, `internal/flow/token_allocation.go`, `internal/studio/token_supervision.go` — 자동 감독·allocation·accounting 경계
- `internal/flow/workflow_store.go`, `internal/studio/work_session.go`, `internal/studio/budget_store.go` — workflow Run과 cross-Session lineage
- GitHub Issue #427, #446, #447와 merged PR #449 — 제품 결정과 current workflow contract

---

## Implementation Units

### U1. Remove the Flow policy owner and storage

- **Goal:** Flow의 Project policy command/query/store/schema를 삭제하고 execution-control caller를 좁은 operator authority로 교체한다.
- **Requirements:** R4, R10, R13; KTD1.
- **Dependencies:** None.
- **Files:** `internal/flow/execution_policy.go`, `internal/flow/execution_policy_store.go`, `internal/flow/execution_policy_schema.sql`, `internal/flow/store.go`, `internal/flow/execution_control.go`, `internal/flow/execution_control_store.go`, `internal/flow/scoped_execution_control.go`, `internal/flow/scoped_execution_stop.go`, `internal/flow/scoped_execution_query.go`, `internal/flow/execution_policy_test.go`, `internal/flow/execution_policy_safety_test.go`, `internal/flow/execution_control_test.go`, `internal/flow/scoped_execution_control_test.go`.
- **Approach:** Policy files와 schema embed를 삭제한다. 모든 caller signature를 `ExecutionControlCaller`로 전환하고 receipt/digest에서 policy revision을 제거한다. Resume는 current scope와 기존 control fence만 검증한다.
- **Execution note:** Compiler failures를 policy 소비처 inventory로 사용하되 compatibility alias로 조용히 통과시키지 않는다.
- **Patterns to follow:** `ExecutionScopeReceipt`와 `ExecutionControlReceipt`의 existing command replay/CAS, `validateCommandIdentity`의 Project-bound authority validation.
- **Test scenarios:**
  - 올바른 Project/operator/principal/authority revision으로 scope query와 Start/Stop/pause/resume가 성공한다.
  - 다른 Project, blank principal, non-operator caller가 mutation과 query에서 거부된다.
  - fresh DB schema에는 `flow_execution_policies`가 없고 기존 current tables는 멱등적으로 초기화된다.
  - pause replay, resume, reopen과 transaction rollback이 policy revision 없이 기존 command identity를 보존한다.
- **Verification:** Flow package가 policy owner 없이 빌드되고 execution-control authority tests가 통과한다.

### U2. Remove policy from Flow admission and projections

- **Goal:** Claim, preview, work requirement, conflict/investigation, request와 public briefing을 scope/control 기반 current contract로 전환한다.
- **Requirements:** R1-R4, R10, R12; KTD2.
- **Dependencies:** U1.
- **Files:** `internal/flow/scope_claim.go`, `internal/flow/scope_preview.go`, `internal/flow/scope_preview_query.go`, `internal/flow/claim.go`, `internal/flow/claim_store.go`, `internal/flow/admission_work.go`, `internal/flow/execution_admission_query.go`, `internal/flow/execution_query.go`, `internal/flow/work_requirement.go`, `internal/flow/conflict_repair_query.go`, `internal/flow/investigation_observation.go`, `internal/flow/execution_briefing.go`, `internal/flow/scope_claim_test.go`, `internal/flow/scope_claim_safety_test.go`, `internal/flow/scope_preview_policy_test.go`, `internal/flow/scope_preview_policy_safety_test.go`, `internal/flow/project_admission_fence_test.go`, `internal/flow/work_requirement_test.go`.
- **Approach:** `ExecutionRequest`와 관련 snapshot에서 policy를 제거한다. Scope preview digest는 scope/control/graph/resource/effect 의미만 포함한다. Policy wait reason과 public interruption을 삭제하며 기존 blocker projection은 유지한다.
- **Execution note:** 먼저 fresh scope+claim regression을 새 계약으로 고정한 뒤 policy-specific tests를 삭제하거나 보존 blocker tests로 재작성한다.
- **Patterns to follow:** `prepareClaim`의 단일 admission transaction, `scopeClaimCandidates`, existing resource/effect reservation order.
- **Test scenarios:**
  - Fresh approved scope에서 policy row 없이 A가 claim된다.
  - A settlement 뒤 같은 current scope에서 B가 claim되며 두 번째 Start가 필요 없다.
  - scope 미승인/제외, pause, Stop, dependency, duplicate live claim, resource/integration/effect conflict가 각각 기존 reason으로 막힌다.
  - Preview replay와 digest는 policy 변경 개념 없이 graph/scope/control 의미 변화에만 반응한다.
  - Work requirement, conflict repair와 investigation projection에 policy revision/digest/wake가 없다.
- **Verification:** Flow focused admission/projection suites가 policy-free behavior와 preserved blocker matrix를 증명한다.

### U3. Preserve supervised budgets without Project policy

- **Goal:** Bridge/Studio claim material에서 Project policy를 제거하고 workflow Run-scoped allocation과 누적 supervision을 유지한다.
- **Requirements:** R5-R9, R11, R14; KTD3, KTD4.
- **Dependencies:** U2.
- **Files:** `internal/bridge/claim_policy.go`, `internal/bridge/claim_admission.go`, `internal/bridge/budget_conductor.go`, `internal/bridge/budget_route_continuation.go`, `internal/bridge/agent_capacity_wait.go`, `internal/bridge/project_development.go`, `internal/bridge/development_model.go`, `internal/bridge/prerequisite_api.go`, `internal/studio/admission_material.go`, `internal/studio/token_observation.go`, `internal/studio/workflow_budget.go`, `internal/flow/token_allocation.go`, `internal/flow/token_allocation_test.go`, `internal/flow/token_recovery_test.go`, `internal/bridge/claim_policy_test.go`, `internal/bridge/budget_conductor_test.go`, `internal/bridge/project_budget_windows_test.go`, `internal/bridge/project_budget_continuation_windows_test.go`, `internal/studio/token_checkpoint_windows_test.go`, `internal/studio/workflow_budget_test.go`.
- **Approach:** `validClaimAdmission`은 live scope/claim identity만 소비하게 하고 `claimBudget`은 삭제한다. Existing budget snapshot과 supervisor를 그대로 fresh/continuation/recovery admission에 전달한다. Studio token supervision은 authenticated workflow Run에서 안정적인 allocation account와 누적 totals를 읽고 현재 Node work evidence를 별도로 보존한다. Flow allocation schema·lookup·replay는 workflow Run/account/policy identity를 사용한다.
- **Execution note:** Allocation schema 변경 전에 two-workflow isolation test를 추가하고, 그 다음 구현→리뷰→수정 cumulative test를 맞춘다.
- **Patterns to follow:** `projectStageBinding`의 `project-execution:<project>` policy, `bindBudgetConductor`의 zero-Tool role validation, `tokenAllocationClaim`과 Studio accounting guard의 double fence.
- **Test scenarios:**
  - 첫 모델 업무가 policy payload 없이 tool-free Budget Conductor material과 첫 allocation receipt를 만든다.
  - 같은 workflow Run의 구현→리뷰→수정 Session이 allocation position, usage, supervisor와 prior budget head를 이어간다.
  - 구현 Node에서 독립 리뷰 Node로 바뀌어도 allocation account가 바뀌지 않고 observation의 used/unknown/unsettled 값은 workflow totals와 일치한다.
  - 재기동한 기존 workflow의 totals가 없거나 account coverage가 불완전하면 usage를 0으로 보지 않고 allocation을 보류하며 보존 상태를 변경하지 않는다.
  - 같은 Project/account를 쓰는 다른 Task workflow는 독립 position 0에서 시작한다.
  - `advancing`과 `repeated_error`가 각각 stale/duplicate 검사 뒤 receipt 하나를 append하고 같은 workflow Run을 계속한다.
  - `recovery_required`가 checkpoint/remaining work/Session/workspace/usage를 보존하며 새 allocation 또는 Run 성공을 직접 만들지 않는다.
  - provider/account unavailable, unknown usage와 unsettled effect가 기존 wait/stop으로 남는다.
- **Verification:** Flow allocation, Bridge project budget와 Studio checkpoint/workflow budget suites가 policy 부재와 lineage 보존을 함께 증명한다.

### U4. Remove Local API, setup, and browser policy surfaces

- **Goal:** policy API/config와 실행·예산 저장 UI를 제거하고 Start/status를 current owner surface만으로 구성한다.
- **Requirements:** R11-R13; KTD5.
- **Dependencies:** U1-U3.
- **Files:** `internal/bridge/local_api.go`, `internal/bridge/local_api_flow.go`, `internal/bridge/local_api_settings.go`, `internal/bridge/local_api_errors.go`, `cmd/theora-setup/main.go`, `cmd/theora-ui/main_test.go`, `web/project-settings-model.js`, `web/project-settings.js`, `web/execution-settings.js`, `web/tasks-model.js`, `web/task-problems.js`, `web/backend-policy-fixture.mjs`, `web/test-execution-settings.mjs`, `web/test-project-settings.mjs`, `web/test-recovery.mjs`, `web/test-recovery-backend.mjs`, `internal/bridge/local_api_project_settings_test.go`, `internal/bridge/execution_settings_browser_test.go`, `internal/bridge/recovery_browser_test.go`, `internal/bridge/ui_backend_acceptance_test.go`, `internal/bridge/ui_journey_acceptance_test.go`.
- **Approach:** `/api/flow/policy*`, ceiling/default config, error mapping과 route allowlist를 삭제한다. Policy 전용 JS modules, form, draft recovery key와 fixtures를 삭제하고 settings shell의 남은 roles/accounts 기능은 유지한다.
- **Patterns to follow:** `createAPI`의 explicit allowlist, existing owner receipt validation, current settings section composition.
- **Test scenarios:**
  - Strict LocalAPI/setup config가 `CrewCeiling`·`ProjectCeiling`과 policy request를 허용하지 않는다.
  - Browser가 policy query/save를 호출하지 않고 설정 화면에 예산 저장 form이나 복구 draft를 렌더링하지 않는다.
  - Task problems가 policy action/wake를 표시하지 않으며 scope/control/account/effect 문제는 계속 표시한다.
  - Desktop과 390px narrow viewport에서 남은 settings와 Start/Stop controls가 접근 가능하다.
- **Verification:** Backend/browser focused suites와 실제 viewport 확인에서 removed surface가 없고 남은 설정·실행 control이 동작한다.

### U5. Convert fixtures, docs, and supervised acceptance to the single contract

- **Goal:** 모든 production fixture와 current docs에서 Project execution policy 개념을 제거하고 실제 fresh A→B supervised path를 입증한다.
- **Requirements:** R1-R14; F1-F3; AE1-AE4.
- **Dependencies:** U1-U4.
- **Files:** `internal/flow/claim_fixture_test.go`, `internal/studio/flow_approval_fixture_test.go`, `internal/bridge/flow_approval_fixture_test.go`, `internal/bridge/session_acceptance_windows_test.go`, `internal/bridge/project_development_windows_test.go`, `internal/bridge/project_parallel_windows_test.go`, `internal/bridge/project_review_publication_windows_test.go`, `internal/maestro/api_runtime_test.go`, `README.md`, `docs/execution-policy.md`, `docs/execution-scopes.md`, `docs/local-api.md`, `docs/local-ui-server.md`, `docs/architecture.md`, `docs/agents-and-runtime.md`, `docs/agent-run-budget.md`, `docs/design/ui-backend-acceptance.md`, `docs/design/execution-control-bridge-review.md`.
- **Approach:** Policy setup helper/calls를 삭제하며 새 empty approval helper로 치환하지 않는다. Current docs에서 policy approval/storage/cap/wake를 제거하고 Budget Conductor·allocation·Studio accounting과 operator execution control의 ownership을 직접 설명한다. Historical plans/inbox는 current authority로 인용되는 문구만 정리하고 완료 기록을 재작성하지 않는다.
- **Execution note:** 실제 runner/LocalAPI A→B path를 먼저 최소 구성으로 실행하고, 막힌 지점만 수정한 뒤 범위를 넓힌다.
- **Patterns to follow:** Existing `sessionFixture`, ExecutionRunner wake/consume loop, project budget conductor fixture와 PR #449 workflow acceptance.
- **Test scenarios:**
  - Fresh DB에서 한 번의 scope+Start로 A가 dispatch되고 accepted A 뒤 B가 자동 dispatch된다.
  - 같은 run에서 최초 allocation, overrun correction과 recovery continuation을 관찰한다.
  - 구현→독립 리뷰→수정이 같은 workflow Run, cumulative usage와 checkpoint lineage를 유지한다.
  - Repository-wide current source/docs search에 제거 대상 identifier·route·message가 0건이다.
  - Fresh-built `structurecheck`가 hard/blocking finding 0을 반환한다.
- **Verification:** Focused packages, supervised LocalAPI chain, desktop/narrow browser, build와 structure gate의 실제 결과가 PR에 기록된다.

---

## Verification Contract

| Layer | Verification | Done signal |
|---|---|---|
| Flow policy/control | `go test ./internal/flow -run "TestExecutionControl|TestScopedExecution|TestScopeClaim|TestScopePreview|TestProjectAdmission|TestTokenAllocation|TestTokenRecovery|TestWorkflow" -count=1` | policy 없이 admission·control·allocation·workflow tests exit 0 |
| Bridge/Studio supervision | `go test ./internal/bridge ./internal/studio -run "TestBudgetConductor|TestClaimAdmission|TestProjectBudget|TestToken|TestWorkflowBudget|TestSession" -count=1` | first allocation, overrun, recovery와 cross-Session usage tests exit 0 |
| API/UI | 관련 `internal/bridge` LocalAPI/browser tests와 `node web/test-*.mjs` focused set | removed routes/UI가 없고 settings/Start/Stop regression이 없음 |
| Supervised product path | Fresh isolated data에서 official setup/LocalAPI/ExecutionRunner로 A→B chain 실행 | 한 번의 Start, 자동 B admission, policy call 0건, allocation/usage evidence 보존 |
| Viewports | Desktop과 390px narrow에서 settings·task execution 실제 화면 확인 | policy form/guidance 부재와 남은 control 접근성 확인 |
| Static removal | `rg`로 issue가 지정한 policy type/route/reason/config/message 검색 | current production source, tests, config와 current docs에서 0건 |
| Build | `go build ./...`와 relevant Node syntax checks | exit 0 |
| Structure | fresh `go build -o .theora/scratch/issue-427/structurecheck.exe ./cmd/structurecheck`, 이어서 해당 binary `-root .` 실행 | exit 0, canonical JSON hard/blocking finding 0 |

전체 suite와 CI는 focused 결과에 새 실패나 영향 범위 불확실성이 있을 때만 넓힌다. 실행하지 않은 검사는 완료 근거로 사용하지 않는다.

---

## Definition of Done

- AE1-AE4가 focused 또는 supervised product-path evidence로 충족된다.
- `ExecutionPolicy`, policy storage/API/config/UI, policy wait/wake와 Project ceiling이 current contract에서 제거된다.
- Budget Conductor는 zero Tools advice 역할로 남고 Flow만 allocation receipt를 쓴다.
- Workflow Run은 구현·리뷰·수정 Session의 usage/allocation/checkpoint를 누적하며 다른 Task workflow와 분리된다.
- Scope/Start/Stop/pause/cancel/authority/resource/effect/provider/account blocker가 regression tests에서 보존된다.
- Policy compatibility, 자동 revision, migration, 대체 issuer/manager와 abandoned experiment code가 diff에 남지 않는다.
- Relevant focused tests, supervised A→B, viewport checks, build와 fresh structure gate 결과를 PR에 기록한다.
- Independent reviewer가 exact candidate와 Issue #427 acceptance를 대조해 blocking finding 없이 통과한다.
- PR을 non-force merge하고 Issue #427에 PR·검증·merge 근거를 한 번 기록해 닫는다.
