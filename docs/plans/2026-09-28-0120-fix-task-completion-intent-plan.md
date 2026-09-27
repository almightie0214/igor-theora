---
title: "Task Completion Intent - Plan"
type: fix
date: 2026-09-28
topic: task-completion-intent
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Task Completion Intent - Plan

## Goal Capsule

**Objective:** An operator starts an unfinished Task range once, and Theora keeps that work moving toward completion without making the operator manage attempts.

**Means:** Treat Task execution as a durable completion intent. Reuse safe work when possible, start fresh work when necessary, and let Maestro recover exhausted execution paths.

**Product authority:** The user decisions captured in this plan, the current repository contract, and the live #385 evidence define the behavior. The plan owns Task completion intent and the minimum operator surface; #11 owns the future runtime question-and-answer surface, and #394 may later simplify the internal execution model.

**Planning baseline:** [Issue #422](https://github.com/almightie0214/igor-theora/issues/422), source `e8b905760d0a320b0168bad910a25425b94a6bb7`, and the preserved [#385 operating evidence](https://github.com/almightie0214/igor-theora/issues/385#issuecomment-5857465341).

**Open blockers:** None for implementation planning. Live acceptance remains unverified.

**Execution boundary:** This document specifies implementation and acceptance; writing it does not authorize starting the live Project. The implementing session must establish its development token budget and live execution authority before running U7. User cancellation, actual authority limits, unresolved conflicting effects, and exhausted approved resource budgets remain stop conditions.

---

## Product Contract

### Summary

An unfinished Task has one operator action: **Start**. After Start, Theora either continues safe preserved work or opens fresh execution and keeps the Task moving until its completion condition is met.

### Problem Frame

The current product can accept Start without creating a path forward. In #385, the original A implementation stopped with settled effects, a later investigation exhausted its retries, and a new Start receipt contained no recovery source. A remained parked even though it was unfinished and safe to execute again.

This exposes internal attempt state as a user problem. Operators care whether a Task can finish, not whether the next work is the first Run, a continuation, or another attempt.

### Key Decisions

- **One Start action.** (session-settled: user-directed — chosen over separate retry and continue controls: the operator cares about Task completion, not attempt identity.) Governs R1, R2.
- **Task completion intent outlives failed attempts.** (session-settled: user-directed — chosen over terminal Task failure after retry exhaustion: Run and investigation outcomes are internal history while a completion path remains.) Governs R2, R5, R8.
- **The system chooses continue or fresh execution.** (session-settled: user-directed — chosen over asking the operator how to recover: owner evidence determines whether work can be preserved safely.) Governs R3, R4, R6.
- **Maestro owns ordinary recovery.** (session-settled: user-approved — chosen over routine operator intervention: only new authority or an irreversible product decision may require a user response.) Governs R6–R8.
- **The Task list shows execution shape, not internal failure taxonomy.** (session-settled: user-directed — chosen over parked, failed, retry, and action-required labels: the operator needs the active work and selected frontier.) Governs R10, R11.

### Actors

- A1. **Operator:** chooses a Task or endpoint and starts the intended range.
- A2. **Flow:** owns the durable completion intent, dependency frontier, Task lifecycle, and execution authority.
- A3. **Studio:** preserves and validates model, Tool, workspace, effect, usage, and continuation evidence.
- A4. **Maestro:** investigates exhausted or stuck paths and directs recovery through the existing owners.

### Requirements

**Execution intent**

- R1. Every unfinished Project, Goal, or Task target that is eligible for operator execution offers one Start action; the operator never chooses retry versus continue.
- R2. Start establishes or refreshes execution intent for the selected unfinished membership until each Task completes or an existing explicit stop, cancellation, or supersede authority changes that intent.
- R3. Each owner must prefer a verified continuation when preserved work, authority, workspace, budget, and effect evidence are safe to reuse.
- R4. When no safe continuation exists and prior effects are settled, Flow must open fresh execution from the Task's accepted inputs and current approved authority without rewriting earlier Runs.
- R5. Retry exhaustion, a failed investigation, a missing continuation source, or the absence of a reusable checkpoint must not by itself make an unfinished Task impossible to Start.
- R6. Unknown or unsettled effects must block only conflicting new effects while Maestro and the effect owner reconcile them; they must not be cleared, repeated, or reported as success.
- R7. An accepted Start must lead to active execution, a dependency or resource wait that can be reevaluated, or a Maestro-owned recovery path; it must not leave an unexplained dead end.

**Recovery ownership**

- R8. Maestro must keep recoverable stuck or exhausted work moving through the normal Flow, Crew, Studio, and Bridge paths without routine operator intervention.
- R9. Only a need for new authority, credentials, destructive action, or an irreversible product decision may produce a user decision request; the Task's execution intent remains preserved while that request is unresolved.

**Operator presentation**

- R10. The Task list must distinguish completed work, currently active work, and the operator-selected execution frontier with color plus an accessible non-color cue.
- R11. Internal attempt, retry, investigation, and checkpoint history remains available in detailed execution evidence but is not a primary Task status or operator control.

**Live #385 recovery**

- R12. The existing #385 Project, Goal, Task, Run, receipt, budget, and effect evidence must be recovered in place without resetting the database, duplicating the Goal, or rewriting historical outcomes.
- R13. On a fixed binary, one new Start for #385 A must create actual forward progress by continuing verified work or opening a fresh A execution; after A completes, the already-started B must enter execution through its existing dependency automatically.

### Key Flow

```mermaid
flowchart TB
  Start[Operator starts unfinished scope] --> Intent[Flow preserves completion intent]
  Intent --> Evidence{Safe continuation exists?}
  Evidence -->|Yes| Continue[Continue preserved work]
  Evidence -->|No, effects settled| Fresh[Open fresh execution]
  Evidence -->|Effect uncertain| Reconcile[Maestro directs owner reconciliation]
  Reconcile --> Evidence
  Continue --> Outcome{Task complete?}
  Fresh --> Outcome
  Outcome -->|No| Recover[Maestro investigates and changes the execution path]
  Recover --> Evidence
  Outcome -->|Yes| Next[Complete Task and admit the next dependency]
```

- F1. Start an unfinished range
  - **Trigger:** The operator chooses a Task or endpoint and presses Start.
  - **Actors:** A1, A2
  - **Steps:** Flow freezes the current membership and authority, preserves the completion intent, and admits the current dependency frontier.
  - **Outcome:** Every selected unfinished Task is either active or has a concrete owner-managed path to activity.
  - **Covers:** R1, R2, R7.

- F2. Choose the next safe execution
  - **Trigger:** A selected Task has no active progress or a prior Run stopped.
  - **Actors:** A2, A3, A4
  - **Steps:** Owners validate preserved work and effects, continue it when safe, or open fresh execution when no safe continuation remains.
  - **Outcome:** Attempt history is preserved while the Task moves toward completion.
  - **Covers:** R3–R8.

- F3. Complete A and release B
  - **Trigger:** #385 A receives a new Start on the fixed runtime.
  - **Actors:** A2, A3, A4
  - **Steps:** A makes actual execution progress, completes through the ordinary Gate, Review, and publication path, and satisfies B's existing dependency.
  - **Outcome:** B enters execution without another operator command.
  - **Covers:** R12, R13.

### Acceptance Examples

- AE1. **Covers R3, R4, R5.** Given an unfinished Task whose last attempt failed with settled effects and no usable checkpoint, when the operator presses Start, then Theora opens fresh execution and retains the failed attempt as history.
- AE2. **Covers R3, R11.** Given an unfinished Task with a valid checkpoint, workspace, authority, and settled effects, when the operator presses Start, then Theora continues the preserved work without exposing a retry-versus-continue choice.
- AE3. **Covers R6–R9.** Given an unfinished Task with an unknown external effect, when its execution intent remains active, then the conflicting effect stays protected while Maestro directs reconciliation; no duplicate effect is sent and no success is fabricated.
- AE4. **Covers R5, R7, R8.** Given a failed or exhausted investigation that did not eliminate the Task's completion path, when Start is requested, then the exhausted investigation does not become a terminal Task state and Maestro supplies a new recovery path.
- AE5. **Covers R10, R11.** Given several Tasks with a selected endpoint and one active Task, when the operator views the list, then the endpoint range, active work, and completed work are distinguishable without reading retry, parked, or investigation labels and without relying on color alone.
- AE6. **Covers R12, R13.** Given the preserved #385 database where A is parked after `runtime_source_missing` and an exhausted investigation while B waits on A, when the fixed binary receives one new Start for A, then A reaches a real Run and completion, B is admitted automatically, and all prior Runs and receipts remain unchanged.

### Scope Boundaries

- In scope: Task execution intent, Start behavior, owner selection between continuation and fresh execution, Maestro recovery of exhausted paths, the minimal Task-list projection, and live recovery of #385.
- Existing explicit stop, pause, cancellation, supersede, scope, budget, authority, and effect-safety rules remain in force unless a later design changes them directly.
- The runtime question-and-answer surface is deferred to #11; this work only preserves the decision request and execution intent.
- A full replacement of the internal Graph, NodeRun, or Task Run model is deferred to #394 and is not a prerequisite.
- Historical attempt evidence stays readable; this work does not migrate old formats, erase Runs, or collapse detailed logs into the Task list.

<!-- ce-section: work-relationships -->
### How This Work Fits Together

This plan owns the operator promise that a started unfinished Task keeps a path to completion, including the current #385 recovery.

- **Shares product direction with #394:** a later Task Run simplification may change the internal representation but must preserve this completion-intent behavior.
- **Defers runtime questions to #11:** Incident Room and user-attention work may add the question-and-answer surface without changing ordinary automatic recovery.
- **Builds on #400:** existing effect, receipt, workspace, and interrupted-execution preservation remains the safety substrate for deciding whether to continue or start fresh.

### Dependencies and Assumptions

- Current owner boundaries remain: Flow writes Task and Run lifecycle, Studio writes execution evidence, Maestro directs exceptional recovery, and Bridge composes their commands.
- The existing #385 evidence is a supported current-contract execution, not legacy data to migrate or rewrite.
- Progress Lease and no-progress detection provide observation and correction, while token budgets, scope, authority, and effect fences continue to enforce their own safety boundaries.

### Sources / Research

- `docs/graph-execution.md` — NodeRun failure, Task failure, and completion-path semantics.
- `docs/decisions/task-status-presentation.md` — current Task status and historical retry presentation rules.
- `docs/execution-recovery-contract.md` — owner boundaries and preserved execution recovery.
- `docs/plans/2026-09-25-issue-400-execution-recovery-plan.md` — interrupted effect and receipt recovery substrate.
- `internal/bridge/session_provider_wake.go` and `internal/flow/execution_wake.go` — current explicit Start continuation boundary.
- GitHub issues #385, #11, and #394 — live blocked acceptance, deferred user questions, and broader execution-model review.

---

## Planning Contract

**Product Contract preservation:** Product Contract unchanged. R1–R13 and the five settled product decisions remain the authority for this plan.

### Existing Behavior and Design Review

The requested direction is feasible without replacing the Task/Graph model. The implementation must repair the complete path from accepted Start to owner admission; widening one source query is insufficient.

| Current behavior | Source | Required change |
| --- | --- | --- |
| Start persists membership and clears only its own hold; its receipt can contain no recovery source. | `internal/flow/scoped_execution_control.go`, `execution_wake.go` | Account for every selected unfinished Task with an executable or reevaluable path. |
| Bridge looks only at `CurrentRuns`; continuation preparation requires a Studio manifest. | `internal/bridge/session_provider_wake.go` | Query Task lineage through Flow and distinguish unavailable continuation from unverified safety. |
| `loadContinuation` automatically inherits the latest parked result. | `internal/flow/continuation.go` | Make an authenticated fresh decision explicit, so old continuation is not accidentally reattached. |
| Investigation adds a `RequiresSuccess` edge into the original source. Failed analysis has no proposal or wake path. | `internal/flow/investigation_analysis.go`, `internal/maestro/incident/investigation.go` | Retire the exact obsolete recovery dependency in the current projection and route exhaustion through owner recovery. |
| Task completion considers failed and parked nodes across the execution graph. | `internal/flow/decision_completion.go` | Retire only verified replaced work in the new revision; historical failures must not veto the replacement completion. |
| Studio budget identity normally includes Node ID. | `internal/studio/budget_store.go` | Carry a verified accounting lineage when fresh work uses new Nodes. |

### Key Technical Decisions

- KTD1. **Reuse scope and hold as completion intent.** R1, R2, R7 use Flow's existing frozen membership, hold generation and pause controls. Do not introduce a second Task lifecycle or intent manager. Add per-Task path evidence to the existing Flow command/event journal. Bind each decision to Task intent digest, scope revision, hold generation, Graph revision and exact source results. Start commits the intent, path references and command receipt atomically; owner work after commit can be recovered after restart.
- KTD2. **Flow selects the path; owners supply facts.** For R3–R7, replace boolean-only readiness with owner evidence that distinguishes verified continuation, verified fresh eligibility and a named blocker. Flow reads the Task's relevant lineage, including earlier Graph revisions and exhausted investigation results. Crew validates current authority; Studio validates execution, workspace and accounting evidence; Flow validates lifecycle, call/operation and resource fences. An unavailable owner read yields a retryable owner wait, never evidence of absence. Admission and the actual effect boundary revalidate the facts.
- KTD3. **Fresh execution appends a development attempt in the same Task.** For R4, R5 and R12, reuse the existing development revision machinery and workflow definitions. Preserve Project, Goal, Task, Graph and branch identities, then add the unfinished work and its required Finalize/Prepare/Gate/Review/Publish successors. Inputs come from accepted Task artifacts and current approved authority. Keep the semantic Review/Fix round unchanged for operational recovery. The new attempt has explicit source provenance but no invented `ContinuationRun`, checkpoint or success. Preserve accepted effects and outputs that already satisfy work; reconciliation or existing integration reentry handles a recorded publication, not a second publish attempt.
- KTD4. **Retire the exact obsolete control closure.** For R5, R7 and R13, a fresh attempt supersedes only owner-verified inactive source work, its unused descendants and the exhausted recovery nodes blocking that work. Copy definitions and projections into a new Graph revision using existing CAS transactions; mark replaced nodes retired/skipped only in that new projection with the recovery receipt as reason. Original Graphs, Run claims/results and accepted artifacts remain immutable. Genuine prerequisite edges, active siblings, accepted consumers and protected resources constrain the closure. Do not globally ignore failed nodes or loosen correction validation for unrelated workflows.
- KTD5. **Accounting continuity is independent of workspace continuity.** For R4 and R6, Studio must authenticate the original cumulative account when a fresh attempt changes Node identity. Extend the existing sealed predecessor-account pattern used by Fix to the Flow-issued recovery lineage; never accept an arbitrary account ID from the model or API caller. Carry consumed usage, approvals, unsettled meters and supervisory evidence without requiring a reusable workspace. A missing manifest proves only that continuation is unavailable. A new empty account is allowed only when the owner verifies that the original work never had an account or unaccounted invocation. Existing damaged or unresolved accounting produces an owner wait, not a zero balance. Start never issues new budget authority.
- KTD6. **Maestro recovery is durable and observation-driven.** R7–R9 use the existing incident reconciliation and sealed-command delivery pattern. Flow's common path decision serves both operator Start and Maestro recovery, with their different authority origins retained. Maestro cannot forge Start or clear holds. A failed/exhausted analysis is input to deterministic recovery first; a new Conductor invocation is needed only for an unresolved semantic decision. Retain retry and analysis policy limits as limits on those actions, but route exhaustion to another safe path or an explicit authority/resource wait. Never reset their counters by renaming work. Unchanged polling or a revision created by recovery itself is not new evidence; new source outcomes, owner observations or approved changes permit reevaluation. Do not add a recovery attempt cap.
- KTD7. **The primary list reflects owner facts.** R10 and R11 use separate selected-membership, active-work and completed facts, because selected and active can both be true. The selected frontier comes from accepted Flow membership/endpoints; clicking a detail row does not select execution. Show an icon or text as well as color. A waiting or recovering Task is not shown as actively executing. Keep stop/pause and genuine authority-decision evidence available; retain Run failures and recovery details in the existing detail surface. No new runtime question UI is included.

### Alternatives Considered

Changing only the Start source query is smaller but leaves missing Studio manifests, investigation dependencies, failed-node completion aggregation and automatic recovery unresolved. A separate completion manager duplicates scope and lifecycle ownership. Both are rejected.

Reusing the original Node for fresh work would preserve its budget key automatically, but requires repurposing its failed projection and implicit continuation binding. Appending an attempt fits existing workflow replacement and preserves an explicit history boundary. KTD5 is the necessary additional accounting work; a new Node without that lineage is not an acceptable shortcut. No experiment is needed to choose between these mechanisms: their current state and identity contracts establish the tradeoff.

### High-Level Technical Design

```mermaid
flowchart TB
  UI[Operator Start] --> Bridge[Bridge composition]
  Maestro[Maestro recovery] --> Bridge
  Bridge --> Flow[Flow intent and path transaction]
  Crew[Crew authority evidence] --> Bridge
  Studio[Studio execution and accounting evidence] --> Bridge
  Flow --> Journal[Flow command and event journal]
  Flow --> Claim[Normal Flow claim]
  Claim --> Runtime[Existing Crew and Studio admission]
  Runtime --> Result[Owner settlement and publication evidence]
  Result --> Flow
  Flow --> Maestro
```

```mermaid
sequenceDiagram
  participant Caller as Operator or Maestro
  participant Bridge
  participant Flow
  participant Owners as Crew and Studio
  Caller->>Bridge: Start or recovery command
  Bridge->>Flow: Receipt lookup and current Task lineage
  Bridge->>Owners: Read current authority and execution evidence
  Bridge->>Flow: Apply bound path decision
  Flow->>Flow: Recheck CAS, holds, effects; commit intent and receipt
  Flow-->>Bridge: Active, wait or durable recovery reference
  Bridge-->>Caller: Immutable receipt
  Bridge->>Flow: Existing scheduler wake
  Flow->>Owners: Normal claim and current admission
```

The response does not claim a model started merely because a path was recorded. A receipt can point to durable recovery pending delivery; the owner projection then reports the actual current execution separately.

| Condition in selected unfinished work | Path and reevaluation source |
| --- | --- |
| Authorized execution already active | Attach to active work; no duplicate claim. |
| Safe continuation proven by all relevant owners | Existing verified continuation path, preserving its authentic Run/Lane/workspace lineage. |
| No reusable continuation; fresh work and accounting proven safe | KTD3 replacement attempt through normal admission. |
| Dependency, capacity, quota or conflicting effect prevents admission | Wait with responsible owner, exact evidence and observable wake trigger; independent work remains eligible. |
| Failed investigation or a path requiring semantic repair | Durable Maestro recovery, with KTD6 preventing repeated unchanged analysis. |
| New authority or an irreversible choice is required | Preserve intent and decision evidence under R9; use existing authority mechanisms, defer the new question surface to #11. |
| Explicit hold, pause, cancellation or supersede applies | Honor that authority; a background wake cannot clear it. |

### Assumptions and Boundaries

- The #385 state described by the linked owner receipts remains available. U7 re-observes it; planning has not inspected or mutated the live database.
- The operational baseline is the existing self-hosting development workflow. Existing eligible non-development Task targets still receive Start and an owner-managed path; the fresh development builder must reject unsupported workflow shapes into explicit recovery rather than silently accepting an empty path.
- New recovery records use owner-created additive tables/indexes only if the existing journals cannot support the required lookup. Their absence is a supported fresh initialization, not a reason to convert old rows or reject service startup.
- Implementation spans the owners in one coordinated current-contract change. U1–U7 are work units, not separately deployable partial contracts. Complete local owner integration before replacing the #385 runtime.
- No new dependency is expected. Preserve structure budgets by separating path decisions, persistence, owner evidence and presentation. `internal/flow/development_settle.go` is already a large concentration point; do not accumulate the new recovery policy there merely to reuse its private helpers.

---

## Implementation Units

### U1. Persist a path for every accepted Task intent

**Goal:** Make accepted Start accountable for the selected unfinished membership.

**Requirements:** R1, R2, R5, R7; F1. **Dependencies:** None.

**Files:** `internal/flow/scoped_execution_control.go`, `scoped_execution_preview.go`, `scoped_execution_query.go`, `execution_wake.go`; new `internal/flow/task_completion.go`, `task_completion_store.go`, `task_completion_test.go`; existing `internal/flow/scoped_execution_control_test.go` and `scope_claim_safety_test.go`.

**Approach:** Apply KTD1–KTD2. Add a Task-lineage query and a typed path receipt using existing journals. Keep selection/intent separate from current execution. A missing candidate produces a durable recovery obligation instead of empty accepted success. Start replay returns the original receipt before reevaluation; a changed observation uses a new command and current CAS. Establish membership before evaluating its admission within the transaction.

**Patterns:** `StartExecution`, `LookupExecutionStart`, `scopeClaimAdmission`, `persistCommand`.

**Test scenarios:**

1. Existing active, dependency-blocked, never-started and failed-investigation Tasks each receive an active/wait/recovery reference, including mixed Project and Goal targets.
2. Same ID and payload replay returns the original receipt; changed payload conflicts; stale Graph/scope/hold generation makes no mutation.
3. A concurrent stop or pause fences the replacement; parent/child holds and frozen membership remain effective.
4. A transaction fault rolls back membership, hold changes, recovery obligation and receipt together; restart finds a committed obligation exactly once.

**Verification:** No selected unfinished Task is omitted from the disposition; existing scope and command safety cases remain valid.

### U2. Validate fresh eligibility and preserve Studio accounting

**Goal:** Distinguish unusable continuation from safe fresh admission without losing budget or effect evidence.

**Requirements:** R3, R4, R6, R9, R12; F2. **Dependencies:** U1 evidence contract.

**Files:** `internal/studio/work_session.go`, `work_workspace.go`, `implementation_continuation.go`, `budget_store.go`; new `internal/studio/work_recovery.go`, `work_recovery_test.go`; existing `internal/studio/budget_accounting_test.go`, `work_session_test.go`, `work_workspace_test.go`. Wire the sealed recovery lineage through the existing admission request types when implementing.

**Approach:** Apply KTD2 and KTD5. Add owner evidence for continuation availability, source-account identity and fresh admission constraints. Retain existing manifest-based continuation checks. A fresh admission has no workspace continuation binding, but its trusted accounting source is independent. Flow call reservations/operations remain Flow-owned facts and cannot be replaced by Studio's account observation.

**Patterns:** `WorkSession`, `PlanWorkWorkspace`, `claimBudget`, `priorBudgetTerminal`, `approveBudgetLimits`, and existing Fix account lineage.

**Test scenarios:**

1. Covers AE2. Valid checkpoint/workspace/authority preserves authentic continuation lineage and consumption.
2. Covers AE1. Missing manifest with owner-proven no prior admission permits fresh workspace admission; unavailable lookup, orphaned receipt or unresolved claim does not.
3. A fresh Node for previously charged work uses the same cumulative account; a same/different budget reference cannot reset consumption or silently raise limits.
4. Unknown capped usage, unresolved external effect or a live predecessor blocks conflicting admission; an unrelated account/workspace remains usable.
5. A forged or cross-Task accounting source is rejected; concurrent claims cannot acquire the same account head.

**Verification:** Fresh admission and continuation have distinct provenance while all existing budget/effect guards still apply.

### U3. Install fresh work and retire only obsolete recovery dependencies

**Goal:** Give a Task with an exhausted investigation a valid path through publication and completion.

**Requirements:** R4–R7, R12, R13; F2, F3. **Dependencies:** U1, U2.

**Files:** New `internal/flow/task_completion_restart.go`, `task_completion_restart_test.go`; existing `internal/flow/development_expansion.go`, `development_revision_store.go`, `conflict_repair_graph.go`, `continuation.go`, `decision_completion.go`; tests `internal/flow/development_lineage_test.go`, `development_sibling_test.go`, `development_atomic_test.go`, `continuation_test.go`.

**Approach:** Apply KTD3–KTD5. Build an authenticated fresh-work delta through the existing development workflow. Extend binding for a new Implement submission and downstream Finalize input. Add a recovery-specific replacement validation rather than relaxing the Review/Fix replacement rules. Retire the old source and exactly matched failed analysis in the new projection, detach their obsolete control effect from new work, and replace affected completion leaves. Preserve original records and accepted sibling outputs. Carry the explicit fresh/accounting binding into normal claims so `loadContinuation` cannot resurrect the missing source manifest.

**Patterns:** `developmentAttemptNodes`, `developmentAttemptBindings`, `buildDevelopmentRevision`, `persistDevelopmentRevision`, `developmentCompletion`.

**Test scenarios:**

1. Covers AE1 and AE4. Old parked Implement plus failed investigation produces a new eligible Implement, with no dependency on the failed analysis and no false analysis success.
2. Completing the replacement Gate/Review/Publish can complete A; the obsolete parked/failed nodes no longer veto it. A real unrelated failed prerequisite still blocks.
3. A live sibling, accepted consumer outside the replacement closure or unresolved effect rejects unsafe replacement without changing history.
4. Concurrent recovery decisions and restart after commit produce one attempt; stale decisions fail CAS.
5. Original Graph definitions, Run claims/results, receipt digests and accepted artifacts remain unchanged; operational recovery does not advance the semantic Review/Fix round.
6. An already recorded publication routes to owner confirmation/reentry; fresh work does not republish the same accepted effect.

**Verification:** The exact failed-investigation topology reaches a normal development claim and completion in focused Flow tests, with history and safety boundaries preserved.

### U4. Connect Start and recovery through Bridge owner composition

**Goal:** Make both entry points use the same validated Flow decision and normal scheduler.

**Requirements:** R1, R3–R7, R12; F1, F2. **Dependencies:** U1–U3.

**Files:** `internal/bridge/session_provider_wake.go`, `execution_projection.go`, `investigation_api.go`, `work_agent.go`, `agent_dispatch.go`, `session_loop.go`, `development_effect_recovery.go`; new `internal/bridge/task_completion.go`, `task_completion_windows_test.go`; existing `internal/bridge/local_api_execution_control_test.go`, `session_wake_test.go`, `project_budget_continuation_windows_test.go`.

**Approach:** Compose KTD2 owner reads and carry trusted recovery/accounting evidence through normal claim preparation. Replace `CurrentRuns` as the recovery eligibility boundary with the Flow lineage query; keep history display limits separate. Receipt lookup precedes new work. A committed decision wakes the existing session loop, and restart drains pending owner work. Projection consumes the per-Task path instead of repeatedly offering Start just because a historical Run was parked.

**Patterns:** `startExecution`, `reconcileExecutionOperations`, `developmentSession.run`, existing investigation API handlers.

**Test scenarios:**

1. Covers AE4. Current failed investigation and earlier manifest-missing source yield one real Studio admission through the ordinary API/Flow/Crew/Studio path.
2. A lost Start response, disconnect before wake or runtime restart leaves recoverable committed work and no duplicate dispatch.
3. A missing manifest for an unresolved native operation remains protected; it is not confirmed merely to make fresh admission pass.
4. Current Crew/account denial reports the responsible owner and wake condition; repairing approved configuration causes reevaluation without another Start.
5. Multiple selected Tasks retain independent progress when one source read or conflicting resource is blocked.

**Verification:** The API receipt, Flow claim, Studio manifest and actual provider fixture request agree; a receipt alone is insufficient evidence of execution.

### U5. Recover exhausted investigations through Maestro

**Goal:** Continue eligible work after ordinary retry/recovery exhaustion without routine operator commands.

**Requirements:** R5–R9; F2. **Dependencies:** U1–U4.

**Files:** `internal/flow/investigation.go`, `investigation_observation.go`, `investigation_replan.go`, `investigation_analysis.go`; `internal/maestro/incident/investigation.go`, `investigation_delivery.go`; new `internal/maestro/incident/task_completion.go`, `task_completion_test.go`; existing `internal/flow/investigation_crash_test.go`, `investigation_observation_test.go`, `internal/bridge/investigation_pipeline_windows_test.go`, `investigation_restart_windows_test.go`; `roles/maestro-conductor/agent.md`.

**Approach:** Apply KTD6. Expose exact failed analysis outcome through the Flow query. Maestro seals and delivers a typed recovery command before considering new model analysis, using the existing pending-command drain pattern. Preserve terminal attempt records while directing eligible original work into U3. Feed failures needing semantic repair to the registered Conductor under remaining authority and explicit correction. Preserve decision evidence for genuine new authority under R9.

**Patterns:** `ReconcileInvestigations`, `reconcilePendingInvestigations`, `TestInvestigationSealedCommandReopenLostResponse`.

**Test scenarios:**

1. Covers AE4. Exhausted analysis with safe original work and available authority selects fresh work without another diagnostic model call.
2. Retry/analysis limits prevent their disallowed action but do not erase intent; an actually exhausted resource allowance remains a named wait/authority decision without refill.
3. Repeated unchanged observations and self-generated revisions do not create new attempts; a meaningful new owner result enables one new evaluation.
4. Covers AE3. Unknown effect remains fenced, independent work progresses, and confirmed owner reconciliation wakes recovery once.
5. Restart after Flow commit but before Maestro acknowledgment replays the sealed command; stop/pause/supersede during delivery fences new work.

**Verification:** Automatic recovery uses the production Maestro→Bridge→Flow route, survives lost responses and requires no fabricated operator Start.

### U6. Show selected, active and completed work and update contracts

**Goal:** Present the operator's execution range and real activity without exposing retry mechanics as primary controls.

**Requirements:** R1, R2, R7, R9–R11; F1. **Dependencies:** U1, U4, U5.

**Files:** `web/scope-model.js`, `scope.js`, `task-graph-model.js`, `task-graph.js`, `task-list.js`, `shell.css`, `themes.css`; `web/test-scope.mjs`, `test-scope-browser.mjs`, `test-task-status.mjs`, `test-list-page.js`; `internal/bridge/execution_projection.go`, `execution_briefing.go`; `docs/graph-execution.md`, `execution-recovery-contract.md`, `execution-resume.md`, `work-session.md`, `agent-run-budget.md`, `maestro.md`, `flow-conflict-analysis.md`, `decisions/task-status-presentation.md`.

**Approach:** Apply KTD7. Keep Start as one execution verb, with exact/through-task target selection in the existing surface. Bind row/list/graph indicators to current owner evidence, with explicit stale/unavailable presentation. Update the listed contracts only where KTD1–KTD7 change behavior; preserve stable links and avoid copying progress counts. Reconcile the old task-status guidance that makes runtime recovery a primary user action.

**Test scenarios:**

1. Covers AE5. Selected endpoint/range, active A, waiting B and completed work are distinguishable by text/icon and color; detail-row selection does not change the frontier.
2. Failed investigation appears in Run details, while the Task list shows selected recovery/wait accurately and offers no retry/continue choice.
3. Stale or unavailable owner data never displays fabricated progress; stop, pause and authority-decision evidence remain discoverable.
4. Desktop and 320px viewport retain keyboard focus, accessible names and usable controls after Start, refresh and completion.

**Verification:** Existing scope/status/browser checks cover the new owner projection and both viewports; the current documents agree with the implementation.

### U7. Verify the preserved #385 Project through the official pipeline

**Goal:** Prove R12 and R13 on the original operating state after local validation.

**Requirements:** R3–R8, R12, R13; F3, AE6. **Dependencies:** U1–U6 and exact-candidate review/gate.

**Files:** Existing `internal/bridge/investigation_pipeline_windows_test.go` and U4 fixture for the minimum formal-pipeline regression; live evidence under `.theora/scratch/`; final verification evidence in the implementation PR linked to #422 and #385. No separate acceptance runner or temporary Role contract.

**Approach:** First use the official product entry point with the minimal equivalent fixture topology to expose the blocked boundary. After focused validation, rebuild the exact candidate and record its source/binary identity. Re-observe the preserved Project, original A/investigation, B intent, account/budget and effect evidence. Replace the runtime through normal shutdown/start and submit one fresh A Start. Observe actual agent work, A's Gate/independent Review/non-force publication and exact target confirmation, then B's automatic admission. Historical immutable evidence is compared before and after; legitimate new records and cumulative usage are expected changes.

**Test scenarios:**

1. Covers AE6. The original #385 A reaches actual execution and completion; B enters via `requires_success` without an additional operator command.
2. Original Run results, claims, receipts and effect/usage history remain readable and unmodified; no duplicate Goal, database reset or copied live state is used as acceptance.
3. If the observed state differs or authority/effects block admission, record the exact owner boundary and remaining work. Do not repeat Start, mint new budgets, manually assemble internal IDs or declare completion from fixtures.

**Verification:** Only the linked live owner receipts and exact target confirmation satisfy #385/#422 acceptance. Local fixture success remains a separate result.

---

## Verification Contract

Implementation follows the repository's smoke-first rule: establish the failure in the current formal product path with a minimal job before expanding tests. Planning itself performs source and document review only; no test, structure gate or live execution is claimed here.

| Area | Focused evidence required |
| --- | --- |
| Flow | Scoped Start replay/CAS, mixed membership, fresh topology, obsolete-analysis retirement, sibling/prerequisite safety and A→B admission. Extend the U1/U3/U5 tests. |
| Studio | Verified continuation, missing-manifest fresh admission, sealed cumulative accounting across Nodes, unknown usage/effect fences and duplicate account-head admission. |
| Bridge/Maestro | Formal pipeline fixture, automatic exhaustion recovery, pending command restart/lost response and real owner wake. Use Windows integration coverage already present. |
| Web | Run `node web/test-scope.mjs`, `node web/test-task-status.mjs` and the affected existing browser checks; visually inspect desktop and 320px. |
| Structure | Build a new checker from `./cmd/structurecheck` into `.theora/scratch/issue-422/` and run it with `-root .` only after that build succeeds. Keep JSON stdout and diagnostic stderr. No prior binary fallback. |
| Review/integration | Independent Reviewer on the exact candidate, structural pass, reviewed tree identity, non-force integration and target ref confirmation per AGENTS.md. External-model review is not authorized by this plan. |
| Live acceptance | U7 evidence from the original #385 Project, separately recorded from provider fixtures and unit tests. |

Use selected test names in the touched Go packages first. Broaden only after new changes, failures or unresolved concerns justify it. Existing tests enforcing the replaced user-driven recovery behavior must be updated to the new contract while preserving their authority, idempotency and effect-safety assertions.

The implementation session records its total development token budget before work and preserves remaining work on exhaustion. U7 also obeys existing runtime budgets and authority. No elapsed-time completion budget, step cap or hidden recovery-count limit is added.

---

## Definition of Done

- R1–R13 have the unit and live evidence described above; no accepted Start has an unowned dead end.
- Ordinary recovery can reach a verified continuation, safe fresh work or an actionable owner wait without routine operator retry management.
- Original evidence remains intact, cumulative accounting is preserved, and unsafe or stale commands create no new conflicting effect.
- U6 presentation and current design documents agree with the implemented contract.
- The exact candidate has focused verification, fresh structure-gate evidence and independent review; abandoned code paths and unneeded compatibility branches are removed.
- The preserved #385 A completes through the required publication path and already-started B is admitted automatically. Until that live evidence exists, neither #385 nor #422 is complete.
- Issue progress is recorded once on #422; implementation, review and acceptance evidence is recorded once in its PR and linked. Plan units do not become a second progress ledger.
