---
title: Mechanical Context Paging - Plan
type: feat
date: 2026-09-26
artifact_contract: ce-unified-plan/v1
artifact_readiness: implementation-ready
product_contract_source: ce-plan-bootstrap
execution: code
---

# Mechanical Context Paging - Plan

## Goal Capsule

- **Objective:** Long-running Agent work keeps the latest accepted decisions, unresolved work, exact evidence, and effect safety while freeing enough context space to continue without replaying or overstating prior work.
- **Means:** Replace whole-list active state updates with revisioned deltas, compose a bounded source-linked Work Trail, and page out only old completed causal history through an atomic successor `ContextView` (KTD1-KTD6).
- **Authority:** GitHub issue #9 defines product behavior. `AGENTS.md` and the linked context, admission, and recovery documents define owner and safety boundaries. Current source is authoritative for implementation seams.
- **Execution profile:** Implement in the existing Studio runtime, reuse merged #371 and #409 contracts, run only diff-scoped focused tests plus the structural gate, and do not apply Theora Agent Run budgeting to this Codex development session.
- **Stop conditions:** Stop before a provider send when required state cannot fit, exact source authority is unavailable, a candidate is stale, unresolved effects remain, or paging makes no safe progress.
- **Tail ownership:** This run owns implementation, review, PR, CI resolution, non-force merge, target-ref confirmation, and issue #9 close-out.

---

## Product Contract

### Summary

Studio will keep current accepted state separate from historical narrative, build a bounded Work Trail from existing owner evidence, and page out only old completed causal groups when the admitted model reaches high-water. The original invocation, receipts, source ranges, and unresolved effects remain durable and exactly reopenable.

### Problem Frame

The current runtime can bound large Tool results and park an oversized request, but `ActiveWorkUpdate` replaces whole string lists, ordinary history remains append-only until hard admission fails, and no archive manifest or Paging generation exists. A long Agent run can therefore lose precise state under replacement, exhaust its context window, or depend on provider-private history that no longer matches the portable request.

### Key Decisions

- **Current state is authoritative and historical narrative is evidence.** Governs R1-R8.
- **Only pressure-triggered history retirement is Paging.** Ordinary state, trail, and retrieval replacement does not increment a Paging generation. Governs R9-R15.
- **Existing owner paths are reused.** #371 supplies sealed handoff meaning and #409 supplies shared source search/read/pack behavior; #9 adds no Memory, Handoff, or general workflow service. Governs R5-R8, R13-R16.
- **Live Room dispatch remains C3/#10.** #9 makes Studio context primitives origin-neutral and proves them through the existing NodeRun Implementer-to-Reviewer path. Governs R16-R17.

### Requirements

**Current state and updates**

- R1. `context.update` applies explicit decision add/replace/revoke and question add/resolve/reopen deltas against an expected state revision; omitted items remain unchanged.
- R2. Studio issues a new state revision for every accepted delta, including A→B→A, and checks it separately from the `ContextView` head and state content digest.
- R3. Current accepted decisions, observed candidate state, target-specific verification, open questions, important unverified items, remaining work, and pending input remain distinguishable in the protected projection.
- R4. A stale or malformed update changes neither current state nor View head and never re-executes a Tool effect.

**Bounded Work Trail and exact sources**

- R5. Work Trail entries are selected mechanically from owner state transitions, durable receipts, and #371 sealed summary/claim/evidence/unverified data; generated summaries are optional and never authoritative.
- R6. A selected #371 claim keeps all same-submission `unverified`, partial, and omitted metadata unless the optional bundle is omitted as a whole.
- R7. Each trail projection records its covered source cut, pending references, included and omitted source ranges, and projection digest without treating coverage as semantic proof.
- R8. Dynamic trail and retrieval content is rebuilt for each new invocation and does not accumulate into later history; exact original bytes remain available through authorized `source.read`.

**Paging and publication**

- R9. Studio derives a safe input limit from admitted catalog and reserve evidence and uses the provider-observed auto-compact threshold as high-water only when its token unit and inclusion basis are proven comparable to the local final-envelope estimate, including opaque private continuation; otherwise automatic Paging is unavailable and hard admission/park remains.
- R10. Low-water reuses the existing one-eighth-capped-at-16k headroom rule below high-water so `low < high <= safe input limit` without introducing an unrelated percentage.
- R11. Paging retires only the oldest completed dispatch-level causal prefix; unresolved calls, orphan results, `effect_unknown`, protected state, pending input, revisioned ActiveWork pins, and the newest completed dispatch group protect their whole group.
- R12. Paging targets low-water, but may publish a materially smaller, hard-admissible candidate below high-water with `low_water_target_unmet`; Studio parks without sending when no complete group is removed, the final envelope does not shrink, high-water remains exceeded, or hard admission fails.
- R13. Archive manifests reference typed ranges of immutable canonical portable public `InvocationContent` or an existing redacted public projection with digest, causal identities, and actual origin scope; they never expose grants, credentials, protected-private material, private references, raw wire/dispatch records, or copied retired text.
- R14. Archive metadata, successor View, incremented Paging generation, and head switch publish in one short transaction after rechecking state revision, View head, history and pending cutoffs, unresolved effects, and loop fence.
- R15. State-only, trail-only, and retrieval-only successor Views inherit the current Paging generation; only an accepted history retirement increments it once.

**Invocation, recovery, and role boundaries**

- R16. Initial composition, follow-up composition, restart/resume, and new invocations use one portable projection/measurement/Paging contract, while an already committed dispatch replays its exact stored request without recomposition; prepared invocations and responses remain bound to their accepted-state revision and Paging generation through response consumption and submission finalization.
- R17. Private continuation and native call mappings are derived only from final retained public history, so retired content cannot re-enter through provider-private state; stable prefix/cache bindings remain when their actual inputs are unchanged.
- R18. The acceptance path repeatedly pages an Implementer, finalizes its #371 handoff, and admits a separate Reviewer against the exact candidate; Reviewer judgment and exact source reads remain independent of Implementer history.

### Acceptance Examples

| ID | Scenario | Expected result |
| --- | --- | --- |
| AE1 | A decision changes A→B→A across multiple Paging generations | The last A has a distinct accepted revision and both transitions remain traceable. |
| AE2 | One decision is replaced or revoked | Unmentioned decisions remain, and revocation does not restore an older value. |
| AE3 | “Consider B” precedes “Choose B” | Proposal and accepted decision remain distinct; ambiguity stays pending. |
| AE4 | Two writers update the same state revision | One succeeds and the stale writer receives a conflict without overwriting state. |
| AE5 | Relevant input arrives while a Pager candidate is off-side | The unsent candidate is discarded and rebuilt from the new cut. |
| AE6 | A response arrives for an older accepted state | Its bytes remain evidence, but it cannot overwrite newer state or settle newer questions. |
| AE7 | A claim has focused test evidence and live behavior is unverified | Trail keeps both the bounded claim/evidence and the live limitation. |
| AE8 | `unverified` is empty, omitted, malformed, or excluded by space | Runtime does not infer full verification or invent claim-to-unverified relationships. |
| AE9 | A Reviewer receives Implementer handoff data | Reviewer still reads the exact candidate and sources and performs an independent judgment. |
| AE10 | No handoff, optional summary, or search index exists | Owner state, receipts, and exact sources still support safe progress. |
| AE11 | One Tool in a response group is missing or `effect_unknown` | No item from that causal group is retired or replayed. |
| AE12 | Protected or pinned content alone exceeds capacity | Studio parks explicitly without dropping it, looping Paging, or sending oversize input. |
| AE13 | Publish fails, response is lost, or the process restarts | The prior valid head and source remain; a committed generation is recovered without duplication. |
| AE14 | Search returns a superseded decision or lesson | Current owner state wins and the old source is labeled historical. |
| AE15 | Retired source text is read and used once | Exact historical bytes and the current-state wrapper remain distinct, and the body does not accumulate next turn. |
| AE16 | Provider continuation contains retired history | Studio rejects that continuation and rebuilds from portable retained content. |
| AE17 | First call, follow-up, repeated Paging, and resume are compared | All new sends use the same final-envelope and source-preservation rules. |

### Scope Boundaries

**In scope**

- NodeRun implementation/review state, bounded trail, pressure-triggered Paging, archive/source recovery, provider binding, and focused acceptance.
- Origin-neutral Studio types and pure functions that C3/#10 can reuse without changing #9 behavior.

### Deferred to Follow-Up Work

- User-facing Room request admission, Bridge chat dispatch, multi-Agent Room orchestration, Design Room UI, and Goal publish remain #10/C3.
- Additional provider-specific Paging policies are added only when a second implemented provider exposes different evidence.

**Outside this product change**

- Mandatory summarizer or reranker, per-message model extraction, a Memory/Decision/Handoff service, Jev gating, graph/vector databases, historical backfill, raw-source deletion, and automatic route or budget widening.

### Success Criteria

- Every AE1-AE17 scenario is covered by a focused test or the named integration acceptance, and no verification claim exceeds the observed fixture or product path.
- The reviewed tree passes the fresh structural gate without new hard-limit exceptions.
- PR integration is non-force, `origin/main` contains the reviewed merge, and issue #9 records the PR, focused verification, merge commit, and any explicitly unverified live boundary once.

### Sources

- GitHub issue #9, “C2: 현재 작업 상태 보존·경위 압축과 기계적 Context Paging”.
- `docs/context-and-compaction.md`
- `docs/studio-context-admission.md`
- `docs/studio-invocation-protocol.md`
- `docs/execution-recovery-contract.md`
- `docs/plans/2026-09-25-1635-feat-active-context-projection-plan.md`
- `docs/plans/2026-09-25-2201-feat-project-learning-context-plan.md`
- `internal/studio/active_work.go`, `internal/studio/active_projection.go`, `internal/studio/semantic_handoff.go`, `internal/studio/continuation.go`, `internal/studio/encoded_context.go`, and `internal/studio/codex_call_composition.go`

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Extend current Studio seams instead of adding a Pager service or manager.** (session-settled: user-directed — chosen over a new abstraction layer: `ponytail lite` was requested and the repository already owns the needed state, source, capacity, and View boundaries.) Pure state, trail, and Pager logic may live in responsibility-named files, while persistence stays with `Store` and the existing transaction boundary.
- KTD2. **Give `ActiveWork` an opaque accepted-state revision and ID-keyed entries.** Revision chains from the prior revision, canonical accepted delta, and update identity; content digest remains an integrity check, and View head CAS remains publication concurrency control.
- KTD3. **Treat Work Trail as a bounded projection, not a second report.** It consumes #371 `HandoffBinding` and durable owner receipts, attaches #409 source bindings, and replaces its D-region item per invocation.
- KTD4. **Use catalog `AutoCompact` as high-water only with comparable measurement evidence and reuse existing reserve headroom for low-water.** The observation must prove a token unit and inclusion basis compatible with Studio's final-envelope estimator, including opaque private continuation. Missing or inconsistent policy evidence disables automatic Paging and leaves hard admission/park intact; local estimates and provider-reported usage remain separate observations.
- KTD5. **Archive references immutable public invocation evidence.** A new archive-bound source handle resolves an exact typed range of canonical portable public content or an existing redacted projection through the current `source.read` multiplexer and Lane/Run authority. Raw dispatch/wire data, grants, credentials, protected-private content, and private references are never readable through this handle.
- KTD6. **Build off-side and publish through the current head transaction.** The Pager computes a candidate without holding the writer lock, then atomically rechecks all relevant revisions/cutoffs and publishes the archive, View, generation, and head.
- KTD7. **Derive private continuation from retained portable content.** A page-out removes incompatible private refs and native mappings before encoding; exact committed dispatch replay bypasses this path and remains byte-identical.
- KTD8. **Verification remains diff-scoped.** (session-settled: user-directed — chosen over the full repository suite: the user explicitly prohibited the full suite for this run.) Each implementation unit runs its smallest proving package/test selector, followed by the mandatory structural gate.

### High-Level Technical Design

**Component and data flow**

```mermaid
flowchart TB
  Owners[Flow/Crew owner projections] --> State[Revisioned ActiveWork]
  Handoff[#371 sealed handoff] --> Trail[Bounded Work Trail]
  Sources[#409 source/read/pack] --> Trail
  State --> Composer[Portable context composer]
  Trail --> Composer
  History[Append-only causal history] --> Pager[Mechanical Pager]
  Composer --> Pager
  Pager --> View[Successor ContextView]
  View --> Encoder[Provider encoder and hard admission]
  Archive[Archive manifest and exact source handle] --> Sources
  Pager --> Archive
```

**View lifecycle**

```mermaid
stateDiagram-v2
  [*] --> Ready
  Ready --> Ready: state/trail/retrieval successor; generation unchanged
  Ready --> Candidate: high-water and retireable prefix exists
  Candidate --> Ready: atomic page-out publish; generation +1
  Candidate --> Ready: stale candidate discarded and rebuilt
  Candidate --> Parked: no safe progress or hard admission fails
  Parked --> Ready: relevant state/policy/history change and fresh composition
```

**Paging decision flow**

```mermaid
flowchart TB
  A[Encode final portable candidate] --> B{Policy evidence valid?}
  B -->|no| P[Use hard admission; park if oversized]
  B -->|yes| C{At or above high-water?}
  C -->|no| S[Publish ordinary successor]
  C -->|yes| D[Trim optional D then select oldest complete H groups]
  D --> E{Smaller, below high, and hard-admissible?}
  E -->|no| P
  E -->|yes, low met| F{Head, state, cutoffs, effects, fence unchanged?}
  E -->|yes, below high only| U[Record low_water_target_unmet] --> F
  F -->|no| R[Discard candidate and reprepare]
  F -->|yes| G[Atomically publish archive, generation, View, and head]
```

### Assumptions

- `AutoCompact` is trusted only as an observed catalog threshold bound to the admitted model and catalog revision whose unit and inclusion basis match Studio's estimator. Its absence or an opaque-private accounting gap is not filled from a guessed provider default.
- The existing one-eighth-capped-at-16k headroom rule is reused once when deriving low-water and is not subtracted again from hard admission.
- Live Room dispatch is not required to close #9 because `OriginRoom` admission is reserved and the roadmap assigns that path to #10/C3; shared origin-neutral primitives and NodeRun acceptance are the truthful current proof.
- No relevant `docs/solutions/` learning or configured Compound Pack exists for this work; source, docs, issue #9, PR #412, and PR #413 provide the grounding evidence.

### Sequencing

U1 establishes the state revision consumed by all later candidate fences. U2 adds the bounded D projection and source metadata. U3 builds the Pager and archive path. U4 integrates every composition and recovery path. U5 proves the product path and updates the current contract.

### System-Wide Impact and Risks

- **Authority:** `source.read` must reauthorize archive handles at read time and must not cross Project, Lane, Run continuation, or Reviewer isolation boundaries.
- **Data lifecycle:** Original Views, dispatch requests, Tool receipts, and source ranges stay immutable. Archive metadata is an index over them, not a replacement store.
- **Concurrency:** View head, state revision, pending/history cutoffs, unresolved effects, and loop fence can change independently. Missing any fence can publish stale context.
- **Provider state:** Private continuation can silently reintroduce retired input unless final retained public content is the only binding source; an unproven private-accounting basis also disables automatic Paging.
- **Structure:** `active_work.go` and `semantic_handoff.go` are already above the 400-line recommended budget. New responsibilities go into named files rather than increasing those files.
- **Verification:** Fixture evidence proves only the exercised provider shape and failure points. Any live provider or Room path not run remains explicitly unverified.

---

## Implementation Units

### U1. Revisioned current-state deltas

- **Goal:** Make `context.update` preserve independent current-state items and reject stale writers without ABA aliasing.
- **Requirements:** R1-R4; covers AE1-AE4, AE6.
- **Dependencies:** None.
- **Files:** `internal/studio/active_work_state.go` (new), `internal/studio/active_work.go`, `internal/studio/native_loop_protocol.go`, `internal/studio/active_work_test.go`.
- **Approach:** Define bounded ID-keyed decision, observed-state, verification, open-question, unverified, semantic remaining-work, pending-input, pin, and source entries. Keep semantic remaining work separate from the immutable `ContextView.RemainingWork` checkpoint field. Decode only explicit operations, apply them to the current state inside the existing `loopTransaction`, issue a successor revision, and preserve the existing call-ID/request-digest replay receipt.
- **Patterns to follow:** `activeWorkReplay`, `activeWorkHeadTx`, `publishActiveWorkHeadTx`, canonical JSON digests, and current bounded UTF-8 validation.
- **Test scenarios:**
  1. Covers AE1-AE3. Apply A→B→A, a one-item replacement, a revoke, a proposal, and a question reopen; assert distinct revisions and preservation of omitted items.
  2. Covers AE4. Race two updates with the same expected revision; assert one accepted successor, one stale conflict, and no extra View or Tool receipt.
  3. Covers AE6. Receive an older response after current state advances; assert it remains evidence and cannot overwrite state or settle newer questions.
  4. Reject unknown operations, duplicate IDs, invalid sources, oversized text, and malformed revisions without changing the head.
- **Verification:** Focused `TestActiveWork*` tests pass and the wire definition exposes only the new current contract.

### U2. Bounded Work Trail projection

- **Goal:** Compose a non-authoritative, source-linked trail that preserves #371 limitations and does not accumulate between invocations.
- **Requirements:** R5-R8; covers AE7-AE10.
- **Dependencies:** U1.
- **Files:** `internal/studio/context_trail.go` (new), `internal/studio/context_trail_test.go` (new), `internal/studio/semantic_handoff.go`, `internal/studio/retrieval_context.go`, `internal/studio/retrieval_context_test.go`, `internal/studio/continuation.go`.
- **Approach:** Select bounded entries from sealed handoff and owner receipts, carry full same-submission limitation metadata, attach covered/pending/included/omitted source bindings, and replace a single trail D item before retrieval and final encoding.
- **Patterns to follow:** `HandoffBinding`, `reviewerHandoff`, `InvocationRetrievalBinding`, `stripInvocationRetrieval`, and `TestAdvanceInvocationInputDoesNotAccumulateRetrieval`.
- **Test scenarios:**
  1. Covers AE7-AE8. Project a claim with focused evidence plus live `unverified`; assert no promotion to a broader pass and no inferred relation when metadata is empty or malformed.
  2. Covers AE9-AE10. Compose without a handoff, optional summary, or index; assert required owner state remains and optional trail failure does not block unrelated work.
  3. Reopen an ordinary authorized source with a current-state wrapper, then build the next invocation and assert the opened body is not accumulated.
  4. Repeat a summary and source selection; assert it adds no independent evidence credit or duplicate D item.
- **Verification:** Focused semantic handoff, trail, retrieval injection, and retrieval non-accumulation tests pass.

### U3. Mechanical Pager, archive handles, and atomic publication

- **Goal:** Retire only safe causal prefixes at high-water and publish a recoverable successor View or an explicit park result.
- **Requirements:** R9-R15; covers AE5, AE11-AE15.
- **Dependencies:** U1, U2.
- **Files:** `internal/studio/context_paging.go` (new), `internal/studio/context_paging_test.go` (new), `internal/studio/store.go`, `internal/studio/continuation.go`, `internal/studio/context.go`, `internal/studio/codex_capacity.go`, `internal/studio/tools.go`, `internal/studio/tool_source.go`.
- **Approach:**
  1. Derive high/low policy only from admitted catalog evidence whose unit and inclusion basis match the local estimator, and retain the hard-park path when comparability is unknown.
  2. Segment portable history by durable response/dispatch identity and protect incomplete, unknown-effect, pinned, pending, and newest completed groups.
  3. Build an off-side candidate, archive manifest, and exact archive source handle over canonical portable public content or an existing redacted projection.
  4. Publish only after all KTD6 fences pass in the existing Store transaction; key no-progress by canonical post-optional-trim encoded candidate digest, policy revision, and protected/pin/pending cutoffs, while head and state revision remain publication fences.
- **Patterns to follow:** `unresolvedInvocationGroups`, `measureCodexCapacity`, `saveContextView`, conditional head updates, immutable source digests, and independent schema initialization in `OpenStore`.
- **Test scenarios:**
  1. Covers AE11. Mix parallel complete and incomplete Tool groups; assert only an oldest complete prefix is retireable and mappings stay paired.
  2. Covers AE12. Exercise protected-only overflow, a revisioned pin, the protected newest completed group, a low-water target miss that still falls below high-water, and repeated identical input; assert safe partial publication or one explicit park/no-progress result as applicable, with no oversized provider send.
  3. Covers AE5, AE13. Change state, head, pending cutoff, history, effect state, and loop fence between build and publish; assert stale candidate discard and prior head preservation.
  4. Covers AE13. Fault before commit, after commit before response, and after reopen; assert generation/archive publication is atomic and recovered without duplication.
  5. Covers AE14-AE15. Read an authorized retired public range and reject changed digest, wrong Run/Lane, Reviewer-private widening, out-of-range access, and any attempt to read grants, credentials, protected-private material, private references, or raw dispatch/wire bytes.
  6. Run multiple high→low cycles and assert generation increments exactly once per actual retirement while ordinary successors inherit it.
- **Verification:** New `TestContextPaging*` tests and adjacent context resume/rebase/unknown-effect tests pass without a full package sweep.

### U4. Invocation, private continuation, and replay integration

- **Goal:** Apply the same current state, trail, Paging, and admission rules to every new send while preserving exact committed replay.
- **Requirements:** R16-R17; covers AE5-AE6, AE13, AE16-AE17.
- **Dependencies:** U3.
- **Files:** `internal/studio/encoded_context.go`, `internal/studio/codex_call_composition.go`, `internal/studio/codex_private_resolve.go`, `internal/studio/codex_private_history.go`, `internal/studio/invocation_replay.go`, `internal/studio/context_paging_windows_test.go` (new), `internal/studio/codex_private_replay_windows_test.go`, `internal/studio/retrieval_context_test.go`.
- **Approach:** Route initial composition, follow-up preparation, restart/resume, and head-race retry through one portable candidate routine. Bind the accepted-state revision and Paging generation to each prepared invocation, compare that binding again during response consumption and submission finalization, preserve stale responses as evidence without accepting stale completion, recompute private refs/mappings from retained content, recheck current owner revisions before durable HTTP intent, and leave `replayRequest` as the byte-exact committed-attempt path.
- **Patterns to follow:** `bindLatestCallContext`, `privateSourceRetained`, `privateHistoryProof.requireSource`, `retainedNativeMappings`, and `replayRequest`.
- **Test scenarios:**
  1. Covers AE16. Page out the public source for a private continuation; assert the private ref and mapping are absent or the request fails closed before send.
  2. Covers AE6, AE17. Compare first call, follow-up, restart/resume, repeated Paging, and a terminal response that returns after state advances; assert the same state/generation/admission invariants and rejection of stale terminal completion.
  3. Covers AE13. Lose the response after a committed dispatch and reopen; assert the stored request replays exactly without applying newer state or producing another generation.
  4. Change only D/history content and assert stable prefix/cache bindings stay equal; change a true binding input and assert invalidation.
- **Verification:** Focused private projection/replay, follow-up retrieval replacement, exact committed-intent replay, and new Paging integration tests pass.

### U5. Product-path acceptance and contract updates

- **Goal:** Prove repeated Implementer Paging followed by exact #371 handoff and independent Reviewer judgment, then update only the contracts whose behavior changed.
- **Requirements:** R18 and all prior requirements; covers AE9, AE13, AE17.
- **Dependencies:** U4.
- **Files:** `internal/bridge/development_handoff_windows_test.go`, `internal/studio/semantic_handoff_test.go`, `docs/context-and-compaction.md`, `docs/studio-context-admission.md`, `docs/studio-invocation-protocol.md`, `docs/agents-and-runtime.md`, `docs/execution-recovery-contract.md`, `roles/implementer/agent.md`, `roles/fixer/agent.md`, `roles/reviewer/agent.md`.
- **Approach:** Extend the existing development handoff fixture so the Implementer crosses high-water more than once, finalizes its current candidate and bounded semantic handoff, and the separate Reviewer reads exact sources and judges the candidate without inheriting Implementer history. Update the single current contract and keep actual Room dispatch explicitly at #10/C3.
- **Patterns to follow:** `TestDevelopmentReviewerReceivesExactSemanticHandoff`, current Role contracts, and the existing Context documentation ownership split.
- **Test scenarios:**
  1. Covers AE9. Reviewer receives bounded claims and same-submission limitations, reads the exact candidate/source, and returns an independent verdict.
  2. Covers AE13, AE17. Reopen after multiple generations and assert the finalizer/Reviewer consumes the committed head once without replaying Tool or Git effects.
  3. Assert docs and Role schemas name the new delta/revision/trail/Paging contract and contain no legacy whole-list or “Paging only” path that remains executable.
- **Verification:** The focused Bridge handoff test, the focused Studio tests from U1-U4, and fresh structural gate pass on the exact reviewed tree.

---

## Verification Contract

| Scope | Command | Done signal |
| --- | --- | --- |
| U1 | `go test ./internal/studio -run 'TestActiveWork' -count=1` | Delta/revision, replay, source, stale, and bound checks pass. |
| U2 | `go test ./internal/studio -run 'Test(SemanticHandoff|ReviewerHandoff|ContextTrail|ComposeInvocationContextInjectsUntrustedProjectRetrieval|AdvanceInvocationInputDoesNotAccumulateRetrieval)' -count=1` | Trail preserves evidence limits and D does not accumulate. |
| U3 | `go test ./internal/studio -run 'Test(ContextPaging|ContextResumePreservesUnknownEffect|PortableContextResume|ContextRebaseHeadRaceAndOwnerLoss)' -count=1` | Pager policy, groups, faults, archive reads, and CAS behavior pass. |
| U4 | `go test ./internal/studio -run 'Test(CodexPrivateProjectionBinding|CodexPrivateReplayAfterContextUpdate|CodexCallComposerReplacesRetrievalOnFollowUp|CommittedRetrievalIntentReplaysExactRequestAfterRevoke|ContextPagingInvocation)' -count=1` | New-send parity, private filtering, cache binding, and exact replay pass. |
| U5 | `go test -tags theora_fixture ./internal/bridge -run '^TestDevelopmentReviewerReceivesExactSemanticHandoff$' -count=1` | Repeated Paging connects to exact candidate handoff and independent review. |
| Structure | Build `./cmd/structurecheck` to `.theora/scratch/issue-9/structurecheck.exe`, then run that exact binary with `-root .` | Fresh build succeeds and exit 0 reports no unexcepted hard violation. |

The full repository test suite is out of scope and must not be run. If a focused selector exposes an adjacent regression, widen only to the smallest affected package selector and record why.

---

## Definition of Done

- U1-U5 behavior and test scenarios are implemented against the single current contract with no compatibility branch, migration, dual read/write, or fallback schema.
- AE1-AE17 have focused executable evidence. Unavailable live provider or live Room boundaries remain explicitly unverified and do not substitute for an AE test; fixture evidence is not reported as live proof.
- Required source, state, and unresolved effect information is never dropped to meet capacity, and the same oversized/no-progress candidate is not retried unchanged.
- New production Go files and functions remain under the repository hard limits, recommended overages have concrete responsibility-based justification, and the fresh structural gate passes.
- Dead-end experiments and superseded paths are removed from the final diff; no new manager, generic framework, or dependency remains.
- An independent Reviewer approves the exact candidate tree, all applied fixes are rechecked with the smallest relevant selector, and no unresolved blocking finding remains.
- The branch is pushed, the PR contains focused verification and unverified-boundary evidence, CI is decided, and integration is non-force.
- `origin/main` contains the reviewed merge commit, issue #9 links the merged PR and verification once, and the issue is closed.
