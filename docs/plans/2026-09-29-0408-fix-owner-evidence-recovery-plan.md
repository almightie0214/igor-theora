---
title: Owner Evidence Incident Recovery - Plan
type: fix
date: 2026-09-29
artifact_contract: ce-unified-plan/v1
artifact_readiness: implementation-ready
product_contract_source: ce-plan-bootstrap
execution: code
---

# Owner Evidence Incident Recovery - Plan

## Goal Capsule

- **Objective:** A stopped Task advances through a verified continuation or a safe fresh execution, or waits on a named owner condition, without repeated model investigations against unchanged evidence.
- **Means:** Extend the existing Investigation briefing, Studio workspace observation, Maestro command journal, and `RecoverTaskCompletion` path with source-Run owner evidence and apply-time revalidation (KTD1-KTD5).
- **Authority:** Issue #438 and `docs/execution-recovery-contract.md` define product behavior; Flow owns Task and Investigation lifecycle, Crew owns current role/tool authority, Studio owns workspace/effect/accounting facts, and Maestro chooses recovery direction from those owner facts.
- **Execution profile:** Implement with focused owner and integration tests only. Do not run the full repository suite.
- **Stop conditions:** Do not continue or start fresh work when workspace ownership, effect state, accounting, current authority, or source identity cannot be verified.
- **Tail ownership:** The implementation run owns focused verification and the fresh structural gate. The shipping run owns PR review, CI, merge, and issue closure.

---

## Product Contract

### Summary

General stop incidents will carry usable, owner-verified evidence from the stopped source Run. Maestro will choose continuation, fresh execution, or a durable owner wait, while Flow and Studio revalidate the choice immediately before applying it.

### Problem Frame

The current Investigation source preserves a result digest and checkpoint digest, but the Conductor briefing is built for the analysis Run and its scratch workspace. A workspace path string and opaque digest do not let the Conductor inspect the original work. Studio also collapses missing receipts, stale ownership, missing paths, Git failures, and bounded content into `owner_evidence_unavailable`. The observed LJR3/#427 state therefore repeats `runtime_source_missing` work without gaining evidence or reaching a safe fresh fallback.

### Requirements

**Owner evidence**

- R1. A general stop incident must identify the original Flow Run, result, checkpoint, remaining work, lineage, and effect/accounting source with inline bounded content or an approved reference that the Investigation Role can actually read.
- R2. Studio must observe the source Run's manifest and worktree receipt, Base/HEAD/tree, dirty and content-completeness state, content digest, unsettled effects, cumulative usage, and account head without exposing the live workspace path, private Lane, or runtime database.
- R3. Workspace evidence failure must preserve a Studio-owned category that distinguishes a missing receipt, invalid or stale ownership, missing workspace path, Git read failure, and bounded or incomplete content.
- R4. Flow, Crew, and Studio observations must retain their own owner, identity or digest, and observation time; the briefing must not present them as one atomic snapshot.

**Recovery decision and application**

- R5. Maestro must resolve a stopped Task to exactly one of verified continuation, safe same-Task fresh execution, or a durable wait with owner, reason, and observable reevaluation condition.
- R6. A continuation may use the original workspace and checkpoint only when current Flow, Crew, and Studio evidence verifies that exact source.
- R7. When continuation is unavailable, recovery may use the existing `RecoverTaskCompletion` fresh path only after current Flow and Crew authority plus Studio workspace ownership, effects, accounting, and source lineage are verified; it must not rewrite historical Runs, workspace evidence, receipts, or usage.
- R8. Immediately before applying a recovery, Flow must recheck Task intent, Graph, scope, control, and source; Crew must recheck current authority; Studio must recheck workspace ownership and content, effects, accounting, and account lineage.
- R9. Changed or unverifiable owner evidence must reject the stale proposal and return the incident to reobservation or owner wait without starting a new effect.

**Convergence and preservation**

- R10. The same causal incident, unchanged owner evidence, and unchanged recovery executable identity must reuse existing request, analysis, apply, or recovery receipts instead of creating another Investigation Run, Implement Run, or model call.
- R11. Process restart, polling, analysis-only revision, or a recovery-generated revision must not count as material evidence change; a changed recovery executable identity may trigger one reevaluation.
- R12. The preserved `igor-theora-385-20260927-ab` LJR3/#427 state must advance from one normal execution intent to one continuation or one safe fresh Implement attempt, or remain in a categorized owner wait when safety cannot be established.
- R13. The implementation must satisfy the repository structure hard limits and use only focused/local tests plus the fresh `structurecheck` command; the full suite is out of scope.

### Key Decisions

- **Reuse existing owners and journals.** Extend Investigation briefing, Studio observation, Maestro sealed commands, and `RecoverTaskCompletion`; do not create another recovery store, runner, manager, or evidence framework. Governs R1-R11.
- **Keep recovery selection mechanical where evidence is sufficient.** The Conductor may advise that work should continue, but owner evidence chooses continuation, fresh execution, or wait. Governs R5-R9.
- **Bound evidence instead of granting live access.** Supply verified summaries and approved immutable sources, not unrestricted filesystem, Git mutation, private Lane, or database access. Governs R1-R4.

### Key Flows

- F1. **Stopped source to decision**
  - **Trigger:** Flow settles a general stop such as `runtime_source_missing`.
  - **Steps:** Flow preserves the causal incident and source facts; Bridge composes source-Run Flow/Crew/Studio evidence; Maestro reuses an existing decision for the same evidence or requests one analysis.
  - **Outcome:** The incident has a continuation, fresh, or wait disposition backed by readable owner evidence.
  - **Covered by:** R1-R5, R10-R11.
- F2. **Apply with current authority**
  - **Trigger:** Maestro delivers a recovery disposition.
  - **Steps:** Bridge and each owner reobserve current facts; Flow rejects stale evidence or applies the existing continuation/fresh path; Studio admission performs its ordinary effect and accounting checks.
  - **Outcome:** New work starts only from a current owner decision.
  - **Covered by:** R6-R9.
- F3. **Restart and lost response**
  - **Trigger:** Bridge or Maestro restarts, or an apply response is lost.
  - **Steps:** The journal looks up the sealed command and receipt before reobserving; unchanged evidence replays the receipt; changed evidence opens one new reevaluation.
  - **Outcome:** One causal incident does not fan out into repeated analysis or implementation work.
  - **Covered by:** R10-R11.

### Acceptance Examples

- AE1. **Covers R1-R6.** Given a valid source manifest, receipt, and complete Git observation, when the Investigation briefing is composed, then the Conductor sees bounded source-Run evidence and the system can select verified continuation without access to the live path.
- AE2. **Covers R3, R5, R9.** Given a physical workspace with a missing or stale receipt, when Studio observes it, then the incident waits on the precise Studio category and does not approve continuation.
- AE3. **Covers R7-R9.** Given no valid continuation and settled effects/accounting, when current Flow and Crew authority still permit the Task, then one fresh execution is created through `RecoverTaskCompletion` and historical evidence remains unchanged.
- AE4. **Covers R8-R11.** Given a proposal whose workspace or authority digest changed after analysis, when apply begins, then the proposal is rejected before new effects and the new observation is eligible for one reevaluation.
- AE5. **Covers R10-R11.** Given restart or lost response with the same causal incident and owner evidence vector, when reconciliation runs again, then it replays the existing receipt and creates no additional model call or Run.
- AE6. **Covers R12.** Given the preserved `igor-theora-385-20260927-ab` LJR3/#427 state, when one normal execution intent is submitted, then the Task advances through one continuation or one safe fresh Implement attempt, or records a categorized owner wait when safety cannot be established.

### Scope Boundaries

- Do not grant Maestro unrestricted filesystem, process, Git mutation, private Lane, or runtime database access.
- Do not inject raw diffs into every incident. Seal only the bounded source material required for this decision.
- Do not migrate, delete, rewrite, or mark historical Runs, receipts, effects, usage, or workspaces successful.
- Do not implement #422's entire Start/completion-intent contract, #435's stale-notification projection, or #11's general Incident Room and Graph repair surface.
- Do not add internal contract versions, compatibility shims, dual reads/writes, or migration code.

---

## Planning Contract

### Assumptions

- Existing `source.read` and project-source storage can expose a bounded immutable checkpoint or workspace evidence source once Bridge registers a real handle; if a required payload cannot fit the existing bounds, recovery waits with `content_incomplete` instead of exporting the whole workspace.
- The model proposal continues to express that the Task should proceed. The mechanical owner path, not a new model-facing `fresh_work` action, selects continuation or fresh execution.
- The preserved LJR3/#427 data and workspace are available under the repository's existing `.theora` paths for the final minimal acceptance. If they are unavailable, fixture verification remains valid but the issue cannot be closed as fully accepted.

### Key Technical Decisions

- KTD1. **Compose Investigation context from the stopped source Run.** When the current Node is an Investigation, Bridge resolves its `InvestigationSource.Run` and embeds the source Run's bounded Flow briefing plus matching Studio and Crew facts while retaining the analysis Run's envelope fence.
- KTD2. **Use explicit Studio workspace observation categories.** Move workspace observation into its own responsibility if needed to keep `internal/studio/execution_briefing.go` within the recommended budget, and return an opaque evidence identity plus category and observation time on every failure.
- KTD3. **Separate deduplication identity from apply-time source identity.** The deduplication key uses the causal incident, semantic Flow/Crew/Studio evidence, and current recovery executable identity. It excludes replacement Run identity, recovery-generated result envelopes, wall-clock time, polling, ordinary restart, and analysis-only revisions. The exact current source Run and result stay separate as apply-time CAS inputs; a changed recovery executable identity permits one reevaluation without introducing a contract version.
- KTD4. **Use model judgment only for a semantic recovery question.** The Conductor decides whether preserved progress remains useful for the Task and supplies the bounded evidence, guidance, and resume condition that justify that judgment. When owner facts already prove continuation impossible and safe fresh execution or wait is mechanical, Maestro skips another model call. Verified continuation uses the existing resume path, safe fresh work uses `RecoverTaskCompletion`, and unverifiable safety remains a durable wait.
- KTD5. **Revalidate the vector at the final apply boundary.** Existing Flow and Bridge checks gain the missing Studio workspace/effect/accounting and Crew authority comparison before any new execution effect.

### High-Level Technical Design

```mermaid
flowchart TB
  Stop[Flow settles source Run stop] --> Source[InvestigationSource keeps causal incident and source references]
  Source --> FlowObs[Flow source and lineage observation]
  Source --> CrewObs[Crew admitted and current authority observation]
  Source --> StudioObs[Studio source manifest workspace effect and accounting observation]
  FlowObs --> Envelope[Bridge bounded owner briefing]
  CrewObs --> Envelope
  StudioObs --> Envelope
  Envelope --> Same{Same incident and evidence vector?}
  Same -->|yes| Replay[Replay sealed command or receipt]
  Same -->|no| Decide[Maestro meaning decision]
  Decide --> Apply[Apply-time owner revalidation]
  Replay --> Apply
  Apply -->|verified source| Continue[Existing continuation path]
  Apply -->|safe settled fallback| Fresh[RecoverTaskCompletion fresh path]
  Apply -->|changed or unsafe| Wait[Durable owner wait]
```

### System-Wide Impact

- Flow gains enough source identity to preserve one causal incident across replacement Runs but remains the sole writer of Graph, Run, and Investigation lifecycle.
- Studio exposes more precise read-only observations and approved immutable source handles without widening Conductor tool authority.
- Maestro stops treating a process restart or duplicate poll as new evidence and continues to use its current command journal for lost-response recovery.
- Bridge composes owner facts and performs final cross-owner checks, but it does not become an authoritative writer for any subsystem.

### Risks and Mitigations

- **Evidence leakage:** Keep live paths, raw private context, and unbounded diffs out of the briefing; verify the `source.read` handle and byte bounds in focused tests.
- **False deduplication:** Exclude only non-material revisions. Include every owner digest whose change can alter continuation, fresh eligibility, effect safety, or authority.
- **False freshness:** A physical Git tree without a valid Studio receipt is not continuation evidence. Fresh execution is allowed only after existing effect/accounting checks pass.
- **Split recovery logic:** Keep all execution choices in the existing continuation and `RecoverTaskCompletion` paths; the new vector only supplies and validates evidence.

---

## Implementation Units

### U1. Preserve source-Run incident evidence

- **Goal:** Extend the current Investigation source and observation identity with usable source-Run references and causal incident continuity.
- **Requirements:** R1, R4, R10-R11.
- **Dependencies:** None.
- **Files:** `internal/flow/investigation.go`, `internal/flow/investigation_observation.go`, `internal/flow/investigation_test.go`, `internal/flow/investigation_observation_test.go`.
- **Approach:** Add only fields required to locate and validate existing Flow evidence. Keep checkpoint/result bytes with their current owners. Define the semantic evidence used for incident deduplication separately from the exact source Run/result used for apply-time CAS, so replacement Runs do not wake unchanged incidents while owner or recovery-executable changes do.
- **Patterns to follow:** Existing `Incident` inheritance, command digests, and `refreshInvestigationObservation` wake logic.
- **Test scenarios:**
  - A replacement stop with the same incident and unchanged owner evidence keeps one causal identity and does not become wake-ready.
  - A changed owner evidence digest becomes wake-ready exactly once.
  - A recovery executable change permits one reevaluation while an ordinary restart of the same executable replays the prior receipt.
  - A missing approved checkpoint reference preserves the source and emits a categorized evidence gap instead of fabricating content.
- **Verification:** Focused Flow tests show stable incident identity, correct wake behavior, and unchanged historical rows.

### U2. Categorize and expose Studio source evidence

- **Goal:** Make source workspace, checkpoint, effect, and accounting observations usable and diagnosable without exposing private state.
- **Requirements:** R2-R4.
- **Dependencies:** U1.
- **Files:** `internal/studio/execution_briefing.go`, `internal/studio/execution_workspace.go`, `internal/studio/execution_query_test.go`, `internal/studio/work_workspace_test.go`, `internal/studio/tools.go`.
- **Approach:** Reuse worktree receipts and bounded Git reads. Preserve opaque allocation identity and observation time on failure. Register a real approved source handle only for bounded evidence the Investigation Role may read.
- **Patterns to follow:** `ExecutionEvidenceReference`, `ProjectSource`, bounded Git output, and `source.read` authorization.
- **Test scenarios:**
  - Valid receipt and Git state report Base/HEAD/tree, dirty counts, completeness, and stable content digest.
  - Missing receipt, stale ownership, missing path, Git read error, and bounded content each report a distinct Studio-owned category.
  - Every supplied source handle is readable through `source.read`, while the raw workspace path and private Lane are absent.
- **Verification:** Focused Studio tests distinguish every category and prove bounded source access.

### U3. Compose source-Run owner briefing

- **Goal:** Give the general Investigation Role the original stop evidence it needs while retaining the analysis Run's authority fence.
- **Requirements:** R1-R4, R6.
- **Dependencies:** U1-U2.
- **Files:** `internal/bridge/agent_briefing.go`, `internal/bridge/execution_briefing.go`, `internal/bridge/execution_projection_test.go`, `internal/bridge/investigation_pipeline_windows_test.go`.
- **Approach:** Detect Investigation work from the claimed Node, resolve `InvestigationSource.Run`, and compose per-owner source facts into the existing `OwnerBriefingEnvelope`. Inline small required facts and attach only approved source handles for larger content.
- **Patterns to follow:** `ownerBriefingContext`, `workerExecutionBriefing`, per-owner `BriefingSource`, and the 64 KiB envelope limit.
- **Test scenarios:**
  - A Conductor receives the stopped source Run's workspace/checkpoint/effect/accounting evidence instead of the analysis scratch workspace.
  - Mixed observation times remain attributed per owner and are not labeled atomic.
  - Oversized or unavailable content becomes a categorized gap rather than a path-only artifact.
  - The envelope cannot grant execution authority or expose a private path.
- **Verification:** Focused Bridge fixtures can make a recovery decision using only the protected briefing and `source.read`.

### U4. Revalidate and apply continuation, fresh, or wait

- **Goal:** Connect the evidence-backed recovery disposition to the existing execution paths and reject stale decisions before effects.
- **Requirements:** R5-R9.
- **Dependencies:** U1-U3.
- **Files:** `internal/bridge/investigation_api.go`, `internal/bridge/task_completion_owners.go`, `internal/flow/investigation_apply.go`, `internal/flow/task_completion_restart.go`, `internal/flow/task_completion_restart_authority.go`, `internal/flow/task_completion_restart_safety_test.go`, `internal/bridge/investigation_pipeline_windows_test.go`.
- **Approach:** Carry the owner evidence vector with the sealed proposal and requery each owner at apply. Bridge mechanically maps an accepted proceed proposal to the existing continuation or `RecoverTaskCompletion` call, then returns a continued, fresh, or wait disposition with the exact task-completion receipt identity. Maestro validates and stores that result in its existing sealed command row so a lost response replays the same recovery receipt. Use continuation when exact source evidence matches, fresh execution when continuation is invalid but current owner evidence is safe, and a categorized wait when neither is safe.
- **Patterns to follow:** `TaskCompletionOwnerEvidence`, `InvestigationReceiptFor`, current Task intent and delegation checks, and command receipt replay.
- **Test scenarios:**
  - Valid source evidence continues the original work and preserves its Lane/workspace/checkpoint lineage.
  - Invalid continuation with settled effect/accounting produces one fresh Implement through `RecoverTaskCompletion`.
  - A Conductor reuse judgment with matching resume evidence permits continuation, while the same source with semantically unusable progress selects safe fresh recovery without another analysis.
  - Unknown effect, unresolved accounting, or damaged owner evidence produces a wait with owner, category, and wake condition.
  - A changed Graph, Crew digest, workspace digest, or effect state rejects the stale proposal before dispatch.
- **Verification:** Focused Flow and Bridge tests prove all three dispositions and final stale-evidence rejection.

### U5. Suppress duplicate unchanged recovery work

- **Goal:** Make restart, polling, and lost responses converge on the same incident command and receipt.
- **Requirements:** R10-R11.
- **Dependencies:** U1, U4.
- **Files:** `internal/maestro/incident/investigation.go`, `internal/maestro/incident/investigation_delivery.go`, `internal/maestro/incident/investigation_test.go`, `internal/bridge/investigation_restart_windows_test.go`.
- **Approach:** Reuse `maestro_investigations` and pending command rows. Key reevaluation by causal incident plus material owner evidence vector. Look up sealed commands and receipts before requesting another analysis or implementation action.
- **Patterns to follow:** Existing `maestro_investigation_commands`, observation replacement, and lost-response tests.
- **Test scenarios:**
  - Two replacement source Runs with one incident and unchanged evidence create one analysis/model call.
  - A lost apply response replays the sealed command and returns the stored receipt.
  - Restart with unchanged evidence creates no new analysis or Implement Run.
  - Material Studio or Crew evidence change opens one new reevaluation.
  - A changed recovery executable identity reevaluates one prior decision, while an ordinary restart of the same executable does not.
- **Verification:** Focused Maestro and Bridge restart fixtures show stable model and Run counts.

### U6. Align contracts and prove preserved-state progress

- **Goal:** Update the recovery contract and verify the accepted path against focused fixtures and the preserved LJR3/#427 state.
- **Requirements:** R12-R13.
- **Dependencies:** U1-U5.
- **Files:** `docs/execution-recovery-contract.md`, `docs/maestro.md`, `docs/execution-projections.md`, `roles/maestro-conductor/agent.md`, relevant focused tests under `internal/flow`, `internal/studio`, `internal/maestro/incident`, and `internal/bridge`.
- **Approach:** Document the evidence vector, three-way disposition, apply-time revalidation, and unchanged suppression at their owning contract locations. Run the preserved-state acceptance through the normal execution path without modifying historical data.
- **Test scenarios:**
  - The preserved project records baseline Run, investigation, workspace, effect, and usage identities before one execution intent.
  - The intent yields exactly one continuation or fresh Implement progression, or a precise owner wait if the stored evidence is genuinely unsafe.
  - Historical DB rows and workspace bytes remain unchanged except for append-only current recovery evidence.
  - The fresh structural checker reports no hard violation.
- **Verification:** Focused tests and preserved-state evidence satisfy issue #438; a fresh `structurecheck` binary exits 0.

---

## Verification Contract

Run only the focused commands whose packages changed, then the fresh structural gate. Do not run `go test ./...` or any equivalent full suite.

```powershell
go test ./internal/studio -run 'TestExecution(QueryBriefingPreservesLoopBudgetAndWorkspaceEvidence|WorkspaceObservationDetectsCurrentContents)|TestWorkRecovery(ValidWorkspacePrefersContinuation|MissingManifestRequiresOwnerAbsence)' -count=1

go test ./internal/flow -run 'TestInvestigation(NonResumingActionsAndObservationWake|AcceptedGuidanceResumesOriginalWork|ContinuationStopRetainsIncident)|TestTaskCompletion(PrefersVerifiedContinuationAfterFailedAnalysis|RestartRetiresFailedInvestigationAndClaimsFresh|RestartRejectsStaleOrUntrustedEvidence|AnalysisLimitWithoutNewAnalysis)' -count=1

go test ./internal/maestro/incident -run 'TestInvestigation(TerminalHistoryDoesNotRewrite|WaitProjectsExistingOwner|SealedCommandReopenLostResponse)' -count=1

go test ./internal/bridge -run 'TestExecutionProjectionComposesBoundedOwnerBriefing|TestInvestigation(ProductContinuation|ProductionReceiptTakeover)|TestDevelopmentAdmissionFailureAfterSettledWorkspaceKeepsRecovery' -count=1

go build -o .theora/scratch/issue-438/structurecheck.exe ./cmd/structurecheck
.theora/scratch/issue-438/structurecheck.exe -root .
```

The implementation may narrow each regular expression to newly added or directly affected tests. It must not broaden verification into the full suite.

---

## Definition of Done

- Every requirement R1-R13 is implemented or demonstrated by current owner evidence.
- Each feature-bearing unit has a focused regression that fails without its behavior.
- One causal incident with unchanged owner evidence produces no duplicate Investigation Run, Implement Run, or model call across polling, restart, or lost response.
- Continuation and fresh fallback both pass current Flow, Crew, and Studio checks immediately before dispatch.
- The preserved LJR3/#427 state advances or reports a precise safety blocker without rewriting history.
- Updated docs and the Maestro Conductor role describe the same current contract as the code.
- The focused commands run successfully and the fresh structural gate exits 0; the full suite is not run.
- Dead-end helpers, experimental branches, duplicate recovery paths, and obsolete expectations are absent from the final diff.
