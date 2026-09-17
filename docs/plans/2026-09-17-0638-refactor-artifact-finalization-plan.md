---
title: Model Submission and Artifact Finalization - Plan
type: refactor
date: 2026-09-17
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Model Submission and Artifact Finalization - Plan

## Goal Capsule

- **Objective:** Make a completed Implementer or Fixer model submission survive commit, capture, and final implementation Artifact-acceptance failures without repeating model work.
- **Means:** Insert one Flow-scheduled deterministic finalization stage between coding submissions and integration preparation, using Studio's existing workspace, Git executor, receipts, and capture authority.
- **Authority:** GitHub issue #350 and `docs/execution-recovery-contract.md` define the behavior; Flow remains the lifecycle writer and Studio remains the workspace/Git/provenance owner.
- **Stop conditions:** Do not proceed past finalization when the source AgentRun, durable submission, workspace contents, generation, lease, Tool effects, or commit intent cannot be proven current and settled.

---

## Product Contract

### Problem Frame

`internal/bridge/development_model.go` currently executes the model, commits the checkout, captures an immutable implementation, and builds the Flow result in one executor call. A commit or capture interruption therefore leaves the model Node unfinished even though Studio already has a valid terminal submission and completed model/Tool accounting. The Role contracts also require a future owner-issued implementation reference from the model, creating a supply cycle.

### Requirements

**Workflow and ownership**

- R1. Implement and Fix Nodes accept a durable model submission, while a separate deterministic finalization Node produces the implementation Artifact before Prepare, Gate, Review, or Publish can run.
- R2. Flow creates and schedules finalization through the ordinary development graph; no recovery runner, background scheduler, lifecycle manager, compatibility branch, or second writer is added.
- R3. Implementer and Fixer outputs report work, verification, limitations, and finding dispositions without inventing an ImplementationReference or capture Tool.

**Workspace and provenance**

- R4. Studio seals the exact source NodeRun, AgentRun, terminal submission digest, allocation receipt, source head, workspace content generation, and settled Tool/process evidence before Flow accepts the model submission.
- R5. When Flow accepts the model submission it atomically records a protected handoff to the exact finalization Node. The exact finalizer later atomically consumes that handoff and installs its normal Run resource lease during claim, with no unlock/relock window between the two transactions.
- R6. Final capture provenance distinguishes the source author NodeRun/AgentRun from the finalization NodeRun and keeps the original task, workspace owner, inputs, receipts, and cumulative accounting lineage.

**Recovery and safety**

- R7. Finalization reconciles a create-only commit intent, returns an existing verified receipt after lost responses, runs only the proven remaining commit/capture work, and never blindly creates a second commit.
- R8. Finalization rejects live or unknown child effects, foreign allocation evidence, changed dirty or untracked content, stale generation, stale lease, and mismatched source identity while preserving the handoff and concrete next action.
- R9. Operational finalization retry does not create another model invocation, semantic Fix/Review round, usage reset, or duplicate implementation Artifact; only actual new process work contributes new operational time or cost.
- R10. Downstream integration stages remain unavailable until Flow accepts the final implementation Artifact, after which existing exact-candidate Gate, independent Review, and non-force publish conditions remain unchanged.

**Projection**

- R11. The task UI labels model work separately from artifact finalization and exposes a finalization failure's stage, preserved evidence, and remaining action through existing run/detail projections.

### Scope Boundaries

- In scope: current development graph contracts, Flow resource handoff, Studio submission sealing and commit reconciliation, Bridge deterministic execution, Role contracts, current docs, fixtures, focused API/UI consumption, and replacement of the inline commit/capture chain.
- Deferred to follow-up work: general Maestro recovery (#351), prerequisite/conflict conversion (#352/#353), and general workspace/Gate/Git owner actions (#354).
- Out of scope: production database mutation, live provider calls, external repository publication during validation, broad UI redesign, a generic workflow DSL, and automatic repair of unsupported historical development data.

---

## Planning Contract

### Key Technical Decisions

- KTD1. Add one deterministic `finalize_implementation` development stage after both Implement and Fix. Model stages emit a submission Artifact; finalization alone emits the implementation Artifact. This keeps the existing scheduler and stage-local workflow definition as the single route for R1-R3 and R10.
- KTD2. Seal allocation identity, source head, and a Git-native prospective tree produced through an isolated index after explicitly rejecting ignored and unsupported entries. Recompute the complete source-head-inclusive seal immediately before commit. After commit, require the sealed source head as parent and the committed tree to equal the sealed prospective tree before capture. This implements R4 and R8 without equating raw filesystem hashing with Git content semantics.
- KTD3. Persist a Flow-owned handoff record in the same transaction that accepts the model submission. Resource selection may exempt only its exact destination finalizer, and finalizer claim consumes the handoff while installing the new Run's normal resource lease in the same transaction. Until Artifact acceptance, an active/resumable finalizer keeps that lease; any non-accepted terminal exit atomically returns the exact protection to the handoff before releasing the slot. This implements R5 without a second resource owner.
- KTD4. Keep commit intent identity tied to the source NodeRun. On reopen, reconcile exact intent/receipt and only infer a completed commit when parent, message, clean checkout, and sealed content all match; ambiguous evidence remains protected. This implements R7-R9.
- KTD5. Extend the current `ImplementationProvenance` contract to carry source NodeRun/AgentRun and finalization NodeRun separately. Update source, fixtures, and docs together; do not retain the old provenance shape or dual decoding. This implements R6 under the repository's single-current-contract rule.
- KTD6. Studio owns one create-only finalization operation record linking source AgentRun and finalization NodeRun. It records evidence-backed Git/capture wall time once, preserves unknown measurements as unknown, adds no provider usage or unsupported monetary cost, and returns stored measurements unchanged on replay. This implements R9 without inventing a second accounting lifecycle.

### High-Level Technical Design

```mermaid
flowchart TB
  M[Implement or Fix model Node] -->|submission + workspace seal| H[Flow atomic workspace handoff]
  H --> F[Deterministic finalization Node]
  F -->|reconcile commit intent| C[Studio commit executor]
  C -->|idempotent capture| A[Implementation Artifact]
  A --> P[Prepare then Gate then independent Review then Publish]
```

```mermaid
stateDiagram-v2
  [*] --> ModelRunning
  ModelRunning --> SubmissionAccepted: terminal submission and settled effects
  SubmissionAccepted --> Finalizing: exact finalizer claims handoff
  Finalizing --> Finalizing: retry remaining commit/capture work
  Finalizing --> Protected: stale or unknown evidence
  Protected --> Finalizing: owner evidence becomes conclusive
  Finalizing --> ArtifactAccepted: Flow accepts implementation
  ArtifactAccepted --> [*]
```

### Sequencing

U1 defines the graph and atomic protection transfer before U2 exposes the Studio seal it stores. U3 connects the production executor and removes inline capture. U4 updates UI/docs and the complete product-wire fixtures after the new path is executable. U5 performs final exact-tree verification and review.

---

## Implementation Units

### U1. Flow finalization contract and atomic resource handoff

- **Goal:** Represent submission and finalization as separate normal development Nodes and preserve the workspace reservation across them.
- **Files:** `internal/flow/development.go`, `internal/flow/development_workflow.go`, `internal/flow/development_graph.go`, `internal/flow/development_expansion.go`, `internal/flow/execution_resource_schema.sql`, `internal/flow/execution_resources.go`, `internal/flow/claim_store.go`, focused `internal/flow/*development*test.go` and resource tests.
- **Approach:** Apply KTD1 and KTD3. The model stages output a submission; finalization consumes it and outputs the implementation. Persist and consume one exact handoff under the existing Flow transaction and admission locks.
- **Test scenarios:** Initial Implement routes through finalization before Prepare; a correction Fix routes through finalization without increasing the semantic round; crash/reopen before and after model settlement preserves one handoff; duplicate settlement and finalizer claim do not duplicate NodeRuns or resources; unrelated workspace work remains schedulable; a foreign destination or mismatched scope cannot consume the handoff; persistence failure rolls back result, Artifact, and handoff together.
- **Verification:** `go test ./internal/flow -count=1 -timeout 300s` plus focused handoff tests.

### U2. Studio submission seal and resumable commit/capture evidence

- **Goal:** Produce and validate exact source submission/workspace evidence and reconcile commit progress safely.
- **Files:** `internal/studio/loop_protocol.go`, `internal/studio/implementation.go`, `internal/studio/implementation_commit.go`, `internal/studio/implementation_git.go`, `internal/studio/fix_implementation.go`, `internal/studio/implementation_continuation.go`, new focused Studio tests beside these files.
- **Approach:** Apply KTD2, KTD4, KTD5, and KTD6. Reuse durable loop output, Tool receipts, worktree receipt validation, Git command helpers, retained implementation refs, and correction lineage; add no alternative executor. Validate the source-head-inclusive seal before commit, then validate the authorized head transition and exact sealed Git tree before capture.
- **Test scenarios:** Seal succeeds for terminal Implementer/Fixer output with settled file/process calls; live/unknown Tool effect and nonterminal output are rejected; dirty, untracked, ignored, deleted, renamed, symlink, clean-filter, executable-mode, and hidden-index cases preserve or reject the exact Git semantics required by the contract; receipt loss before commit, after commit, after commit receipt, and after capture converges to one commit/reference; partial index is reconciled without losing source bytes; foreign receipt, stale generation, wrong AgentRun, stale lease, and changed owner are rejected; implementation provenance records both source and finalizer identities; fresh finalizer Git/capture work records evidence-backed elapsed time once while receipt replay records no additional time or provider usage and unknown time/cost stays unknown.
- **Verification:** focused `go test ./internal/studio -run 'Test(Implementation|Finalization|Fix)' -count=1 -timeout 300s` and `go vet ./internal/studio`.

### U3. Bridge production wiring and inline-path removal

- **Goal:** Execute finalization as the existing deterministic development executor and remove commit/capture from model execution.
- **Files:** `internal/bridge/development_model.go`, `internal/bridge/development_dispatch.go`, `internal/bridge/development_deterministic.go`, `internal/bridge/development_effect.go`, `internal/bridge/goal_authoring_template.go`, `internal/bridge/session_candidate.go`, `internal/bridge/session_dispatch.go`, Bridge development fixtures and crash/reopen tests.
- **Approach:** Model execution normalizes and seals the submission only. Finalization resolves the retained source manifest/workspace, revalidates Flow authority and Studio generation, reconciles commit/capture, and submits the typed implementation result. Remove the old `captureDevelopmentModel` chain rather than leaving a fallback.
- **Test scenarios:** Formal Implement and original-author Fix use the finalizer; independent Fix lineage remains isolated; finalization retries never increment model dispatch count or provider usage; genuine new Git/capture work contributes one source-linked elapsed-time record while receipt replay contributes none; downstream claims do not appear before finalizer settlement; lost final implementation Artifact acceptance replays the original finalization receipt; retryable commit/capture failure and persistence failure after finalizer claim preserve protection and reject competing writers; stale executor and source/finalizer identity mismatches fail closed; the minimum production wire fixture reaches Prepare through the new path.
- **Verification:** focused Bridge tests with `theora_fixture`, production-wire development tests, and `go vet ./internal/bridge`.

### U4. Role, documentation, and UI contract update

- **Goal:** Remove the future-reference cycle and make finalization state visible without duplicating lifecycle state.
- **Files:** `roles/implementer/agent.md`, `roles/fixer/agent.md`, `docs/execution-recovery-contract.md`, `docs/bridge-development-execution.md`, `docs/development-session.md`, `web/task-graph-model.js`, affected UI component tests and wire fixtures.
- **Approach:** Apply R3 and R11. Require summaries and dispositions but no model-issued canonical reference. Label the new stage and reuse existing run detail/interruption projections for preserved evidence and next action.
- **Test scenarios:** Valid implementation/revised submissions without reference are accepted; invented reference/unsupported fields are rejected under the current strict schema; UI distinguishes model completion from artifact finalization at desktop and narrow widths; finalization failure shows its stage and next action; XSS-safe rendering remains intact.
- **Verification:** `npm run check` in `web`, focused component/browser checks, and affected Role/submission tests.

### U5. Final validation, self-review, and independent review

- **Goal:** Prove the issue's crash, duplication, ownership, accounting, and downstream fences on the final tree.
- **Files:** No new feature surface; only defects found by review may change U1-U4 files and tests.
- **Approach:** Run focused owner suites first, the formal minimum product path, fresh structurecheck on the whole checkout, then self-review and independent `ce-code-review` on the exact candidate.
- **Test scenarios:** Every #350 completion criterion maps to an executed regression; source/Role/docs/fixture/API/UI agree; removed inline commit/capture and model reference requirements have no remaining production callers; no next issue scope was introduced.
- **Verification:** Commands in the Verification Contract, exact head/tree identity, and an independent review receipt with every actionable finding resolved or durably recorded.

---

## Verification Contract

| Gate | Applies to | Done signal |
| --- | --- | --- |
| Focused Flow | U1 | Development workflow, atomic handoff, crash/reopen, duplicate, and stale-scope tests pass. |
| Focused Studio | U2 | Seal, content generation, commit reconciliation, capture idempotency, and provenance tests pass. |
| Formal product wire | U3 | A production development session reaches Prepare only after one finalization, with model dispatch/usage unchanged across finalization retry. |
| Role and UI | U4 | Submission parser and web checks pass; finalization labels and failure projection are visible at desktop and narrow viewport. |
| Static checks | U1-U4 | `go vet` for changed packages and `git diff --check` pass. |
| Structural gate | U5 | A newly built `.theora/scratch/.../structurecheck.exe -root .` exits 0 on the final whole checkout; canonical stdout JSON, stderr, binary identity, commit, and tree are preserved. |
| Review | U5 | Self-review covers every issue criterion and an independent `ce-code-review` reports no unresolved blocking finding on the exact reviewed tree. |
| Integration | U5 | CI is decided, the Draft PR is made ready only after all gates pass, merge is non-force, `main` contains the reviewed tree, and issue #350 is closed. |

---

## Definition of Done

- Implement and Fix both produce a durable submission followed by exactly one ordinary deterministic finalization path.
- Commit/capture/Flow-acceptance interruptions resume without repeating the completed model/Tool work, usage, semantic round, commit, or implementation Artifact.
- Workspace protection has no scheduler-visible gap and stale or foreign content/authority is rejected with preserved evidence.
- Final implementation provenance distinguishes author execution from finalization execution and existing Review/Fix lineage remains correct.
- Role contracts no longer demand a future ImplementationReference, and the old inline commit/capture production path is deleted.
- Downstream integration remains fenced until artifact acceptance, while UI/docs/fixtures describe the current contract.
- Focused regressions, the formal minimum product path, web checks, vet, diff check, fresh whole-tree structure gate, self-review, independent review, and required CI all pass on the final tree.
- One PR for #350 is merged non-force, the target ref is confirmed, and #350 is closed without starting #351.
