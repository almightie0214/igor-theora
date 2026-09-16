---
title: Scoped Effect Recovery - Plan
type: fix
date: 2026-09-16
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Scoped Effect Recovery - Plan

## Goal Capsule

- **Objective:** An uncertain operation blocks only work that could conflict with its real resources, while completed evidence, unrelated work, and safe recovery remain available after failures and restarts.
- **Means:** Separate immutable evidence replay, current execution eligibility, and operation/resource protection on the existing Studio and Flow owner paths (KTD1–KTD4).
- **Authority:** GitHub issue #347 and `docs/execution-recovery-contract.md` define behavior; current `origin/main` source and tests define the starting implementation.
- **Execution profile:** Implement and verify one issue on branch `codex/issue-347-scoped-effect-protection`, then open one Draft PR. Do not merge, close #347, or start #348 in this run.
- **Stop conditions:** Stop if #346 is no longer integrated, current owner evidence cannot be preserved without a migration or duplicate ledger, or final mandatory validation cannot run.

---

## Product Contract

### Summary

Replace the remaining Run-wide unknown-effect fence with exact operation/resource protection, allow immutable completed evidence to be restored independently of current execution authority, and keep Flow's existing claim path as the single attach/takeover/resume admission boundary.

### Problem Frame

Current Studio evidence reads call a Run-wide effect fence and current Tool authorization before replaying completed responses. Flow also counts quarantined slots as local capacity and process operations reserve a repository-wide key. A single uncertain process can therefore hide completed evidence and stop unrelated work even when its actual conflicting scope is only one workspace.

### Requirements

**Evidence restoration**

- R1. Completed response and Tool receipts remain readable after reopen when identity, digest, Project, and Lane checks pass, even if another effect is unknown or current Tool policy changed.
- R2. Evidence reads never mint a claim, reserve a resource, execute a Tool, advance a cursor, or settle an effect.

**New execution and effect protection**

- R3. Every new model, Tool, process, or Git effect revalidates the current Flow claim, current Crew/Studio authority, and the exact resource scope immediately before execution.
- R4. Confirmed pre-start denial or cancellation is settled no-effect; uncertainty after activation preserves the original operation identity and only its bounded resources.
- R5. Unknown process effects block the same workspace and every write-capable claim sharing their effective trusted execution authority, including shared Git/ref resources. Preserved-log reads and work whose workspace/repository authority does not overlap remain available.
- R6. Missing or damaged scope evidence fails conservatively within the admitted workspace/repository boundary and reports the limitation and investigation path; it never becomes an empty scope or a database-wide quarantine.

**Admission and recovery**

- R7. The existing Flow claim command converges duplicate command IDs and distinguishes active attachment, expired-claim takeover, incomplete admission, stored-result consumption, settled continuation, current-condition wait, and terminal completion without creating duplicate Runs, AgentRuns, allocations, effects, or token reservations.
- R8. Pause, cancellation, approval/scope withdrawal, stale claim tokens, and same-token concurrent entry cannot be bypassed by automatic recovery; immutable evidence reads and exact late-result settlement remain permitted.
- R9. A verified late result is authenticated against the original operation and accepted only through the current Flow owner, idempotently releasing that operation's resources without restoring stale execution rights.

**Observation and preservation**

- R10. Local executor capacity is released independently from unresolved resource protection, including after crash/reopen.
- R11. API/UI projections identify the protected operation, bounded resource, evidence reference, current owner state, required confirmation, and allowed unrelated actions without exposing claim tokens or private command/environment data.
- R12. Original request/response/receipt bytes and digests, workspace lineage, cumulative usage, and real unsettled effects remain unchanged; no migration, compatibility branch, automatic data repair, new manager, or duplicate effect ledger is introduced.

### Acceptance Examples

- AE1. Given completed Tool A and unrelated unknown process B in the same AgentRun, reopening and replaying A returns its original receipt without redispatch; B stays protected.
- AE2. Given capacity one and an ended local attempt with an unknown process in workspace A, a claim for workspace B with non-overlapping workspace/repository authority proceeds while a conflicting operation on A or its shared repository waits.
- AE3. Given lease expiry during a process, the new owner takes over the same Run, the stale owner cannot write, and one exact late receipt releases only the original operation.
- AE4. Given a duplicate execution command or concurrent same-token entry, all callers observe one receipt and one execution lineage.
- AE5. Given pause or scope withdrawal, historical receipt replay and late settlement work, but fresh execution and takeover wait until current conditions permit them.

### Scope Boundaries

#### In scope

- Studio response/Tool evidence replay and pending-effect authorization boundaries.
- Flow capacity accounting and existing execution-operation resource holds.
- Process operation scope at the existing Bridge composition boundary.
- Existing execution and Run-detail API/UI projections needed to explain the bounded protection.
- Focused cross-owner and production fixture regressions plus canonical documentation updates.

#### Deferred to Follow-Up Work

- #348 owner briefing, wake/re-evaluation orchestration, and broader UI presentation.
- #349 workflow-definition extraction, #350 non-model finalization, #351 general Maestro recovery, and #354 replacement of stage-specific recovery endpoints.

#### Outside this product change

- A new recovery runner, LockManager, effect ledger, hidden capacity pool, scheduler optimization, legacy migration/fallback, or automatic settlement of unknown effects.
- Changes to integration review meaning, candidate preparation semantics, or operational credentials/servers.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Evidence-only replay is independent of admission.** `invocationTurnEvidence` retains immutable identity/digest/Lane validation but no longer applies current Tool authorization or a Run-wide effect scan. Only pending calls pass current authority and effect checks. This implements R1–R2 and the model/Tool portion of R3 using the receipt-first pattern already present in `internal/studio/tool_processing_turn.go`.
- KTD2. **Existing Flow operations remain the protection ledger.** Process and Git execution continue through `flow_execution_operations`. An arbitrary trusted-local process retains the shared repository operation key because its current authority cannot prove that it will avoid shared Git metadata; the quarantined Run resources separately protect its exact workspace and scratch. Claims sharing either protection cannot start write-capable work, while observations and claims with non-overlapping effective authority proceed. Explicit Git/ref operations keep their existing shared keys. No new table or manager is added. This implements the process/Git portion of R3 plus R4–R6 and R9.
- KTD3. **Quarantine and stale epochs retain resources, not capacity.** Their slot and `flow_execution_resources` rows remain durable evidence/protection, but only current-epoch active slots consume runtime capacity. An expired owner in the current epoch transfers its existing slot; a stale-epoch takeover reacquires capacity before transferring the same Run. Fresh slot identifiers may exceed the configured active capacity count while admission still caps active executions. This implements R5 and R10 without deleting unresolved rows.
- KTD4. **Flow claim remains the common execution decision, but settlement does not mint execution authority.** Existing command receipts, takeover, continuation, and Bridge binding paths are tightened and regression-tested instead of adding another command framework. Stored evidence is consumed before fresh admission, and every new execution mutation rechecks the current claim. Exact late-result confirmation uses the existing Flow operation-confirmation owner path as a settlement-only idempotent command bound to the original operation, Studio receipt digest, current control revision, and trusted Bridge composition; it remains available during pause/scope withdrawal and cannot issue or transfer a claim. This implements R7–R9.
- KTD5. **Observation is a sanitized owner projection.** Flow Run detail returns a dedicated public DTO with operation ID/type/state, an opaque resource label/digest, owner-state enum, required-confirmation text, allowed-action text, and opaque evidence ID. It never serializes raw effect keys or physical paths, epochs, claim material/tokens, commands, environment data, or receipt bodies. Bridge/UI render these fields without independently deciding eligibility. This implements R11.

### High-Level Technical Design

```mermaid
flowchart TB
  E[Stored response or Tool receipt] --> V[Verify Lane, identity, digest]
  V --> R[Replay immutable evidence]
  R -->|pending effect only| A[Validate current claim and authority]
  A --> O[Reserve exact Flow operation resource]
  O --> X[Execute through Studio]
  X --> S{Settled evidence?}
  S -->|yes| C[Settle only that operation]
  S -->|no| P[Retain bounded resource protection]
```

```mermaid
stateDiagram-v2
  [*] --> Active
  Active --> Settled: verified completion/no-effect
  Active --> Unknown: activated, result uncertain
  Unknown --> Settled: exact late receipt + current owner
  Settled --> [*]
```

```mermaid
flowchart TB
  Q[Execution command] --> D{Current owner state}
  D -->|live| Attach[Return existing execution]
  D -->|expired| Takeover[Transfer same Run claim]
  D -->|stored result| Consume[Consume existing result]
  D -->|settled stop| Continue[Continue admitted work]
  D -->|paused, revoked, conflict| Wait[Return evidence-backed wait]
  D -->|terminal success| Done[Return completed receipt]
```

### System-Wide Impact

- Flow capacity projections and scope previews stop treating quarantined slots as active capacity, while resource selection still sees quarantined scopes and unsettled operations.
- Studio replay becomes more available but not more authoritative; all new effects retain current claim, Crew, process approval, workspace, and resource checks.
- Existing file/process/Git operation recovery and late receipt confirmation remain the only mutation paths after takeover.
- Run detail gains bounded protection information; no new browser-side scheduling or recovery command is introduced.

### Risks & Dependencies

- Releasing capacity while retaining a quarantined row can accidentally over-admit unless every admission path counts active slots only and slot identity allocation no longer assumes `slot <= capacity`.
- Narrowing the process key too far could miss shared Git metadata. Process effects therefore retain the admitted task workspace boundary, while explicit Git/capture/prepare/gate/publish effects continue using repository/ref keys.
- Removing the global Studio fence must not let a pending unknown call be treated as completed. Receipt-first consumption still stops at that exact pending/unknown call and current effect checks remain immediately before execution.
- #346 is integrated at base `bf71b41ab3b4f7bf82c2448edebe248624d9cb46`; its model-retry and usage semantics are prerequisites and must not be rewritten.

---

## Implementation Units

### U1. Separate immutable replay from live effect admission

- **Goal:** Restore completed response/private/Tool evidence without applying current execution authorization or unrelated unknown-effect fences.
- **Requirements:** R1–R4; covers AE1 and contributes AE5's immutable-replay behavior.
- **Dependencies:** None.
- **Files:** `internal/studio/invocation_turn.go`, `internal/studio/invocation_effect_fence.go`, `internal/studio/run_budget.go`, `internal/studio/call_retry.go`, `internal/studio/tool_processing_turn.go`, `internal/studio/invocation_turn_windows_test.go`, `internal/studio/tool_processing_windows_test.go`, `internal/studio/codex_private_replay_windows_test.go`.
- **Approach:** Keep immutable response reconstruction and digest/Lane checks in the evidence path. Remove the Run-wide fence and current Tool-definition check from reads. Preserve current authority checks for request creation and pending calls immediately before dispatch. Delete the superseded fence when no caller remains.
- **Execution note:** Start with a regression that fails because an unrelated unknown effect blocks replay, then remove only the shared fence.
- **Patterns to follow:** Receipt-first lookup in `consumeNativeCalls`; evidence-only lookup in `exactFileToolReceipt`; current-effect validation in `authorizeLiveTool` and `dispatchTool`.
- **Test scenarios:**
  - Completed Tool A replays after reopen with unrelated unknown process B; no Tool/process row count or receipt digest changes.
  - Completed private continuation material replays with B unknown and keeps original scope/digest.
  - A pending Tool still fails current Crew/Studio/process authority before execution.
  - Foreign Lane, tampered response digest, mismatched invocation/call identity, and unresolved original model response remain rejected.
  - No caller remains for the superseded Run-wide fence after its deletion.
- **Verification:** Focused Studio replay, private-continuation, retry, and Tool-processing tests pass with no new effect on replay.

### U2. Narrow process operations and preserve exact late settlement

- **Goal:** Protect unknown process effects by their admitted workspace plus shared repository/ref authority without retaining local executor capacity.
- **Requirements:** R3–R6, R8–R9, R12; contributes AE2's scoped-protection behavior and AE3's exact-settlement behavior.
- **Dependencies:** U1.
- **Files:** `internal/bridge/session_dispatch.go`, `internal/bridge/session_resources.go`, `internal/bridge/development_effect.go`, `internal/bridge/development_effect_recovery.go`, `internal/studio/tool_effects.go`, `internal/studio/process.go`, `internal/studio/process_operation_test.go`, `internal/flow/execution_operation_test.go`, `internal/flow/execution_operation_recovery_test.go`, `internal/bridge/project_parallel_windows_test.go`.
- **Approach:** Keep the repository operation key for arbitrary trusted-local process execution because the executor does not sandbox shared Git metadata. Retain the quarantined Run's exact workspace/scratch resource scope independently. Block every write-capable claim sharing either scope, while preserved observations and claims with non-overlapping workspace/repository authority proceed. Enrich existing Tool/process projections with the original scope and evidence identity needed for diagnosis. Extend the existing confirmation path with a settlement-only command that authenticates the original operation and Studio digest under current Flow control revision without requiring or creating an execution claim.
- **Patterns to follow:** `ReserveExecutionOperation`, `ConfirmProcessOperation`, `withDevelopmentEffect`, `reconcileProcessOperations`, and physical path normalization in `execution_resources.go`.
- **Test scenarios:**
  - Unknown process A blocks writes in A and every write-capable claim sharing its repository; preserved-log reads and a task with non-overlapping workspace/repository authority proceed.
  - Shared Git/capture/publish operations remain serialized by repository/ref keys.
  - Preflight denial and cancellation before activation create no unknown operation; loss after activation retains one operation.
  - Reopen/takeover accepts the exact completed late receipt once, rejects stale-owner mutation and mismatched digest, and never respawns the process.
  - With current capacity occupied, execution paused, or scope withdrawn, trusted settlement of the exact receipt succeeds without issuing a claim/token or starting new work.
  - Existing intent without exact path reports and protects the admitted task boundary instead of an empty/global scope.
- **Verification:** Flow operation and Bridge process-recovery suites demonstrate per-workspace isolation and exact late settlement.

### U3. Release local capacity while retaining resource protection

- **Goal:** Let unrelated work run after an executor ends even when one operation remains unknown.
- **Requirements:** R5, R7–R10; covers AE2, AE4, and AE5.
- **Dependencies:** U2.
- **Files:** `internal/flow/runtime.go`, `internal/flow/frontier.go`, `internal/flow/claim_store.go`, `internal/flow/project_admission.go`, `internal/flow/scope_claim.go`, `internal/flow/scope_preview_candidates.go`, `internal/flow/failure_policy.go`, `internal/flow/failure_store.go`, `internal/flow/decision_scenarios_test.go`, `internal/flow/query_lifecycle_test.go`, `internal/flow/scope_preview_policy_safety_test.go`, `internal/flow/execution_operation_test.go`, `internal/flow/run_resume_test.go`.
- **Approach:** Count only current-epoch active slots against execution capacity. Retain stale-epoch or quarantined slot/resource rows for conflict checks and evidence, and allocate a unique slot identity without treating its numeric value as the capacity count. Same-epoch expiry transfers the existing slot; stale-epoch takeover reacquires current capacity before transferring the same Run's epoch/token and slot ownership. Keep `loadExecutionResources` conflict checks over all retained Run scopes and unsettled operations. Recheck pause, scope, policy, claim, and resource conditions at every fresh/takeover mutation.
- **Execution note:** Characterize current capacity-one quarantine behavior first, then change the expected outcome only for non-conflicting work.
- **Patterns to follow:** `prepareClaim`, `prepareResumedClaim`, `selectResourceReady`, and command receipt replay in `claimPrepared`.
- **Test scenarios:**
  - Capacity one with quarantined A admits non-conflicting B while A's overlapping resource remains `resource_wait`.
  - Crash/reopen retains A's operation and scope but reports available local capacity.
  - Reopen treats the previous epoch's active slot as stale capacity while preserving its resources; takeover waits when current capacity is occupied and consumes capacity after transfer.
  - Same command replay returns the original receipt without dispatch; a duplicate payload conflicts.
  - Concurrent same-token entry, lease expiry/takeover, allocation-before-admission, stored result, and settled continuation converge on one Run/AgentRun/allocation.
  - Pause, cancellation, scope withdrawal, and terminal success prevent new execution without blocking immutable evidence or late settlement.
  - A settlement-only confirmation during pause/scope withdrawal changes only the matching operation state and emits no claim, takeover, or fresh dispatch.
- **Verification:** Flow decision, claim, scope-preview, resume, and operation suites pass with independent capacity/resource assertions.

### U4. Project bounded effect state through API and UI

- **Goal:** Explain what is protected, why, who owns the next confirmation, and which unrelated actions remain allowed.
- **Requirements:** R6, R11–R12.
- **Dependencies:** U2–U3.
- **Files:** `internal/flow/execution_operation_recovery.go`, `internal/flow/execution_query.go`, `internal/flow/run_detail.go`, `internal/flow/run_detail_test.go`, `internal/bridge/execution_projection_test.go`, `internal/bridge/local_api_run_test.go`, `web/run-evidence.js`, `web/task-graph-model.js`, `web/test-run-detail.mjs`, `web/test-run-browser.mjs`, `web/README.md`.
- **Approach:** Add a dedicated public-safe operation DTO to existing Flow execution/Run detail reads. Include operation identity/type, opaque protected-resource label/digest, state, opaque evidence ID, owner-state enum, required confirmation, and allowed unrelated action. Exclude raw keys/paths, claim material, commands, environments, and receipt bodies with JSON negative tests. Render one headed, labeled operation group with a definition list per record and a polite concise status summary for owner/protection transitions; keep UI logic descriptive rather than authoritative and add no recovery controls.
- **Patterns to follow:** `RunDetail`, `ExecutionProjection`, `ProjectionPart`, and current text-only rendering in `run-evidence.js`.
- **Test scenarios:**
  - API distinguishes active/unknown/settled operation protection and identifies current owner after takeover.
  - UI explains same-workspace/shared-repository protection and that non-overlapping work plus preserved-log reads remain allowed.
  - Late receipt settlement removes only the matching protection from the projection.
  - Settling one operation removes only its matching protection and leaves every unrelated unknown operation visible.
  - Owner query failure is stale/unavailable, never empty or safe; hostile labels render as text.
  - Serialized API output contains none of the original physical path, effect key, epoch/token, claim JSON, command/environment, or receipt body values.
  - Multiple operations with long sanitized identifiers retain semantic labels, announce takeover/settlement changes politely, and do not overflow at 320px.
- **Verification:** Focused Flow/Bridge query tests and native browser component tests pass at desktop and narrow viewport.

### U5. Connect the production path and update canonical contracts

- **Goal:** Prove the complete Bridge→Flow/Crew→Studio behavior and make #347 the documented current contract.
- **Requirements:** R1–R12; covers AE1–AE5.
- **Dependencies:** U1–U4.
- **Files:** `internal/bridge/model_retry_fixture_windows_test.go`, `internal/bridge/capacity_resume_fixture_windows_test.go`, `internal/bridge/project_parallel_windows_test.go`, `docs/execution-resume.md`, `docs/execution-recovery-contract.md`, `docs/graph-execution.md`.
- **Approach:** Extend existing production fixtures rather than creating a recovery runner. Exercise completed replay, unknown process A, capacity release, independent B, reopen/takeover, exact late receipt, and final API observation through the normal product pipeline. Update documentation to remove #347-as-future wording and retain #348/#354 boundaries.
- **Execution note:** Run the smallest formal product fixture first; broaden validation only after it passes.
- **Patterns to follow:** Existing production adapter fixtures, `TestProjectSameRepositoryParallelWorktrees`, and canonical design cross-links.
- **Test scenarios:**
  - One production fixture covers AE1–AE3 without direct success-row insertion or an alternate runner.
  - Duplicate execution requests and same command replay cover AE4.
  - Pause/scope withdrawal plus historical evidence/late settlement cover AE5.
  - Reopen preserves original bytes/digests, operation identity, workspace lineage, and cumulative usage.
- **Verification:** Formal product fixture, affected package suites, vet, web checks, and fresh structure gate pass on the final tree.

---

## Verification Contract

| Scope | Required verification | Done signal |
| --- | --- | --- |
| Formal product path | Existing production Bridge→Flow→Studio fixture with the #347 state sequence | Normal pipeline proves replay, scoped protection, independent progress, takeover, and late settlement |
| Studio | Focused invocation replay, private continuation, Tool processing, process, retry, and context recovery tests | Completed evidence replays without new effects; pending effects still require current authority |
| Flow | Focused operation, resource, claim, scope preview, failure, resume, continuation, and query tests | Capacity and resource lifetimes are independent; command and takeover convergence is exact |
| Bridge | Focused process binding/recovery, parallel workspace, selection, execution projection, and local API tests | New execution uses exact process scope/current claim; settlement-only confirmation mints no claim and duplicates no execution |
| Web | `npm run check` plus focused Run-detail/task-status native browser tests at desktop and narrow viewport | Bounded operation reason/action renders safely and UI does not infer admission |
| Static quality | `go vet` on affected packages and `git diff --check` | Exit 0 on the final tree |
| Structure | Fresh build of `cmd/structurecheck` into `.theora/scratch/issue-347-*`, then direct run against the full checkout | Exit 0, `complete=true`, no hard/blocking violations; stdout JSON, stderr, binary/report digests, commit, and tree preserved |
| Review | Author self-review plus independent `ce-code-review` sub-agent on the final candidate and any material fix delta | No unresolved actionable finding; reviewed commit/tree matches the PR evidence |

---

## Definition of Done

- R1–R12 and AE1–AE5 are implemented through current production paths, not test-only state injection.
- Superseded Run-wide fencing and capacity assumptions are removed; no unused compatibility branch or duplicate owner remains.
- Required focused Go/web/browser checks, vet, diff check, and fresh structure gate pass on the final tree with evidence preserved under `.theora/`.
- Self-review covers normal, restart, failure, duplicate, stale-owner, late-receipt, pause/cancel/scope, superseded-fence removal, and exact post-settlement removal of only the matching operation protection.
- Independent review has no unresolved actionable finding, and any fixes are revalidated on the exact final tree.
- One Draft PR for #347 records base/head/tree, requirement-by-requirement status, commands/results, limitations, and review focus. The issue receives progress linkage only.
- The PR is not merged, issue #347 is not closed, and no later issue is started in this session.
- Abandoned experiments and dead code are absent from the final diff.
