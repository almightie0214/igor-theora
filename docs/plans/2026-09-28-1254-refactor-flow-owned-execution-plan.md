---
title: Flow-Owned Agent Execution - Plan
type: refactor
date: 2026-09-28
deepened: 2026-09-28
artifact_contract: ce-unified-plan/v1
artifact_readiness: implementation-ready
product_contract_source: github-issue
execution: code
---

# Flow-Owned Agent Execution - Plan

## Goal Capsule

- **Objective:** A user-started task proceeds from ready work through implementation, verification, review, publication, and dependent follow-up work without manual recovery from internal orchestration deadlocks.
- **Means:** Flow owns ready selection, Agent assignment, execution progression, and business acceptance; Crew remains the profile registry and Studio remains the execution/effect owner (KTD1-KTD5).
- **Authority:** [Issue #425](https://github.com/almightie0214/igor-theora/issues/425) and this plan override superseded Crew-selection and numeric-capacity text at source `aaa33085b7f32d4900927af5e2f75e15cbbc83e7`; `AGENTS.md` and `docs/code-structure-policy.md` continue to govern ownership and structure.
- **Execution profile:** Apply Ponytail lite, reuse the current Flow/Crew/Studio stores, run only diff-scoped tests plus the structural gate, and avoid external-model or live-account acceptance during implementation.
- **Stop conditions:** Stop before shipping if exact external effects cannot be preserved, Flow and Studio would gain duplicate writers, a settled decision proves infeasible, or the structural gate reports a hard violation.
- **Finisher:** The implementing Codex run carries the work through focused verification, independent review, non-force merge, and Issue #425 close-out.

---

## Product Contract

### Summary

Replace the Bridge-centered execution loop with a Flow-owned progression path that chooses a registered Crew Agent, asks Studio to execute the exact assignment, records termination independently from business acceptance, and immediately continues eligible work. Remove numeric work-count limits without weakening concrete resource, effect, authority, budget, provider, or publication safety.

### Problem Frame

The current path commits execution intent in Flow but leaves Bridge responsible for ready scanning, Crew selection, Studio admission, result conversion, and Flow settlement. Numeric capacity is embedded in runtime, Project policy, dispatch waves, session buffers, provider-call reservation, API configuration, and UI. PR #424 showed the coupled failure: Studio retained terminal no-send evidence, but a Flow call hold prevented the same transaction from recording NodeRun termination, so recovery and dependent work remained blocked.

### Key Decisions

- **Flow chooses and assigns registered Agents.** (session-settled: user-directed — chosen over Crew per-run employee resolution: Flow already owns work readiness and immutable assignment.) Governs R1-R4.
- **Numeric work-count limits are removed.** (session-settled: user-directed — chosen over global, Project, dispatch-batch, Agent-busy, and Studio-wide caps: independent ready work must not wait on an arbitrary total.) Governs R5-R8.
- **Only concrete blockers remain.** (session-settled: user-directed — chosen over hidden worker pools or renamed capacity waits: safety must identify the conflicting dependency, resource, effect, authority, budget, provider, OS, or publication target.) Governs R7-R8, R13-R14.
- **The current internal contract replaces the old one.** (session-settled: user-directed — chosen over compatibility branches and data migration: Igor Theora has not reached an external compatibility contract.) Governs R15-R16.

### Requirements

**Ownership and assignment**

- R1. A committed Start intent wakes a Flow-owned runner after commit and remains runnable across HTTP loss and process restart.
- R2. Flow selects from the current Crew registry using the work requirement, explicit or existing assignment, original-author continuity, Role/output/Skill/tool facts, and reviewer independence.
- R3. Flow records the selected Agent, Crew revision/digest, profile identity, and NodeRun claim atomically after revalidating the work and authority premises.
- R4. Studio executes the exact Flow assignment and may not reselect the Agent, rewrite Flow lifecycle state, or widen the Crew tool ceiling.

**Unbounded independent progress**

- R5. Every dependency-ready, nonconflicting work item is eventually admitted without a global, Project, dispatch, Agent, worker-pool, or Studio task-count ceiling.
- R6. A blocked candidate does not prevent later independent candidates from progressing, and an accepted predecessor wakes its dependent work without waiting for unrelated siblings.
- R7. Same-profile concurrent Runs keep distinct NodeRun, AgentRun, Lane, context, workspace, cancellation, result, and budget identities.
- R8. Dependency, duplicate Run, mutable workspace/ref, unsettled effect, cancellation, authority, budget, actual provider/account, OS, and publication conflicts remain scoped blockers.

**Termination, effects, and recovery**

- R9. Studio owns new provider-call intent, response, usage, retry, and effect classification without a Flow reservation round-trip.
- R10. Flow idempotently records exact Studio execution termination before separately validating and accepting business output and graph changes.
- R11. Only accepted success and artifacts advance dependency edges; observed termination ends execution occupancy and opens recovery without implying success.
- R12. Restart and late-result handling reconsume stored evidence without resending model, Tool, process, or Git effects or attaching old evidence to a replacement Run.

**Supervision, judgment, and contract transition**

- R13. Token supervision keeps Studio's settled usage and frozen assessment evidence plus Flow's append-only allocation CAS; it never becomes a work-count cap.
- R14. Publication keeps the existing physical target reservation from Prepare through confirmed Publish or evidence-backed release while independent implementation continues.
- R15. Agent-selection and Studio direction-check hooks use deterministic code when judgment is unnecessary or unavailable, and their outputs never create authority.
- R16. Source, schema initialization, configuration, fixtures, tests, UI, CLI, and documents move to one current contract with no legacy read/write path, migration, `0=unlimited`, or large-number fallback.

### Key Flows

- F1. **Start to execution**
  - **Trigger:** An authenticated user commits Start for a Project, Goal, or Task.
  - **Actors:** User, Bridge API, Flow runner, Crew registry, Studio.
  - **Steps:** Flow stores intent, reads ready work, selects and records an Agent with the claim, Studio executes the exact assignment, Flow observes termination, then accepts or routes recovery.
  - **Outcome:** Eligible work progresses without Bridge per-Run orchestration.
  - **Covered by:** R1-R4, R9-R11.
- F2. **Independent and dependent work**
  - **Trigger:** A and C are ready while B depends on A.
  - **Actors:** Flow runner, Studio Runs.
  - **Steps:** A and C start independently; A's observed termination alone does not release B; accepted A immediately makes B eligible while C may still run.
  - **Outcome:** Dependencies govern sequencing without count-based admission.
  - **Covered by:** R5-R8, R11.
- F3. **Conflict and restart recovery**
  - **Trigger:** Studio encounters a preparation conflict or restarts after storing terminal evidence.
  - **Actors:** Studio effect owner, Flow lifecycle owner.
  - **Steps:** Studio classifies `not_dispatched`, terminal, or `effect_unknown` from durable adapter evidence; Flow records exact termination; acceptance or reconciliation proceeds idempotently from stored evidence.
  - **Outcome:** No-send conflicts release local occupancy, unknown effects remain narrowly protected, and no effect is repeated.
  - **Covered by:** R9-R12.

### Acceptance Examples

- AE1. **Covers F1 / R1-R4.** Given Start commits and the HTTP request is cancelled before its response, when the process continues or restarts, then Flow selects an eligible Agent and Studio receives the exact recorded assignment without another Start.
- AE2. **Covers F2 / R5-R8.** Given A and C are ready, B depends on A, and the former configured capacity is lower than the ready count, when Flow runs, then A and C are admitted and B waits only for accepted A.
- AE3. **Covers R7.** Given two independent Tasks select the same Agent profile, when both execute, then every mutable execution identity is distinct while immutable Crew profile material may be shared.
- AE4. **Covers F3 / R9-R12.** Given invocation 22 is evidence-backed abandoned and invocation 23 conflicts before any external intent, when Flow consumes Studio evidence, then termination is recorded, no external hold remains, and the same operation is not sent.
- AE5. **Covers F3 / R9-R12.** Given an intent may have been sent without trusted termination, when Studio stops, then only that operation's resource remains unknown and unrelated work continues.
- AE6. **Covers R12.** Given Studio stored a terminal result and Flow lost the acceptance receipt, when the process restarts, then the same result is re-observed and re-accepted without another model, Tool, process, or Git effect.
- AE7. **Covers R13.** Given concurrent Runs exceed a shared allocation, when token supervision evaluates the frozen usage, then Flow grants at most one CAS-consistent increment and stale advice cannot control a newer allocation.
- AE8. **Covers R14.** Given two Tasks target the same repository ref, when both finish implementation, then Prepare through confirmed Publish remains serialized while different refs and implementation worktrees progress independently.

### Scope Boundaries

**In scope**

- Flow-owned runner, ready scan, Crew profile selection, immutable assignment, Studio execution request, terminal observation, acceptance, and immediate wake progression.
- Removal of work-count and synthetic provider-call capacity from Flow, Bridge, Studio selection, CLI, API, UI, schemas, fixtures, tests, and documents.
- Preservation of actual provider/account observations, OS failures, token accounting, exact resource conflicts, unknown effects, cancellation, authority, and publication serialization.
- Minimal optional judgment seams for Agent choice and direction feedback using existing invocation infrastructure.

**Deferred to Follow-Up Work**

- Live Jev adapter credentials, measured judgment quality/cost, and richer per-Agent suitability metadata beyond current Role/Skill/contract/tool facts.
- A production observability dashboard; existing projections and logs must remain accurate, but new presentation is not part of this change.

**Outside this product's identity**

- A new scheduler, recovery manager, message broker, duplicated profile store, permission issuer, workflow-shaped Agent tool, or Bridge-owned compatibility executor.
- Workers approving their own gates, publication, authority, assignment, budget, credentials, or unknown-effect reconciliation.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Flow owns progression through narrow registry and execution ports.** (session-settled: user-directed — chosen over Bridge per-Run callbacks: Bridge remains API and startup composition while Flow owns ready/assignment/result progression.) The runner wakes after committed Flow changes, scans durable state on startup, and drains exact execution observations before shutdown. Each bounded dispatch page yields to committed observations, Stop/control changes, cancellation, and due retry deadlines before fetching more ready work, so sustained readiness cannot starve settlement or control. Implements R1-R4.
- KTD2. **Agent selection is a two-phase read/select then atomic Flow revalidation.** (session-settled: user-directed — chosen over Crew-issued per-run employees: Crew supplies an immutable registry snapshot while Flow records the assignment with the claim.) Existing assignment and original author win; one candidate or indistinguishable candidates use deterministic order; an optional judge may select only from the frozen eligible set. Crew owns a read-only current-revision/digest projection that Flow can compare inside its assignment-and-claim transaction without opening a nested Crew transaction or writing Crew state. Implements R2-R4, R15.
- KTD3. **Run ownership is not a slot count.** (session-settled: user-directed — chosen over unlimited sentinel values and large dispatch waves: exact Run/epoch/token/lease/quarantine records preserve safety without a numeric admission predicate.) Replace slot-number/count semantics while preserving claim authentication, renewal, takeover, cancellation, and quarantined effects. Implements R5-R8, R16.
- KTD4. **Studio is the single owner for new external-call lifecycle.** Flow call-route reservations and Bridge reservation/settlement adapters stop receiving new writes; Studio classifies `not_dispatched`, terminal, or `effect_unknown` from durable intent/response/adapter evidence. Implements R8-R9, R12-R13.
- KTD5. **Execution termination and business acceptance use separate idempotent Flow receipts.** The observation identity binds Project, NodeRun, epoch, claim token, assigned Agent and pinned Crew revision/digest, Studio AgentRun, admission/manifest digest, result digest, and referenced operation evidence. Identical replay returns the receipt; any changed identity conflicts. Operation evidence moves monotonically from `not_dispatched` or terminal proof, while `effect_unknown` clears only through trusted reconciliation of the same operation. Acceptance alone may change Node success, artifacts, and dependency readiness. Implements R10-R12.
- KTD6. **Judgment is advisory and sparse.** Agent selection invokes judgment only for meaningfully distinguishable eligible profiles; Studio direction feedback attaches to initial approach or material correction boundaries, not every Tool call. Invalid, stale, unavailable, or unknown advice falls back to deterministic code and cannot grant authority. Implements R15.
- KTD7. **Token and publication safety remain independent of work concurrency.** Preserve Flow allocation CAS, Studio usage provenance, supervisor purpose isolation, and the Prepare-to-Publish target reservation. Implements R13-R14.
- KTD8. **The schema and runtime have one current contract.** (session-settled: user-directed — chosen over migration and dual execution paths: old development schemas are preserved for owner-led recovery, while unsettled external evidence is never deleted or fabricated.) Under the exclusive data-directory lock, empty Flow and Studio stores initialize together, exact-current stores open, and partial, mixed, or mismatched stores fail before epoch issuance, wake, claim, or effects. Implements R16.

### High-Level Technical Design

```mermaid
flowchart TB
  U[User] -->|Start / Stop / Query| B[Bridge API]
  B -->|commands and projections| F[Flow owner and runner]
  F -->|registry query| C[Crew profile registry]
  C -->|pinned revision and profiles| F
  F -->|exact assignment and work| S[Studio executor]
  S -->|terminal evidence and result reference| F
  S --> P[Provider, Tool, process, Git effects]
  F -->|accepted artifacts and next-ready wake| F
```

```mermaid
sequenceDiagram
  participant B as Bridge
  participant F as Flow
  participant C as Crew
  participant S as Studio
  B->>F: commit Start
  F-->>F: wake and read ready work
  F->>C: read pinned registry snapshot
  C-->>F: eligible profile facts
  F-->>F: select, revalidate, assign and claim
  F->>S: execute exact NodeRun/Agent assignment
  S-->>F: terminal evidence/result digest
  F-->>F: record termination receipt
  F-->>F: validate business output and effects
  F-->>F: accept or route recovery; wake next work
```

```mermaid
stateDiagram-v2
  [*] --> Claimed
  Claimed --> Executing
  Executing --> ObservedNotDispatched: no external intent proved
  Executing --> ObservedTerminal: trusted terminal evidence
  Executing --> ObservedUnknown: possibly sent, termination unknown
  ObservedNotDispatched --> Accepted
  ObservedTerminal --> Accepted
  ObservedNotDispatched --> Recovery
  ObservedTerminal --> Recovery
  ObservedUnknown --> Reconciliation
  Reconciliation --> Accepted: trusted settlement
  Reconciliation --> Recovery
  Accepted --> [*]
  Recovery --> [*]
```

Readiness is derived from dependencies and exact blockers, not active-count telemetry. Bounded database pages or channels may control memory per transfer. Between pages, the runner consumes committed observations and control changes plus due cancellations and retries, then continues until no currently admissible work remains.

### Sequencing

1. Establish the terminal-observation/acceptance split so later ownership moves cannot repeat effects.
2. Build Studio-native external-call ownership, then cut over every caller and remove the Flow/Bridge reservation path in the same candidate.
3. Move Agent selection and assignment into Flow with Crew as a read-only registry boundary.
4. Remove numeric capacity semantics before installing the uncapped Flow runner.
5. Install one Flow-runner vertical path, then migrate the remaining development/integration choreography and deterministic completion recovery out of Bridge and Maestro.
6. Remove public/configuration capacity projections, add sparse judgment hooks, update authorities, and prove the complete path with focused tests and the structure gate.

### System-Wide Impact

- **Users/operators:** Start becomes durable execution intent rather than a trigger for a Bridge-owned session loop; existing Start/Stop/query authority remains.
- **Developers/reviewers:** Flow, Crew, Studio, and Bridge regain single-writer boundaries; tests must distinguish observed termination from accepted completion.
- **Operations:** Removing count caps may increase simultaneous memory and cost pressure; only existing atomic budget checks and actual provider/OS outcomes may constrain execution.
- **Data lifecycle:** Empty stores initialize the current Flow and Studio schemas together. Existing stores open only when both schemas are exact-current; every other combination fails closed without mutation or dispatch, and old unsettled evidence remains byte-for-byte at its original path and identity.

### Risks and Mitigations

- **Lost or duplicated external effects:** Keep Studio intent/response/usage journals authoritative and require exact observation/result digests before Flow acceptance.
- **Runner thundering herd:** Serialize Flow claim writes with existing admission fences; page reads for memory only and immediately refill rather than introducing worker counts.
- **Stale Crew or judge output:** Revalidate work digest, Crew revision/digest, eligibility, authority, reviewer independence, and resource conflicts in the assignment+claim transaction.
- **Dependency release too early:** Only accepted success updates Node outcome and artifacts; observed termination merely releases execution occupancy or opens recovery.
- **Cutover mutation or evidence loss:** Under the exclusive data-directory lock, allow only empty-both initialization or exact-current open. Reject Flow-old/Studio-current, Flow-current/Studio-old, partial, or mismatched schemas before epoch issuance and leave both stores byte-for-byte unchanged. The old owner must settle what it can; any remaining unknown HTTP, Tool, process, or Git effect blocks cutover and keeps the original database in place.
- **Observation identity drift:** Enforce one immutable observation per exact NodeRun/AgentRun identity. Identical replay returns it; changed digests, cross-Project evidence, stale epochs, and late foreign results conflict without releasing the expected claim.
- **Occupancy and quarantine collapse:** End claim/lease occupancy only from trusted observation, while unresolved external obligations survive by Studio operation identity across termination, lease expiry, cancellation, and restart. Unknown effects block only their exact account, workspace, resource, or ref scope.
- **Partial commit across owners:** Commit Studio terminal evidence first, Flow observation second, and Flow acceptance third. Recovery re-reads canonical Studio evidence at every boundary and never infers a send or terminal state from a missing row or cancellation.
- **Structure growth:** Keep the runner, roster selection, observation, acceptance, and Studio effect classification as separate responsibilities under the repository's file/function limits.

### Sources and Research

- [Issue #425](https://github.com/almightie0214/igor-theora/issues/425) — product decisions and implementation scope.
- [PR #424 live-run evidence](https://github.com/almightie0214/igor-theora/pull/424#issuecomment-5861659201) — invocation 22/23 failure sequence.
- `internal/bridge/session_loop.go`, `internal/bridge/session_dispatch.go`, `internal/bridge/agent_dispatch.go`, `internal/bridge/work_agent.go` — current Bridge orchestration.
- `internal/flow/project_admission.go`, `internal/flow/dispatch.go`, `internal/flow/work_requirement.go`, `internal/flow/work_agent.go`, `internal/flow/settle_transaction.go` — current readiness, assignment, and coupled settlement.
- `internal/studio/selection.go`, `internal/studio/oauth_dispatch_store.go`, `internal/studio/settlement_action.go`, `internal/studio/token_supervision.go` — current durable execution/effect evidence.
- `docs/architecture.md`, `docs/execution-policy.md`, `docs/agent-run-budget.md`, `docs/code-structure-policy.md` — current authority and constraints to update or preserve.

---

## Implementation Units

### U1. Separate execution observation from business acceptance

- **Goal:** Persist exact Studio termination even when business output, call/effect state, or graph acceptance cannot yet succeed.
- **Requirements:** R10-R12; AE4-AE6.
- **Dependencies:** None.
- **Files:** `internal/flow/settle.go`, `internal/flow/settle_transaction.go`, `internal/flow/settle_store.go`, `internal/flow/call_settlement.go`, `internal/flow/schema.sql`, `internal/flow/settle_test.go`, `internal/flow/call_settlement_test.go`, `internal/bridge/agent_result.go`, `internal/bridge/agent_lease.go`, `internal/bridge/development_acceptance_windows_test.go`.
- **Approach:** Add a Flow-owned idempotent terminal-observation receipt per KTD5, then make existing result validation and graph mutation consume that observation in a later transaction. Studio terminal evidence commits first; Flow observation releases only execution occupancy; acceptance alone writes artifacts and dependency state. Preserve foreign-identity rejection, monotone operation evidence, accepted-result replay, and exact continuation lineage.
- **Execution note:** Start with focused regression coverage for the stored-terminal-result/failed-acceptance window before changing settlement state.
- **Patterns to follow:** Existing Flow command receipts and accepted-result replay; Studio immutable Run/result evidence.
- **Test scenarios:**
  - Covers AE4. A matched no-send Studio result records termination even when the old call-hold check would reject acceptance.
  - Covers AE5. A matched `effect_unknown` result records termination while retaining only its exact reconciliation obligation.
  - An identical observation command replays one receipt; changed result, manifest, Crew, epoch, claim, Project, or AgentRun identity conflicts.
  - A foreign AgentRun, manifest digest, or result digest fails without terminating the expected execution.
  - Invalid output and faults before/after observation or acceptance commit leave dependency state unchanged until accepted and allow idempotent retry.
- **Verification:** Focused Flow and Bridge settlement tests demonstrate the intermediate observed state, exact replay, and no dependent release before accepted success.

### U2. Build Studio-native call lifecycle evidence

- **Goal:** Give Studio complete native intent, response, usage, retry, and effect evidence before any caller cutover.
- **Requirements:** R8-R9, R12-R13; AE4-AE7.
- **Dependencies:** U1.
- **Files:** `internal/studio/selection.go`, `internal/studio/selection_candidates.go`, `internal/studio/oauth_dispatch.go`, `internal/studio/oauth_dispatch_store.go`, `internal/studio/oauth_dispatch_meter.go`, `internal/studio/settlement_action.go`, `internal/studio/capacity_wait.go`, `internal/studio/accounts.go`, `internal/studio/token_supervision.go`, `internal/studio/token_conductor.go`, related `internal/studio/*_test.go`.
- **Approach:** Apply KTD4 inside Studio. Selection, pre-effect validation, intent creation, transport, response/usage persistence, and evidence classification bind to the exact AgentRun and operation identity. Retain actual provider quota/reset/catalog/account/authority/budget outcomes and no-resend recovery. U8 performs the one-contract caller cutover and deletion; U2 does not ship as a dual writer.
- **Execution note:** Reproduce each conflict point between selection and durable intent before deleting the old reservation adapters.
- **Patterns to follow:** Studio no-resend HTTP journal, Tool effect journals, late-response fencing, and token-supervision purpose isolation.
- **Test scenarios:**
  - Covers AE4. Invocation 22 abandonment followed by invocation 23 conflict before intent is classified `not_dispatched`, records termination, and sends nothing.
  - Covers AE5. Conflict after a possibly sent intent remains `effect_unknown` for only that account/operation identity.
  - Stored HTTP response and usage replay without duplicate network, meter, or settlement evidence.
  - Provider quota/reset and OS/resource failures remain scoped to their route or Run and do not create Flow `capacity_wait`.
  - Covers AE7. Supervisor calls share Studio journals but remain tool-free and excluded from worker usage totals.
- **Verification:** Focused Studio OAuth/selection/token tests prove complete native evidence, no resend, monotone classification, and exact operation identity before U8 removes the old adapters.

### U3. Move Agent selection and assignment into Flow

- **Goal:** Select a Crew profile and atomically pin it with the work claim under Flow ownership.
- **Requirements:** R2-R4, R7, R15; AE1, AE3.
- **Dependencies:** U1.
- **Files:** `internal/flow/admission_work.go`, `internal/flow/work_requirement.go`, `internal/flow/work_agent.go`, `internal/flow/project_admission.go`, `internal/flow/work_agent_test.go`, `internal/flow/work_requirement_test.go`; `internal/crew/schema.sql`, `internal/crew/query_current.go`, `internal/crew/registry.go`, `internal/crew/snapshot.go`, `internal/crew/work_request.go`, related `internal/crew/*_test.go`; `internal/bridge/work_agent.go`, `internal/bridge/session_candidate.go`, related Bridge assignment tests.
- **Approach:** Implement KTD2 using a Crew registry query adapter, a Crew-owned read-only current-revision/digest projection visible to the shared SQLite transaction, and a Flow-native candidate projection. Flow compares the projection inside the assignment-and-claim transaction without calling a Crew store transaction or writing Crew state. Record Crew revision/digest with assignment evidence. Keep deterministic selection for one or indistinguishable candidates and expose only a narrow optional judgment hook for distinguishable eligible profiles.
- **Patterns to follow:** `QueryAdmissionWork` digest revalidation, immutable `flow_work_agents`, Crew frozen `ConfigRevision`, and current reviewer-independence checks.
- **Test scenarios:**
  - Covers AE1. One eligible profile is chosen without judgment and the exact Crew revision is pinned.
  - Multiple indistinguishable same-Role profiles select in stable order; a valid judge result may select only an eligible profile.
  - Stale work digest, changed Crew revision, invalid/unknown judge ID, cancellation, or authority change rolls back both assignment and claim.
  - A concurrent Crew publish racing the Flow claim commits either the exact projected revision with assignment+claim or no assignment and no claim; it neither deadlocks nor admits stale authority.
  - Existing assignment and original-author continuation win without rerouting.
  - Reviewer independence rejects same-Task identity reuse while independent Tasks may share the profile.
- **Verification:** Focused Flow/Crew/Bridge assignment tests prove selection ownership, atomicity, deterministic fallback, and unchanged authority ceilings.

### U8. Cut over callers and remove Flow call reservations

- **Goal:** Route every worker and supervisor call through Studio-native evidence and delete the old reservation/settlement path before shipping.
- **Requirements:** R8-R9, R12-R13, R16; AE4-AE7.
- **Dependencies:** U1, U2.
- **Files:** `internal/flow/call_reservation.go`, `internal/flow/call_dispatch.go`, `internal/flow/call_settlement.go`, `internal/flow/call_schema.sql`, related `internal/flow/call_*_test.go`; `internal/bridge/selection.go`, `internal/bridge/agent_http.go`, `internal/bridge/project_call_routes.go`, `internal/bridge/session_provider_wake.go`, related Bridge fixtures; Studio constructor/port call sites found by repository-wide reference search.
- **Approach:** Switch all current callers to the U2 lifecycle, then remove Flow call-route/hold writes, Bridge translation ports, Studio reservation/dispatch ports, headroom modes, and settlement acknowledgments that exist only for the old owner split. Preserve current unknown evidence for owner-led recovery, but retain no runtime branch that executes the old protocol.
- **Execution note:** Build-before-delete occurs within this unit's candidate; no intermediate dual-writer state is mergeable.
- **Patterns to follow:** Studio canonical intent/result journals, compile-time caller discovery, strict schema verification, and U1 observation identities.
- **Test scenarios:**
  - Every worker, retry, correction, and token-supervision call produces only Studio-native operation evidence.
  - No source, schema, fixture, or constructor references Flow call reservation or Bridge settlement ports after cutover.
  - Covers AE4-AE5. No-send and unknown conflicts feed U1 observations without a Flow hold.
  - Restart consumes stored current evidence and never activates an old execution branch.
- **Verification:** Focused Studio/Flow/Bridge tests and reference searches prove all callers moved, old writes are unreachable, and the repository contains one live call contract.

### U5. Remove numeric capacity and preserve exact conflicts

- **Goal:** Eliminate all work-count admission semantics while retaining claim, resource, effect, budget, provider, and publication safety.
- **Requirements:** R5-R8, R13-R14, R16; AE2, AE3, AE7, AE8.
- **Dependencies:** U1, U8.
- **Files:** `internal/flow/runtime.go`, `internal/flow/frontier.go`, `internal/flow/claim_store.go`, `internal/flow/scope_claim.go`, `internal/flow/project_admission.go`, `internal/flow/dispatch.go`, `internal/flow/execution_policy.go`, `internal/flow/execution_policy_store.go`, `internal/flow/execution_policy_schema.sql`, `internal/flow/schema.sql`, related capacity/resource/integration/token tests; `internal/studio/accounts.go`, `internal/studio/selection_candidates.go`, `internal/studio/oauth_capacity_config.go`, related Studio tests.
- **Approach:** Apply KTD3 and KTD7. Remove `RuntimePolicy.Capacity`, `ExecutionLimits.Concurrency`, `DispatchCommand.Concurrency`, active-slot admission, headroom ranking, and every count-based wait. Separate claim/lease ownership keyed by Project, NodeRun, epoch, and claim token from unresolved obligations keyed by Studio operation identity before removing `flow_slots` numeric semantics. Continue bounded pages until no admissible work remains; preserve resource scanning that skips a blocked first candidate.
- **Execution note:** Replace capacity expectations with eventual-admission and scoped-conflict tests instead of translating old assertions to an unlimited sentinel.
- **Patterns to follow:** Existing resource normalization/overlap checks, integration target queue, token allocation CAS, claim epoch/token/lease fences, and Studio operation journals.
- **Test scenarios:**
  - Covers AE2. More ready Tasks than every former cap are eventually claimed without `capacity_wait`.
  - A conflicting first candidate is skipped while later nonconflicting candidates run.
  - Covers AE3. Agent identity does not create a busy slot; duplicate NodeRun identity still blocks.
  - An unknown operation survives claim release, lease expiry, cancellation, and restart without orphaning or blocking unrelated work.
  - An old-epoch late result settles only its original operation identity and cannot release or overwrite current ownership.
  - Covers AE7. Concurrent supervision grants remain CAS-consistent and unknown usage grants nothing.
  - Covers AE8. Same-ref Prepare/Review/Publish serializes while different refs and implementation worktrees run concurrently.
- **Verification:** Focused Flow/Studio tests contain no count-based admission expectations and still prove exact claim, resource, effect, token, and publication fences.

### U4. Install the Flow-owned runner and direct Studio execution path

- **Goal:** Make durable Flow intent drive execution and follow-up work without Bridge per-Run callbacks.
- **Requirements:** R1-R7, R10-R12; AE1-AE3, AE6.
- **Dependencies:** U1, U3, U5, U8.
- **Files:** `internal/flow/execution_wake.go`, `internal/flow/project_admission.go`, `internal/flow/dispatch.go`, `internal/flow/store.go`, new focused Flow runner files if responsibility requires them, related `internal/flow/*_test.go`; `internal/studio/store.go`, `internal/studio/manifest.go`, `internal/studio/work_session.go`, `internal/studio/work_workspace.go`, related Studio tests; `internal/bridge/runtime.go`, `internal/bridge/session_loop.go`, `internal/bridge/session_dispatch.go`, `internal/bridge/agent_dispatch.go`, `internal/bridge/session_provider_wake.go`, related session/parallel fixtures.
- **Approach:** Apply KTD1 and KTD8 for one executable vertical path. Under the exclusive data-directory lock, initialize only when both stores are empty, open only when both schemas are exact-current, and otherwise fail without schema/data mutation. Bridge then wires the Crew query and Studio execution ports once. Before fresh selection or effects, Flow reconciles exact Studio Run/result, HTTP intent/response, pending settlement, and Tool/process/Git journal identities against Flow claims and receipts. Startup scan, Start, Stop, accepted result, retry deadline, and relevant authority changes wake the runner after commit. The runner restores retained work before fresh selection, drains one bounded page of current nonconflicting ready work, yields to committed observations/control/cancellation/due retries, then continues; acceptance triggers the same fair progression path.
- **Execution note:** Build one vertical Start-to-dependent-admission test before removing Bridge's old session loop.
- **Patterns to follow:** Existing `ExecutionDispatch` cancellation identity, Flow claim leases, Studio admission replay, WorkSession/workspace restoration, and LocalAPI command receipts.
- **Test scenarios:**
  - Covers AE1. Start survives HTTP cancellation and restart without another Start or duplicate claim.
  - Covers AE2. A and C run while B waits only for accepted A; accepted A wakes B before C finishes.
  - Covers AE3. The same profile runs A and C with distinct mutable identities and isolated cancellation/results.
  - Covers AE6. Restart with response-without-observation or observation-without-acceptance replays stored evidence and never reexecutes Studio effects.
  - Intent-without-response, pending settlement acknowledgment, and mismatched lineage fence only the affected operation or Run before fresh effects.
  - Empty Flow+Studio stores initialize together and exact-current stores reopen; partial, mixed, mismatched, or unsettled-old combinations fail before epoch/wake/dispatch with both stores byte-for-byte unchanged.
  - A sustained stream of ready work cannot starve stored terminal observations, accepted dependency release, Stop, cancellation, or due retry processing, and the proof uses no numeric Run limit.
  - Stop fences new claims, cancels exact dispatches, and drains terminal observations before store shutdown.
  - A parked/unknown A does not release B and does not stop unrelated C.
- **Verification:** Focused Flow runner and Bridge integration fixtures demonstrate durable wake, direct Studio execution, exact cancellation, recovery-before-fresh-work, and restart replay.

### U9. Retire Bridge choreography and deterministic Maestro relays

- **Goal:** Move every remaining development/integration stage and normal completion-recovery caller onto the Flow runner ports, then delete Bridge per-Run callbacks.
- **Requirements:** R1-R4, R9-R12, R16; F1-F3, AE1, AE4-AE6.
- **Dependencies:** U4.
- **Files:** `internal/bridge/session_dispatch.go`, `internal/bridge/agent_dispatch.go`, `internal/bridge/agent_result.go`, `internal/bridge/development_*.go`, `internal/bridge/integration_*.go`, `internal/bridge/task_completion*.go`, related Bridge fixtures; `internal/flow/task_completion*.go`, Flow recovery/acceptance files and tests; `internal/maestro/incident/task_completion.go` and related Maestro tests; Studio stage/result adapters reached by those callers.
- **Approach:** Migrate implementation, fix, gate, review, prepare, publish, reconciliation, and deterministic completion recovery through the U4 ports. Flow consumes exact Crew/Studio evidence and records normal recovery; Maestro retains only exceptional incident orchestration. Remove Bridge callback/result-normalization paths after repository-wide caller discovery shows no live users.
- **Execution note:** Keep one focused implement-to-review-to-publish journey running through each migrated stage while deleting the old caller immediately after its replacement passes.
- **Patterns to follow:** Existing development stage contracts, integration queue identities, U1 observations, U4 wake semantics, and Maestro exceptional-incident boundary.
- **Test scenarios:**
  - A complete implement, verify/gate, review, prepare, publish path advances through Flow ports with no Bridge per-Run callback.
  - Stored Studio termination opens Flow recovery and later dependent admission without a Maestro command relay.
  - Fix/review original-author and independence requirements survive stage migration.
  - Publication unknown/conflict evidence remains scoped to the target and does not stall independent work.
  - Caller/reference search finds no executable Bridge or Maestro deterministic completion relay.
- **Verification:** Focused Flow/Bridge/Maestro development and recovery tests prove all stages moved, normal completion is Flow-owned, and Maestro remains exceptional only.

### U6. Remove capacity configuration and projections

- **Goal:** Expose the new single contract through setup, CLI, API, UI, fixtures, and operator projections.
- **Requirements:** R5, R8, R16.
- **Dependencies:** U5, U9.
- **Files:** `internal/bridge/config.go`, `internal/bridge/session_config.go`, `internal/bridge/runtime.go`, `internal/bridge/execution_defaults.go`, `internal/bridge/local_api_project_settings.go`, `internal/bridge/local_api_accounts.go`, related Bridge tests; `cmd/bridge/api.go`, `cmd/theora-ui/main.go`, `cmd/theora-setup/main.go`, related command tests; `web/execution-settings.js`, `web/project-settings.js`, `web/account-settings.js`, related browser tests.
- **Approach:** Delete capacity inputs, defaults, summaries, JSON fields, validation, and `Capacity-active` projections. Keep budget ceilings, Start/Stop controls, provider observations, and actual scoped blockers. Reject stale configs with removed fields through existing strict decoding rather than silently translating them.
- **Patterns to follow:** Existing `DisallowUnknownFields` config loading, LocalAPI owner checks, and browser journey fixtures.
- **Test scenarios:**
  - Fresh setup produces a config with budget/authority data and no concurrency or capacity fields.
  - CLI and LocalAPI reject removed fields instead of accepting `0`, a large number, or a legacy alias.
  - Project and account settings show scoped dependency/resource/provider/budget state without a numeric work limit.
  - Start/Stop/query journeys remain usable on desktop and narrow viewport.
- **Verification:** Focused command, Bridge API, and browser tests prove the removed surface and preserved operator controls; desktop and narrow UI views are inspected if these files change.

### U7. Add sparse direction feedback and update design authorities

- **Goal:** Complete the requested judgment seams and align documentation with the shipped owner model.
- **Requirements:** R15-R16.
- **Dependencies:** U2-U6, U8, U9.
- **Files:** `internal/flow/work_agent.go`, related Flow selection tests; `internal/studio/progress.go`, `internal/studio/context_payload.go`, related Studio direction/context tests; `README.md`, `docs/architecture.md`, `docs/agents-and-runtime.md`, `docs/work-session.md`, `docs/execution-policy.md`, `docs/agent-run-budget.md`, `docs/local-api.md`, `web/README.md`.
- **Approach:** Apply KTD6. Keep deterministic code as the default selector and add direction feedback only at initial approach or material correction boundaries through existing Studio invocation/context infrastructure. Document removed contracts, the terminal-observation/acceptance split, exact blockers, and preserved token/publication owners without adding a Jev prerequisite.
- **Patterns to follow:** Existing Role route snapshots, Studio progress correction, owner briefing classification, and source-linked context projections.
- **Test scenarios:**
  - Invalid, stale, unavailable, or unknown selection advice cannot change the eligible set or assignment authority.
  - Direction feedback reaches the next invocation, cannot add tools or settle work, and is not invoked for every Tool call.
  - Deterministic execution succeeds with no judgment provider configured.
  - Documentation terms and examples match the current source and contain no capacity, Bridge callback, or Crew issuance claims.
- **Verification:** Focused Flow/Studio context tests prove advisory behavior; documentation and source searches find only intentional historical references to removed contracts.

---

## Verification Contract

Only packages and scenarios touched by the current diff are run; the repository-wide suite is forbidden for this task.

| Scope | Focused verification | Done signal |
|---|---|---|
| Flow lifecycle, assignment, admission, settlement | `go test ./internal/flow -run '<changed Flow tests>'` | Observation/acceptance, assignment+claim, ready draining, resources, token CAS, and integration serialization pass. |
| Crew registry boundary | `go test ./internal/crew -run '<changed Crew tests>'` | Frozen registry/profile resolution and tool ceilings pass. |
| Studio execution/effects/supervision | `go test ./internal/studio -run '<changed Studio tests>'` | No-send/unknown classification, no-resend replay, same-profile isolation, and token supervision pass. |
| Bridge composition and end-to-end fixtures | `go test ./internal/bridge -run '<changed Bridge tests>'` | Start/wake/restart, direct execution, A/C/B progression, and removed orchestration pass. |
| Changed commands | `go test ./cmd/bridge ./cmd/theora-ui ./cmd/theora-setup -run '<changed command tests>'` | Removed capacity flags/config and fresh setup behavior pass. |
| Changed browser/UI surfaces | Narrow `internal/bridge` browser tests plus desktop and narrow viewport inspection | Capacity controls are absent and scoped blockers/controls remain usable. |
| Structural gate | Build a fresh `cmd/structurecheck` binary under `.theora/scratch` and run it against the repository root | Exit 0 with canonical JSON stdout and no hard policy violation. |
| Final review | Independent code review of the exact candidate tree | No blocking ownership, compatibility, data-loss, effect-replay, test, or structure finding remains. |

Focused regression evidence must include the PR #424 invocation 22/23 sequence, A/C with dependent B, same-profile isolation, restart between observation and acceptance, stale/late evidence, token allocation CAS, and same-ref publication serialization.

---

## Definition of Done

- R1-R16 and AE1-AE8 are implemented in the current contract with no compatibility or migration path.
- Flow owns durable work progression and Agent assignment; Crew owns registry data; Studio owns execution/effects; Bridge performs only API and startup composition for this path.
- No runtime, policy, dispatch, Agent, Studio, account-headroom, CLI, API, UI, fixture, or document path limits work by an internal numeric count or emits a Flow `capacity_wait`.
- Exact dependencies, duplicate Runs, resource/effect conflicts, cancellation, authority, budgets, actual provider/OS outcomes, token CAS, and publication target serialization remain verified.
- Studio terminal observation is durable and replayable independently of Flow business acceptance; no restart or late result repeats or misattributes an external effect.
- All diff-scoped tests, applicable UI inspection, and the freshly built structural gate pass; the full suite is not run.
- Independent review passes the exact tree, the branch is merged non-force, Issue #425 records the PR/merge/verification evidence once, and no abandoned experimental code remains in the merged diff.
