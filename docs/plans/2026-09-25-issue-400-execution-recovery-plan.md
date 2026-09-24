---
title: "fix: Continue interrupted execution from owner evidence"
type: fix
date: 2026-09-25
artifact_contract: ce-unified-plan/v1
product_contract_source: github-issue
origin: https://github.com/almightie0214/igor-theora/issues/400
execution: code
---

# Interrupted execution recovery

## Goal Capsule

**Objective:** Interrupted work can continue from its preserved workspace and results while only genuinely conflicting effects remain protected.

**Means:** Reuse Flow takeover, Studio replay and the existing Bridge session loop (KTD1–KTD5).

**Authority:** The current user request, repository contract and issue #400 define the work. The user authorizes implementation, focused verification, independent local review, PR merge and issue closure. No whole-suite run, external-model review or operational provider/DB mutation is authorized. The user's explicit waiver applies to this Codex development session's budget preparation, not product Run budgets.

**Delivery:** One coherent PR, non-force integration into current main, exact reviewed-tree identity and target-ref confirmation. The implementing session owns integration and closure. Stop only for an actual unavailable prerequisite or a decision outside the authorized scope; preserve work and evidence.

---

## Product Contract

### Summary

Apply issue #400's common recovery rules to the current owners. Preserve original execution/effect/usage records, deliver interrupted Tool outcomes to the next context, and retry observation inside the existing session. This enables the recovery substrate consumed by #380 without implementing its user controls.

### Problem Frame

At investigation baseline `fca5231f5610d8573917d023de0f0d96f16d73bc`, `ToolEffectUnknown` becomes `ErrConflict` in both receipt replay and immediate Tool dispatch. Flow excludes every nonsettled operation and integration intent from same-Run takeover. Session recovery is skipped at full capacity and transient errors can suppress its next timer. These conditions still match #400; it has not been superseded by main.

### Requirements

The R-IDs preserve the corresponding issue #400 contract meanings; the issue remains the upstream detailed acceptance source.

R1. Restore and reobserve recoverable work by default. Auxiliary briefing/telemetry failure must not terminate unrelated execution; unreadable essential originals and real persistence failure retain explicit reasons and next actions.

R2. Restore from Studio's original manifest, context, requests, responses, Tool receipts, progress and budget. Reuse committed evidence newer than the last checkpoint, including before the first progress record, without repeating completed effects or replacing the workspace.

R3. Preserve an incomplete Tool's original identity and unknown effect. Durably record that its interruption was consumed into the next context, using valid provider Tool-result framing and deterministic replay. The notice must distinguish possible partial effects from confirmed completion and guide reobservation.

R4. Separate historical effect uncertainty from current resource use. Confirmed local process/descendant cleanup may release its local resource hold; a live or unconfirmed writer and unknown external mutation retain the relevant fence. No blind retransmission with a new identity, command-name safety heuristic, fabricated settlement or global recovery ledger.

R5. Preserve current scope, authority, claim fences, original Run identity and accumulated/unknown usage. Reevaluate recovery decisions when policy or evidence changes. Existing explicit stop/pause state dominates automatic continuation; #380 supplies its new Project/Goal/Task controls separately.

R6. Existing-session observation, completed-receipt collection and recovery scheduling continue at full admission capacity and after transient owner lookup failures. No new polling daemon, runner, scheduler or step cap.

### Scope Boundaries

Current Flow/Studio/Bridge recovery, relevant Role guidance, current schemas and focused fixtures are in scope. #380 user controls and cancellation delivery, #327 target reservation redesign, #394 Task Run model changes, #11/#291 general incident policy and #382 usage UI are separate work. Do not rewrite completed #343–#355 history, reset operational state, migrate old development rows, add dual formats, roll back workspace files or require worker-process separation.

### Acceptance Examples

AE1. A completed file Tool followed by an interrupted process in the same response survives reopening: the file Tool is not executed twice, an interruption notice is consumed once and a subsequent allowed observation starts.

AE2. A stopped local process with confirmed descendant cleanup leaves partial files intact and releases only the proven local conflict. A live writer or unknown remote publish remains protected while an independent Task proceeds.

AE3. An abandoned model-only attempt retains unknown usage and conservative charging. After an allowed policy decision, a fresh invocation actually starts; strict budget denial remains a denial.

AE4. Full capacity or a transient briefing/recovery lookup failure does not require a manual refresh to collect receipts or retry observation. Existing user pause/stop is not cleared by that retry.

---

## Planning Contract

### Key Technical Decisions

KTD1. Keep the existing replay engine and owner boundaries. `resumeLoop` already reacquires the loop with current claim/cursor fencing and `replayLoopContext` starts from immutable original context. Recover by consuming committed records; do not introduce a second checkpoint snapshot or copy Flow's potentially older checkpoint into Studio.

KTD2. Add `studio_tool_consumptions`, a Studio-owned current-schema relation keyed by original Run/response/call with exact rendered consumption bytes plus the validated original receipt bytes and digest, and link it to existing processing evidence. The receipt snapshot is immutable processing provenance: current process/file receipts can be upgraded in place, while `studio_run_evidence` retains no payload. Read consumption before a later upgraded receipt for context rendering, private-source resolution and progress/token observation. Context publication keeps unknown effect evidence visible without parking solely because a committed interruption disposition exists. Preserve separate physical-receipt and consumption references. Initialize idempotently before storage validation, with no row migration or fabricated physical receipt.

KTD3. Separate operation effect settlement from local resource-release evidence under Flow with a narrow `flow_execution_operation_releases` current-schema relation keyed by original Project/Run/operation. Record the exact original claim, local resource key and trusted Studio receipt digest through a Flow command after verifying process cleanup evidence. Preserve historical `active/unknown/settled` meaning and original claim. Every local resource projection and immediate availability guard uses this release record, while original operation identity remains single-dispatch forever. Same-Run takeover may recover context while a conflicting mutation remains fenced. Integration intents remain owner-reconciled; safe observation/takeover never grants permission to republish. Initialize the independent relation idempotently without modifying existing rows.

KTD4. Classify local release by actual isolation/effect profile and evidence, not Tool status or command names. Require confirmed process exit and descendant cleanup, or an exact file-operation receipt proving its synchronous writer finished, while retaining unknown partial effects. The trusted-local profile permits network/same-user effects and has no remote-resource list, so an unresolved operation continues to protect fresh process execution in that admitted scope after local release. Safe file reads/writes and independently scoped work can continue; publication keeps its target reservation. Bridge passes evidence through Flow commands, never direct cross-owner SQL.

KTD5. Reevaluate model-only wait decisions and auxiliary observations in their existing owners. `retryCheckpointModelCalls` must not permanently exclude a call just because a prior recovery decision waited. Store/reuse decisions according to the current assessment/policy/evidence identity without changing prior usage or admitting duplicate retries. Bridge runs reconciliation before fresh-capacity gating and schedules a bounded-delay next observation after retriable errors using the existing session loop. Essential-source/storage failures remain explicit rather than being swallowed as stale briefing.

### High-Level Technical Design

```mermaid
flowchart TB
    A[Existing Bridge session wake] --> B[Collect owner receipts and reobserve recovery]
    B --> C[Flow same-Run takeover with fresh claim]
    C --> D[Studio restore original context and committed results]
    D --> E[Consume interruption disposition once]
    E --> F[Next model request]
    F --> G[Current authority and resource check]
    G --> H[Allowed read or nonconflicting effect]
    G --> I[Conflicting resource remains protected]
```

```mermaid
flowchart TB
    A[Original operation evidence] --> B{Effect conclusively settled?}
    B -->|yes| C[Preserve settlement and release eligible hold]
    B -->|no| D{Exact local writer cleanup confirmed?}
    D -->|no| E[Keep local conflict protected]
    D -->|yes| F{Remote mutation possible or unresolved?}
    F -->|yes| G[Release only proven local hold; retain external protection]
    F -->|no| H[Release local hold; preserve historical unknown]
```

### Assumptions and Implementation Boundaries

Main is rechecked immediately before editing/integration; this plan's source trace is not a test PASS. Existing issue #380 controls are not yet implemented, so current pause/stop regressions are verified here and the new UI/control joint acceptance remains #380's responsibility. Exact helper placement remains subject to the structural gate. The new relations extend the current owner journals, not a competing recovery architecture. The first formal session fixture exposed a stale `Development.Policy` reference in `internal/bridge/session_gate_cancel_windows_test.go`; its prerequisite correction compares `Development.Executors` and preserves the exact `Node.Policy` assertion (commit `a27ff97`). No product behavior change follows from that fixture error.

---

## Implementation Units

### U1. Replay interrupted Tool outcomes without falsifying effects

**Goal:** R1–R3 and AE1: committed results and interruption consumption survive every replay boundary.

**Dependencies:** None.

**Files:** `internal/studio/tool_processing_turn.go`, `internal/studio/tool_processing.go`, `internal/studio/invocation_turn.go`, `internal/studio/invocation_replay.go`, `internal/studio/loop_resume.go`, `internal/studio/store.go`, a new focused consumption schema/source file; consumers `internal/studio/codex_private_resolve.go`, `internal/studio/encoded_context.go`, `internal/studio/token_observation.go`, `internal/studio/run_detail.go`; `internal/studio/tool_processing_windows_test.go`, `internal/studio/tool_processing_investigation_windows_test.go`, `internal/studio/replay_boundary_windows_test.go`, and a focused new recovery test file if needed.

**Approach:** Apply KTD1/KTD2. Read original receipts before current execution permission checks. Persist interruption disposition and exact context payload before context advance; look up that disposition first during replay, including after a late receipt update. Reuse stable original call/result identities. Pending sibling calls still pass current authority/resource guards; blocked mutation does not require replaying already-completed siblings.

**Test scenarios:**

1. Covers AE1. Mixed completed/unknown Tool response is consumed, reopened and replayed with one completion and one stable interruption result; next observation is actually issued.
2. Interrupt before first progress, after receipt commit but before progress, and during checkpoint transaction; preserve valid originals and reject genuinely damaged required sources.
3. Lose the disposition/context acknowledgment and replay the same response; do not accumulate duplicate notices. Upgrade the physical receipt later, reopen, validate the retained original receipt bytes against its digest and verify the consumed context remains deterministic.
4. Revoke current mutation authority after an old completed receipt; old result remains readable while the new mutation is denied.

**Verification:** Focused Studio recovery cases demonstrate next-context progress, original receipt preservation and stale cursor rejection.

### U2. Release proven local conflicts while protecting unknown external effects

**Goal:** R4/R5 and AE2: uncertainty no longer excludes an entire Run from observation.

**Dependencies:** U1.

**Files:** `internal/flow/run_resume.go`, `internal/flow/execution_operation.go`, `internal/flow/execution_operation_recovery.go`, `internal/flow/execution_resources.go`, relevant operation consumers; `internal/bridge/development_effect.go`, `internal/bridge/development_effect_recovery.go`, relevant process evidence adapters; `internal/flow/run_resume_test.go`, `internal/flow/execution_operation_recovery_test.go`, `internal/flow/execution_operation_takeover_stop_test.go`, `internal/bridge/development_effect_recovery_test.go`, `internal/bridge/session_recovery_windows_test.go`.

**Approach:** Apply KTD3/KTD4. Introduce the narrow Flow record/command for exact local resource release if existing owner evidence lacks it. Replace blanket operation/intent takeover exclusions with execution-risk decisions, and change every operation/resource projection that currently equates nonsettled with active local writer. Reconciliation authenticates original operation evidence across restart without granting the old executor a new mutation capability. Preserve integration publication identity and the separate external reservation path.

**Test scenarios:**

1. Covers AE2. Interrupted local-only command with confirmed exit/descendant cleanup permits same-Run observation and subsequent allowed local work; original effect stays unknown and partial files remain.
2. Live or unconfirmed writer blocks the affected mutation, while an independent Task/resource proceeds.
3. Unknown publish and remote-capable process do not gain repeat-dispatch permission from process cleanup. Safe reads still work.
4. Restart/claim rotation permits trusted reconciliation of the original operation but rejects old-claim mutation, mismatched evidence and duplicate dispatch under a new operation identity for that original effect.
5. Existing integration intent is recovered through its owner receipt path; finished publication is not repeated and a genuinely unresolved target remains fenced.

**Verification:** Focused Flow resource/takeover and Bridge process/Git fixtures prove both progress and retained fences.

### U3. Reevaluate model-only recovery and maintain session progress

**Goal:** R1/R5/R6 and AE3/AE4: policy changes and transient observation failures have a working continuation path.

**Dependencies:** Final integration requires U1/U2; model retry and session-observation changes may be implemented independently without editing the same files or changing U1/U2's contracts.

**Files:** `internal/studio/call_retry.go`, `internal/studio/loop_budget_checkpoint.go`, `internal/studio/execution_briefing.go`, `internal/bridge/session_dispatch.go`, `internal/bridge/session_loop.go`; `internal/studio/call_retry_windows_test.go`, `internal/studio/call_retry_late_response_windows_test.go`, `internal/bridge/model_retry_fixture_windows_test.go`, `internal/bridge/session_loop_test.go`, `internal/bridge/session_retry_windows_test.go`, `internal/bridge/session_recovery_windows_test.go`.

**Approach:** Apply KTD5. Keep existing adapter capability and conservative retry charging, reevaluate an earlier wait against current policy/evidence, and allow only one admitted retry for the decision. Keep auxiliary briefing failure distinct from missing essential context and storage failure. Reconcile owner evidence independently of fresh capacity and use existing timer/wake mechanics for retryable observations. Do not clear Project pause or Task stop, and do not wait for #380 controls to land.

**Test scenarios:**

1. Covers AE3. Earlier policy-denied model-only recovery becomes eligible after a current policy/evidence change and actually starts a new invocation once.
2. Strict budget with unknown usage remains blocked; late usage/response updates the original invocation without changing current cursor or double charging.
3. Covers AE4. Session is full when receipt/recovery evidence arrives; reconciliation proceeds and an eligible waiting Run resumes without unrelated work finishing.
4. Transient owner observation failure retries in the same session; readable prior briefing is marked stale. Essential-source corruption or persistent write failure retains a precise failure rather than a fake success.
5. Paused/stopped work stays held through restart, wake and budget changes; existing explicit resume path rejects stale cancellation/results.

**Verification:** Focused Studio retry and production-session local HTTP/process/Git fixtures observe an actual next invocation or action, not only a changed status.

### U4. Align current contracts and verify the integrated recovery path

**Goal:** R1–R6 have matching current documentation and exact-candidate evidence.

**Dependencies:** U1–U3.

**Files:** `docs/execution-recovery-contract.md`, `docs/execution-resume.md`, `docs/studio-agent-loop.md`, necessary relevant portions of `docs/agent-run-budget.md`, Tool/Role contracts; focused fixture extensions in `internal/bridge/session_recovery_windows_test.go` or a new adjacent file.

**Approach:** Replace obsolete blanket wait rules in their owning docs with the adopted semantics. Use the existing production session/local HTTP/process/Git fixture to force interruption/reopen and verify the combined path. Record implementation/review/validation on the PR and current status on issue #400, linking #380's remaining integration boundary without marking its controls implemented.

**Test scenarios:**

1. Run one minimal admitted session through interruption, restart, preserved workspace/results and a genuinely advancing next action.
2. Keep a conflicting external effect unresolved and observe an independent action succeed while that effect remains protected.

**Verification:** Focused diff checks, fresh structural gate, independent Reviewer of exact final candidate and non-force main ref confirmation.

---

## Verification Contract

Start with the existing formal product session's smallest local fixture. Use owner-local test selections named in U1–U4 and broaden only for new changes, failures or unresolved concerns. Do not run `go test ./...`, a package-wide suite unrelated to the diff, external paid provider calls or a substitute runner/temporary Role contract. Local wire evidence proves the local adapter scenario, not a remote provider's cancellation support.

Build a fresh `cmd/structurecheck` binary into the task's `.theora/scratch` directory and run it against the repository root only after a successful build. Preserve its canonical JSON stdout and diagnostic stderr. Apply the repository's line/complexity/nesting limits; separate responsibilities rather than mechanically splitting files.

Independent review must examine the adopted contract and exact candidate, including remote-mutation protection and evidence preservation. Repeat only materially affected checks after fixes. All locally created binaries, DBs and receipts remain under `.theora/`; no operational data reset or deletion is part of validation.

---

## Definition of Done

U1–U4 behavior and focused verification pass, with no fabricated effect completion, usage reset, duplicate mutation or second recovery engine. The first-progress and post-receipt crash boundaries, policy reevaluation, scoped fences, full-capacity recovery and existing stop precedence have current evidence. Required #380 UI/control joint acceptance is explicitly left with #380 rather than claimed here.

Remove abandoned implementation paths, pass fresh structural gate and independent exact-tree review, merge without force, confirm the target ref, and close #400 with links to the PR and retained focused evidence. Do not duplicate progress summaries into other status documents.
