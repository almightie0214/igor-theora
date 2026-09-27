---
title: Account Unavailable Task Cancellation - Plan
type: fix
date: 2026-09-27
artifact_contract: ce-unified-plan/v1
artifact_readiness: implementation-ready
product_contract_source: ce-plan-bootstrap
execution: code
---

# Account Unavailable Task Cancellation - Plan

## Goal Capsule

- **Objective:** 현재 사용할 수 있는 계정을 확보하지 못한 작업은 보존된 상태와 정확한 복구 안내를 남긴 채 멈추고, 사용자가 계정을 복구한 뒤 명시적으로 재개하면 원 작업에서 안전하게 이어진다.
- **Means:** Studio의 계정 선택 실패 근거를 Flow의 기존 Task stop/start 계약에 연결하고, 현재 후보 안의 즉시 대체 선택만 허용한다. (KTD1–KTD4)
- **Authority:** Issue #416의 최신 결정, 저장소 `AGENTS.md`, `docs/execution-recovery-contract.md`, `docs/execution-resume.md` 순으로 적용한다.
- **Execution profile:** Ponytail lite를 적용한다. 새 manager, waiter, scheduler, compatibility 계약과 migration은 만들지 않는다.
- **Verification boundary:** 전체 suite는 실행하지 않는다. 변경된 Studio, Flow, Bridge, browser 범위의 국소 테스트와 fresh structure gate만 실행한다.
- **Tail ownership:** 이 변경은 한 PR로 review, non-force merge, Issue #416 정리까지 같은 세션에서 마감한다.

---

## Product Contract

### Summary

지금 사용할 수 있는 계정을 원자적으로 확보하지 못하면 해당 Task만 취소한다. 원 작업과 효과 근거는 보존하고, 계정 상태 변화나 일반 wake로 자동 재개하지 않으며, 사용자의 명시적 Task 시작만 현재 조건을 다시 검사해 이어서 실행한다.

### Problem Frame

현재 Studio는 계정 인증, quota, catalog와 호출 capacity 실패를 `ErrRunWaiting`으로 접고, Bridge는 이를 availability channel이나 quota reset까지 기다리는 loop로 소비한다. 그 결과 실제 waiter가 사라진 실행도 UI에는 자동 대기처럼 보이고, 계정별 차단 근거와 사용자의 재개 권한이 Flow의 영속 Task 의도에 연결되지 않는다.

### Key Decisions

- **계정 사용 불가는 자동 대기가 아니라 Task 취소다.** 계정 상태 변화가 자동으로 원 업무를 재개하는 대안을 버리고, 작업 보존과 사용자 통제를 우선한다. Governs R2, R4, R5.
- **정상 대체 계정은 취소 전에 즉시 사용한다.** 첫 계정 실패를 곧바로 Task 취소로 만드는 대안을 버리고, 현재 승인된 후보 집합의 기존 선택 규칙을 유지한다. Governs R1.
- **계정별 차단 원인은 진단이지 취소 subtype이 아니다.** 원인별 lifecycle과 재개 정책을 만드는 대안을 버리고, 하나의 취소/명시적 재개 계약으로 수렴한다. Governs R2, R6.
- **계정 복구와 원 효과 정산은 재개 권한이 아니다.** catalog, 인증, quota, capacity, hold 정산 또는 Maestro 알림이 자동으로 실행 의도를 만드는 대안을 버린다. Governs R3–R7.

### Requirements

**Selection and cancellation**

- R1. Studio는 현재 승인된 route에서 auth, credential, quota, fresh catalog와 Flow 호출 capacity를 모두 검사하고, 원자 예약 경쟁에서 실패한 계정은 제외한 뒤 현재 후보 집합 안의 다음 정상 계정을 즉시 시도한다.
- R2. 후보를 모두 소진해 호출을 예약하지 못하면 새 provider dispatch 없이 기존 `cancelled` Run 결과와 해당 Task의 Flow stop hold를 한 transaction에서 영속화한다. `account_unavailable`은 Studio의 진단 근거이며 새 취소 subtype이 아니다.
- R3. 일반 dependency, Project/전역 execution capacity, Tool·persistence wait와 원인 미확정 오류는 R2로 재분류하지 않으며 기존 owner 경로를 유지한다.

**Preservation and explicit resume**

- R4. 취소는 원 Task/Run lineage, workspace, manifest, checkpoint, 완료 응답·Tool 결과·Artifact, budget·usage와 effect receipt를 보존하며 unknown effect나 quarantined hold를 성공·미전송·usage 0으로 바꾸지 않는다.
- R5. account, catalog, quota, capacity, settlement, Bridge restart, ordinary wake와 Maestro 관측 변화는 Task hold를 해제하거나 새 실행을 만들지 않는다.
- R6. 사용자의 기존 Task start 명령만 hold와 보존 source를 연결하며, 현재 scope, Crew route, 권한, budget, account selection과 effect/resource 충돌을 다시 검사한다. 여전히 계정을 확보하지 못하면 새 hold generation으로 다시 취소한다.

**Evidence and presentation**

- R7. Studio는 평가한 각 계정의 안전한 표시 이름·opaque reference와 `capacity 점유`, `정산 확인 필요`, `catalog 새로고침 필요`, `인증 확인 필요`, `quota/일시 제한` 근거를 보존한다. 중복 이름은 상세 reference로만 구분하고 raw provider 오류와 credential은 노출하지 않는다.
- R8. Flow hold, Studio의 보존 근거와 Bridge/UI projection은 같은 Task를 `취소됨 · 보존된 작업 있음 · 계정 확인 후 명시적 재개`로 설명하며 `가용성 대기`나 `자동 재개 예정`으로 표시하지 않는다.
- R9. stop, settle, restart와 explicit start 경합은 exact Project/Task/Run/epoch/token과 멱등 command로 수렴한다. stale 실행은 새 start 뒤 hold를 다시 설치하지 못하고 관련 없는 Task는 계속 진행한다.

### Acceptance Examples

- AE1. A가 `capacity=1, held=1, quarantined=1`이고 B의 catalog가 stale이면 두 계정의 차단 근거가 남고, HTTP intent와 availability waiter 없이 Task hold가 active가 된다. Covers R2, R7, R8.
- AE2. A가 차단돼도 B가 현재 모델을 지원하고 예약 가능하면 같은 호출 준비에서 B를 선택하고 Task를 취소하지 않는다. Covers R1.
- AE3. Task가 일부 Tool 작업을 완료한 뒤 다음 호출에서 모든 계정을 소진하면 완료 receipt, workspace, checkpoint와 누적 budget을 유지한 채 취소한다. Covers R4.
- AE4. catalog 갱신, 재인증, capacity 반환, hold 정산과 Bridge restart가 발생해도 provider 또는 Tool 호출이 시작되지 않는다. Covers R5.
- AE5. 사용자가 Task를 재개하고 B가 사용 가능하면 보존된 업무를 B로 이어가며 완료 Tool을 재실행하지 않는다. A의 미정산 hold는 그대로 보호한다. Covers R4, R6.
- AE6. 사용자가 재개했지만 모든 계정이 계속 차단되면 최신 근거와 새 stop generation을 남기고 다시 취소하며 반복 실행하지 않는다. Covers R6, R9.

### Scope Boundaries

**In scope**

- Studio 계정 선택·예약·진단, Flow exact-claim Task stop/start 연결, Bridge 일반/Development 실행 정산, 실행 projection과 현재 Task UI.
- 현재 계약의 문서와 fixture를 새 동작에 맞게 함께 전환한다.

**Deferred to Follow-Up Work**

- 사용자가 별도로 선택하는 계정 availability wait 기능.

**Out of scope**

- 계정 자동 대기·자동 재개, 취소 원인별 lifecycle, 새 RecoveryManager·polling daemon·scheduler·checkpoint store.
- quarantine 일괄 해제, 원 효과 강제 성공, capacity 증가, stale catalog 무시, credential·운영 DB 직접 수정.
- compatibility 분기, migration/backfill, 원 Task 복제, #327 reservation 수명 전체와 #394 Task Run 모델 재설계.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Studio가 account-unavailable 경계를 완결한다.** `accountSelectionFailure`를 계정별 blocker를 보존하는 현재 계약으로 확장하고, 선택 전 실패와 원자 예약 `capacity_wait`를 모두 no-send refusal로 저장한다. 예약 경쟁은 저장된 selection attempt에서 이미 실패한 계정을 제외하고 현재 계정 수 안에서만 다음 후보를 고른다. 후보 소진은 Bridge가 판별할 terminal `account_unavailable` 진단이며 `ErrRunWaiting` 또는 `WaitForCapacity`로 가지 않는다. Implements R1–R3, R7.
- KTD2. **Flow가 Task hold와 취소 결과를 원자적으로 쓴다.** Bridge가 operator를 사칭하지 않도록 exact `ExecutionRequest`의 Project/Goal/Task/Run/epoch/token을 검증하는 좁은 owner command를 둔다. 이 command는 기존 `cancelled` settlement와 `flow_execution_holds`, `ExecutionStopReceipt`, stopped-dispatch fence를 한 transaction에서 기록하고 commit 뒤 observer를 알린다. 별도 취소 table, subtype 또는 중간 lifecycle은 만들지 않는다. Implements R2, R5, R9.
- KTD3. **Bridge는 verified no-send evidence를 한 Flow command로 전달한다.** 일반 Agent와 Development가 공유하는 작은 seam에서 Studio의 terminal account 진단을 기존 `cancelled` `SettleCommand`로 정규화하고 KTD2 command를 호출한다. 기존 unsettled effect·usage가 있으면 해당 unknown 보호를 유지하며, 원자 persistence 실패는 취소 성공으로 보고하지 않는다. Implements R2–R4, R9.
- KTD4. **명시적 Task start가 유일한 재개 권한이다.** 기존 `StartExecution` source binding은 `cancelled` source를 연결하되 current Crew, permission, budget, workspace와 effect fence를 검사하는 일반 continuation-readiness evidence를 유지한다. account auth, catalog, quota와 capacity는 resumed Studio selection에서 fresh하게 평가한다. catalog 전용 `ProviderReadyRuns`와 자동 availability waiter는 이 일반 경계로 대체한다. Implements R5, R6, R9.
- KTD5. **Projection은 Flow 의도와 Studio 상세를 합성한다.** Flow는 기존 `cancelled` result, Task hold와 preserved source를, Studio는 `account_unavailable` 진단과 계정별 blocker를 소유한다. Bridge briefing은 둘을 연결하고 기존 web status/start controls가 같은 owner state를 표시하게 하며, 필요한 경우에만 계정 blocker 목록 렌더링을 추가한다. Implements R7, R8.

### High-Level Technical Design

```mermaid
flowchart TB
  A[Studio evaluates current accounts] --> B{Candidate can reserve now?}
  B -->|yes| C[Persist selection and dispatch]
  B -->|reservation race| D[Persist failed attempt and exclude account]
  D --> A
  B -->|all candidates exhausted| E[Persist no-send result and account blockers]
  E --> F[Flow validates current claim]
  F --> G[Atomically settle cancelled Run and install Task hold]
  G --> H[Task remains stopped]
  H -->|account or session events| H
  H -->|explicit Task start| I[Flow binds preserved source and clears exact hold]
  I --> A
```

```mermaid
sequenceDiagram
  participant S as Studio
  participant B as Bridge
  participant F as Flow
  participant U as User start API
  S->>B: verified no-send account_unavailable + blockers
  B->>F: settle cancelled Run and stop exact current Task
  F-->>B: atomic result/hold receipt
  F-->>B: post-commit dispatch cancellation
  Note over F: ordinary wake cannot clear hold
  U->>F: explicit Task start preview/command
  F-->>B: resumed source with fresh authority
  B->>S: continue original work with current selection
```

### Assumptions

- Automatic stop receipts use a stable system principal that is distinct from an authenticated operator. Detailed account evidence remains Studio-owned and is linked through the settled Run rather than copied into Flow.
- Account display names are the primary UI label. The existing opaque account ID may appear only as a detailed disambiguator when names collide.
- Existing JSON/blob-backed Studio evidence can carry the richer blocker shape without a new table or migration; implementation may choose the narrowest compatible encoding inside the current schema.

### System-Wide Impact

- **Flow:** gains one internal exact-claim entrypoint but remains the only Task lifecycle writer.
- **Studio:** stops turning account exhaustion into a live waiter and retains all account-specific evidence.
- **Bridge:** coordinates owner commands without becoming a lifecycle writer or inventing operator authority.
- **UI/operator:** sees the actual stopped intent, preserved scope and concrete account actions; only existing Task start can resume.
- **Other work:** unrelated Tasks and generic scheduler/resource waits keep their current behavior.

### Risks & Dependencies

- A stale selection outcome must not install a hold after an explicit start issued a new claim; the atomic settlement/hold transaction, exact epoch/token validation and command identity are blocking safeguards.
- Atomic reserve failover must remain bounded and replayable; an in-memory retry set alone is insufficient across restart.
- Terminal no-send evidence must not erase unknown effects from earlier turns in the same Agent Run.
- `internal/bridge/development_model.go` is already large. Shared account-unavailable orchestration belongs in a narrow adjacent file rather than accumulating another lifecycle branch there.

---

## Implementation Units

### U1. Preserve account blockers and exhaust immediate alternatives

- **Goal:** Replace account availability waiting with a bounded, replayable selection outcome that either reserves a current alternative or proves all candidates unavailable.
- **Requirements:** R1, R3, R7; AE1, AE2.
- **Dependencies:** None.
- **Files:** `internal/studio/selection_candidates.go`, `internal/studio/selection_failure.go`, `internal/studio/selection.go`, `internal/studio/selection_attempt.go`, `internal/studio/codex_agent.go`, `internal/studio/codex_selection_refusal.go`, `internal/studio/execution_dispatch_query.go`, `internal/studio/execution_query.go`, `internal/studio/selection_test.go`, `internal/studio/selection_safety_test.go`, `internal/studio/selection_failure_windows_test.go`, `internal/studio/execution_query_test.go`.
- **Approach:** Implement KTD1. Preserve existing eligibility and rotation logic, add durable exclusion of accounts whose atomic reservation returned `capacity_wait`, and retain per-account blocker codes. Generalize the existing no-send selection refusal instead of adding a second terminal mechanism.
- **Execution note:** Start from the focused preparation/selection regressions and make their expected terminal evidence explicit before changing selection behavior.
- **Patterns to follow:** `selectionReplay`, `nextSelectionAttempt`, `recordSelectionFailure`, `codexSelectionRefusal` and append-only `studio_run_evidence`.
- **Test scenarios:**
  - Covers AE2. A fails current availability or atomic reservation and B reserves successfully; exactly one HTTP dispatch uses B.
  - Covers AE1. A is held/quarantined and B has stale catalog; both account identities and distinct blocker codes are queryable, no HTTP intent exists and the loop is not `waiting`.
  - Auth, credential, quota, stale catalog, unsupported model and account capacity retain the correct sanitized reason without one wrapper hiding another.
  - Crash/replay after a durable `capacity_wait` advances to the next account once and never retries an exhausted account indefinitely.
- **Verification:** Focused Studio tests observe the exact selection/evidence rows, selection receipt replay and zero dispatch boundary.

### U2. Install account-driven Task stops in Flow

- **Goal:** Persist an automatic exact-Task stop without impersonating an operator and reconnect the stopped source only through explicit Task start.
- **Requirements:** R2, R5, R6, R9; AE4, AE6.
- **Dependencies:** U1.
- **Files:** `internal/flow/scoped_execution_control.go`, `internal/flow/scoped_execution_control_store.go`, `internal/flow/settle.go`, `internal/flow/settle_transaction.go`, `internal/flow/execution_wake.go`, `internal/flow/scoped_execution_control_test.go`, `internal/flow/settle_test.go`, `internal/flow/provider_preparation_wake_test.go`, `internal/flow/run_resume_test.go`.
- **Approach:** Implement KTD2 and KTD4. Reuse the existing stop and settlement writers inside one exact-current-claim transaction, then notify the stopped dispatch after commit. Extend explicit start recovery for the existing `cancelled` source while preserving generalized current Crew/permission/budget/workspace/effect readiness checks; only account availability is deferred to fresh Studio selection.
- **Patterns to follow:** `StopExecution`, `persistExecutionStop`, `settleFreshResult`, `resumeStartPreparationSource`, `requireExecutionStartIntent` and stopped-dispatch replay fencing.
- **Test scenarios:**
  - Exact current claim installs one Task hold, cancels only its dispatch and leaves a sibling Task claimable.
  - Duplicate account cancellation returns the same result/hold receipt; crash/replay cannot expose only one half, and stale epoch/token, foreign Task or start/stop races cannot overwrite the current intent.
  - Restart, ordinary wake and account-related observation changes retain the hold.
  - Explicit Task start binds the preserved source; a second unavailable result creates a later stop generation rather than an execution loop.
- **Verification:** Focused Flow tests prove the hold, command receipt, source binding, sibling isolation and stale-writer rejection across reopen.

### U3. Settle general and Development runs through one cancellation seam

- **Goal:** Connect Studio's verified no-send account outcome to the Flow Task stop for every model-running role while preserving prior work and effects.
- **Requirements:** R2–R6, R9; AE3–AE6.
- **Dependencies:** U1, U2.
- **Files:** `internal/bridge/agent_capacity_wait.go`, `internal/bridge/agent_dispatch.go`, `internal/bridge/agent_lease.go`, `internal/bridge/agent_result.go`, `internal/bridge/development_model.go`, `internal/bridge/development_dispatch.go`, `internal/bridge/session_provider_wake.go`, a narrowly named adjacent Bridge source file if sharing would otherwise grow an over-limit file, `internal/bridge/agent_status_test.go`, `internal/bridge/agent_dispatch_cancel_test.go`, `internal/bridge/capacity_resume_fixture_windows_test.go`, `internal/bridge/project_catalog_recovery_windows_test.go`, and one focused Issue #416 fixture file if the existing files cannot express the combined path clearly.
- **Approach:** Implement KTD3 and KTD4. Keep generic `ErrRunWaiting` behavior unchanged, normalize only the typed terminal account outcome to the existing `cancelled` result, and pass it through Flow's atomic settlement/hold command. Reuse current continuation/workspace/budget paths and replace catalog-only readiness with generalized current authority/readiness validation plus fresh account selection after explicit start.
- **Execution note:** Prove the no-dispatch cancellation first, then add the partial-work continuation scenario so preservation failures are localized.
- **Patterns to follow:** `normalizeAgentResult`, `claimSettlement`, `developmentFailureCommand`, `startExecution`, `continueAgentWork` and existing cancellation fixtures.
- **Test scenarios:**
  - Covers AE3. A later model turn exhausts accounts after completed Tool work; workspace, completed receipts, checkpoint, lineage and budget remain unchanged while the Task becomes stopped.
  - Covers AE4. Restart and availability/Maestro signals produce no new model or Tool dispatch.
  - Covers AE5. Explicit start selects healthy B, continues the original work and does not repeat completed effects or reset usage.
  - Covers AE6. Explicit start while still blocked settles and stops once again without leaving an active waiter.
  - Generic dependency, Project/global capacity, Tool persistence and unclassified failures retain their existing outcomes.
- **Verification:** Exact Bridge fixture names run under the existing `theora_fixture` tag where required; no package-wide or repository-wide suite is used.

### U4. Align diagnostics, UI and current design authority

- **Goal:** Show account blockers together with the durable stopped/preserved state and update the current contract from waiting to explicit resume.
- **Requirements:** R7, R8; AE1, AE4–AE6.
- **Dependencies:** U1–U3.
- **Files:** `internal/studio/execution_briefing.go`, `internal/bridge/execution_briefing.go`, `internal/bridge/execution_projection_test.go`, `web/task-graph-model.js`, `web/run-detail.js`, `web/test-task-status.mjs`, `web/test-scope.mjs`, `docs/provider-accounts-and-rotation.md`, `docs/studio-selection.md`, `docs/execution-recovery-contract.md`, `docs/execution-resume.md`, `docs/agents-and-runtime.md`, `web/README.md`.
- **Approach:** Implement KTD5. Reuse the existing interruption and scope-control surfaces, adding structured account blockers only where generic detail would lose an account or reason. Present the Flow-owned stopped/preserved summary first, then each Studio blocker with its safe label, category and existing account-owner action or destination, and keep the Task resume control last. If Studio details are loading, stale, unavailable or empty, retain the Flow stop as primary truth and label diagnostic freshness instead of falling back to auto-wait wording.
- **Patterns to follow:** `composeTaskRunBriefing`, `executionOwnerStop`, `applyStoppedExecutionControl`, `taskStatus` and the existing Task start button.
- **Test scenarios:**
  - A stopped Task shows the safe names and reason categories for A and B, the preserved-work message and the existing `재개` action.
  - Authentication, catalog, quota, capacity and settlement-confirmation blockers point to their existing account owner action or destination; no new repair mutation is invented.
  - Loading, stale, unavailable and empty Studio blocker details keep the Flow stopped/preserved summary and existing resume action visible with honest freshness.
  - No account interruption displays `가용성 대기`, automatic wake or an internal ID as the primary label.
  - Generic Flow `capacity_wait` continues to render as resource waiting.
  - Duplicate display names remain distinguishable through detail without exposing credentials or raw provider errors.
- **Verification:** Focused Go projection tests and the two affected browser scripts confirm owner-state parity at desktop-independent model level.

---

## Verification Contract

Run only checks selected by the actual diff. Tighten `-run` expressions to the exact added or changed test names before execution.

| Scope | Focused verification | Completion signal |
| --- | --- | --- |
| Studio selection/evidence | `go test ./internal/studio -run '^(TestSelection|TestPreparationReason|TestLaterTurnSelection|TestExecution.*Selection|Test.*AccountUnavailable)' -count=1` | Immediate alternate succeeds or all blockers persist with no waiter/HTTP intent. |
| Flow stop/start | `go test ./internal/flow -run '^(TestScopedExecution|Test.*AccountUnavailable|Test.*Cancelled.*Start|TestParkResumeSafety)' -count=1` | Exact Task hold, replay, stale-token rejection and explicit source resume pass. |
| Bridge integration | `go test -tags theora_fixture ./internal/bridge -run '^(Test.*AccountUnavailable|TestProjectCatalog|TestScopedDispatchStop|TestCapacityResume)' -count=1` | General and Development paths stop, preserve, remain inert, then explicitly resume. |
| Bridge projections | `go test ./internal/bridge -run '^(TestExecutionProjection|TestLocalAPIExecutionControl|TestAgentStatus)' -count=1` | Flow intent and Studio blocker detail agree. |
| Browser status/control | `node web/test-task-status.mjs` and `node web/test-scope.mjs` | Stopped/preserved guidance and Task resume action render without auto-wait language. |
| Structure gate | Build `cmd/structurecheck` fresh into `.theora/scratch/issue-416/`, then run that exact binary with `-root .` and retain canonical JSON stdout plus stderr. | Exit 0 and no exception-free hard violation. |

Do not run `go test ./...`, broad package suites unrelated to changed tests, external provider calls, operational DB mutations or a substitute runner. If a focused failure reveals an in-scope dependency, add only the smallest directly affected test slice and record why.

Independent review must inspect the exact candidate tree for lifecycle ownership, stale stop/start races, evidence preservation, structural hard limits and the absence of compatibility or auto-resume paths. External-model review remains disabled because the user did not request it.

---

## Definition of Done

- U1–U4 satisfy R1–R9 and AE1–AE6 on the current source contract.
- Account exhaustion leaves no availability waiter, no automatic resume path and no unreported provider dispatch.
- Explicit Task start either advances preserved work on a currently usable account or deterministically stops again with current blockers.
- Original work, usage and effect evidence remain intact; only owner-backed settlement changes resource availability.
- Generic scheduler/resource/persistence behavior and unrelated Tasks retain their prior contract.
- All changed code stays within the repository structure policy, abandoned implementation attempts are removed, and the fresh structure gate passes.
- Focused diff-selected tests and independent local review pass on the exact pushed commit.
- The PR is merged non-force into the expected `main`, the target ref is confirmed, and Issue #416 receives the final implementation/verification/PR evidence once before closure.
