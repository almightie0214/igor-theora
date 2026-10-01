---
title: Explicit Implementation Submission Scope - Plan
type: fix
date: 2026-10-01
artifact_readiness: implementation-ready
product_contract_source: ce-plan-bootstrap
execution: code
---

# Explicit Implementation Submission Scope - Plan

## Goal Capsule

- Objective: Complete implementation submissions while preserving excluded build/log material and protecting against source omission.
- Authority: [GitHub issue #456](https://github.com/almightie0214/igor-theora/issues/456), the agreed [shared design](https://chatgpt.com/space/page_6abe40681e148191830fab7d8f8b433a) (sequence 22), and the user-approved direction carried from #434.
- Means: Extend the existing Role submission and correction contract, keeping Studio the workspace/Git writer and Flow the lifecycle writer.
- Stop conditions: Preserve uncertain effects, stale leases, private material and existing #434 state. Do not merge or close either issue.

## Product Contract

### Problem Frame

The original seal/capture path rejected all ignored material, and a precondition rejection after the model terminal could unnecessarily park completed work as an unknown Git effect. The existing candidate supplies current submission rules to the supervisor only with optional recovery proof. A fresh WorkUnit without that marker can therefore stop at budget supervision before the worker receives its correction guidance. Current rules, current workspace correction and historical recovery proof need separate responsibilities.

### Requirements

- R1. A successful implementation names its submitted change paths. Every normal tracked/untracked change is covered, so omission is corrected before terminal acceptance.
- R2. Ignored material requires acknowledgment of the observed excluded inventory. Disclosure is bounded metadata and an opaque digest; content and sensitive raw paths never enter public DTOs, logs or implementation artifacts.
- R3. Required ignored source is corrected through the workspace's current ignore/source rules before submission. No classifier or automatic forced staging is introduced.
- R4. The selected tree, immutable Git retention, parent identity and exact downstream candidate gate/review remain authoritative. Original workspace tests alone are not final acceptance.
- R5. Invalid scope uses durable normal model correction before Git effects. Actual interrupted Git effects retain receipt-based reconciliation and idempotency.
- R6. Preserve the same #434 Task, Session, workspace, checkpoint recovery and excluded material; resume only through existing owner commands through submission, seal/capture, Gate and Review of the same candidate.
- R7. Supply the evaluated worker's current submission contract to both worker guidance and supervisor evidence without requiring a recovery marker or worker ContextView. Stop and other Role restrictions remain enforced; ordinary Reviewer receives no implementation submission obligation.
- R8. Include the descriptor's actual procedure semantics in the common Work calculation for cheap, detailed and grant-time observations. Stored provider/assessment request bytes, identity and Crew snapshots remain immutable; current rules apply only to new observations and new requests.
- R9. Distinguish unavailable historical proof from invalid proof, and inventory absence from failed observation. Neither an old proof nor an acknowledgment substitutes current owner scope, inventory and selected-tree validation.

### Scope Boundaries

No #434 quota implementation, new runner, compatibility schema, temporary-file classifier, OS security change, credential change, deletion, reset/clean, or external shipping, merge or close of this #456 candidate. The explicitly authorized #434 integration into its existing local bare target remains part of normal Flow gate/review execution; that authorization does not extend to other external publishing or repository operations.

## Planning Contract

- KTD1. Extend LoopOutput with a submitted-path scope and opaque excluded-inventory acknowledgment, validated in consumePlannedTurn with existing submission_processing correction. This instantiates R1-R3 and R5. (session-settled: user-approved — chosen over classifying temporary files: explicit submission and acknowledgment protect omission without guessing file semantics.)
- KTD2. Use HEAD-based isolated Git index and literal paths. Seal scope/inventory digests in the existing comparable ImplementationSubmission; finalization stages the sealed tree rather than polluted existing index or all workspace content. Governs R4.
- KTD3. Source capture accepts only acknowledged ignored remainder. Candidate allocation and structural gate keep strict clean-checkout validation. Checkpoint preservation remains a normal nonignored Git snapshot and can preserve work with ignored material present. Governs R4-R6.
- KTD4. Put one small pure submission descriptor beside Studio's existing validator/schema and consume it separately as worker guidance and supervisor evidence. Reuse genuinely shared definitions; `roleSubmissionSchema` is an allowlist, not a required-field list. Governs R7-R8. (session-settled: user-approved — chosen over recovery-marker coupling or cloned parser/Role schemas: always-needed rules must be available before worker preparation without extending recovery authority.)
- KTD5. Retain existing `SubmissionIssue`, `SubmissionProcessingResult`, `excludedInventoryCorrection` and selection/candidate owners. Distinguish `NotExist` from permission/I/O inventory failures with a small private-error guard; failed observation blocks acknowledgment and sealing. Governs R2, R4 and R9. (session-settled: user-approved — chosen over a supervisor inventory scan, Run nonce or content hash: the owner already validates current paths/kinds, while the sealed tree binds submitted contents.)

Implementation decision: finalization keeps its existing durable owner intent before source revalidation. Moving revalidation before the intent left a deterministic finalizer without a model checkpoint or an owner receipt for normal recovery; configured scoped Start could not recover that state. Git commit/capture still starts only after source validation. Changed sealed input therefore keeps the original owner recovery path, while model submission scope rejection carries no-start evidence and remains correctable. Checkpoint preservation validates both the original index and an interrupted pre-intent index copy before writing any retained snapshot. Its new-path inspection disables rename detection and applies current ignore rules, so force-staged ignored destinations or stale copies cannot enter the index parent. Already-bound owner intents and native receipts remain authoritative.

### High-Level Technical Design

Recovery decision: an authenticated submission no-start confirmation settles only that operation. An old immutable effect_unknown result still retains quarantined occupancy. The existing explicit Start/TaskCompletion owner path may continue the same WorkUnit, Session and workspace only after exact source/result confirmation, actual Studio accounting and continuation readiness, and independent effect checks. It atomically releases the original occupancy and appends typed checkpoint/accounting lineage; it does not rewrite history, relax generic resume, mint success or replace the work closure.

Review correction: a source without a seal-submission operation remains eligible for its existing owner-verified recovery path. A present submission operation with missing or stale no-start evidence remains blocked; absence of that evidence is not an operational no-start proof.

Current submission contract: budget preflight runs before worker preparation. The pure descriptor in `internal/studio/submission_contract.go` describes the current rules for `implementation_result` and `revised_artifact`; it does not duplicate the full parser or Role schema. Worker guidance uses the admitted worker output contract. Supervisor evidence selects the evaluated worker contract from frozen `Admission.Crew`, independently of the supervisor invocation's own `token_assessment` output and lack of Tools. The common `tokenObservationTx` includes the descriptor, including its full `Procedure`, before calculating Work, so cheap, detailed and grant-time checks agree. Procedure meaning changes must change Work without a separate field-only hash or duplicate rules prose. No manager, registry, ledger or second calculator is introduced.

Historical recovery proof: current contract supply never depends on proof or worker ContextView. Optional proof retains its existing exact-source authentication and bounded historical scope-field presence; missing proof is not invalid proof and does not suppress current rules. Do not widen FreshRecovery proof scope or search arbitrary ancestors to supply general guidance. The existing recovery projection recognizes only the authenticated historical Run after its accepted TaskCompletion receipt, settled effects and released occupancy. It does not accept the old output, expose private inventory, choose supervisor advice or grant budget. Current owner correction remains independent of historical proof. Saved provider/assessment request bytes and identity and frozen Crew are replayed unchanged; new observations and requests consume current rules.

Inventory and content identity: inventory digest binds ignored path/kind sets, selection digest binds submitted paths, and the sealed tree binds submitted contents. Identical ignored sets across Runs may have identical inventory digests. Acknowledgment does not prove semantic completeness. Path/kind changes at the same count invalidate acknowledgment; changes only to excluded contents leave inventory identity unchanged. Observation permission/I/O errors stop acknowledgment and sealing with a sanitized error; only `NotExist` is treated as absent. Finalization retains `ProspectiveTree` read-tree/write-tree equality; it need not invoke a same-named scope validator.

If the same-work continuation then exhausts ordinary retries solely on authenticated `recovery_required` token assessments, explicit Start/TaskCompletion may retain its checkpoint, Session/workspace and existing budget reference after current Crew/Studio, assessment/source and all effect/occupancy checks. Generic resume and resource ceiling failures remain unchanged; the next supervisor still decides before worker dispatch. This narrow owner route avoids a fresh Task, replacement workspace or manual budget grant. No runtime success or performance improvement is claimed by this design decision; focused fixtures and subsequent normal-path execution provide separate evidence.

Pre-correction boundary: the semantic continuation also requires Studio's detached current terminal-source fact, matching Flow's exact source Run, AgentRun, TokenAssessment and ManifestDigest. Studio reads the source terminal result, assessment and common invocation journal together, excluding only authenticated supervisory selection/operation lineage. Any current worker intent, including a settled invocation whose output was later cleared, removes this fact. Missing/malformed supervisory lineage is never worker-absence evidence. Step/cursor/assessment position and output absence do not authorize this path; post-worker supervisory stops retain their ordinary recovery policy.

```mermaid
flowchart TB
  O[Role output and explicit paths] --> V{Owner scope validation}
  V -->|missing paths or acknowledgment| C[Durable model correction]
  C --> O
  V -->|valid| S[Seal selected tree]
  S --> F[Receipt-based commit and capture]
  F --> G[Clean exact candidate gate and review]
```

### Recovery accounting found during live acceptance

The normal #434 run passed the former supervisor block, then an incomplete model response exposed an existing accounting defect: `tokenUsage` accepted the recorded retry-policy debit while the workflow contribution rejected the same account's unknown actual usage. The existing retry policy remains authoritative; no usage value or provider completion is invented.

Choose an atomic fold of the workflow's current account projections on ordinary Studio owner writes instead of subtracting a recomputed old contribution from cached totals. A guard-only edit would leave saved totals inconsistent. Reuse the existing contribution logic, prefer native accounts for duplicate identities, and derive preserved-source policy amounts only from exact authenticated source/native-head summaries. Each write visits current workflow accounts and, for preserved sources, decodes seals and searches their account/evidence entries and summary meters. This replaces the constant-size total update and costs more as retained evidence grows; no latency improvement is claimed. It removes the stale-delta dependency without a migration, new ledger or separate historical invocation query. Missing evidence, actual unknown usage, supervisor separation, strict caps and unresolved effects remain protected.

Preserve the established account-count coverage before any owner upsert so missing membership or totals cannot be hidden by a save. Apply all source-workflow observations for one target before folding its total; otherwise mixed old/new source projections would fail authentication inside the same observation.

Verify unknown usage with and without an authenticated retry debit, replacement of stale totals through normal checkpoint writes, repeated save/reopen, missing-account rejection, preserved-source authentication and a supervised loop that keeps its completed Tool receipt across an incomplete model attempt. The original failed stream was not retained beyond safe diagnostics; an unsupported error event before EOF does not prove whether later terminal/usage bytes existed. No provider lookup capability is implemented, so no external usage receipt is fabricated to complete this validation.

The supervised retry regression also exposed two adjacent consumers of the same disposition: failure admission rechecked the raw unknown response without authenticating the existing retry receipt, and call preparation reused an old ContextView when only Invocation.ID changed. Reuse `checkpointRetryRecord` for that exact prior dispatch while retaining independent usage/effect admission; bind new requests by complete immutable request identity instead of weakening context validation. Prepared replay stays unchanged. These are fixes to the existing retry contract, not permission to retry arbitrary unknown effects.

### Assumptions

The existing trusted-local server can be queried using its configured exact Origin. Runtime update depends on current process permissions; permission failure is reported without creating a duplicate server or changing security.

## Implementation Units

### U1. Submission, seal and capture contract

- Files: `internal/studio/loop_protocol.go`, `internal/studio/submission_processing.go`, `internal/studio/submission_scope.go`, `internal/studio/tool_processing_turn.go`, `internal/studio/loop_checkpoint_turn.go`, `internal/studio/implementation_submission.go`, `internal/studio/implementation_commit.go`, `internal/studio/implementation_git.go`, `internal/studio/submission_scope_test.go` and `internal/studio/submission_inventory_test.go`.
- Approach: KTD1-KTD3 and KTD5; reuse workspace path validation, ownership receipts, lease and correction persistence. Preserve fixed comparable receipt identity.
- Execution note: First reproduce old ignored rejection with focused tests, then change the full chain.
- Test scenarios: ignored cache remains intact; missing new paths corrected; required ignored source requires workspace correction; stale acknowledgment corrected; traversal/pathspec/symlink/hidden index rejected; staged ignored secret not silently captured; retries/reopen preserve exact effects; polluted source cannot be gate input. Same-count ignored path/kind changes invalidate acknowledgment; excluded content-only changes keep the inventory digest; selected content changes are caught by sealed-tree verification. `NotExist` remains distinguishable from permission/I/O failures, which disclose no sensitive path or OS error and prevent sealing.

### U2. Bridge effect classification and Role/docs integration

- Depends on U1.
- Files: internal/bridge/development_model.go and related submission/effect recovery tests, roles/implementer/agent.md, roles/fixer/agent.md, docs/execution-recovery-contract.md, docs/inbox/immutable-git-artifacts-need-reachability-and-real-object-reads.md.
- Approach: Reject correctable scope before Git reservation; retain unknown child distinction and sealed-tree finalization.
- Test scenarios: actual model receives correction and continues; stopped output/checkpoint does not require completed scope; pre-effect scope error is not permanent unknown; actual uncertain Git effect remains unknown; final candidate workflow stays exact.

### U4. Shared current contract and supervisor observations

- Depends on U1 and U2.
- Requirements: R7-R9; implement KTD4-KTD5.
- Files: `internal/studio/submission_contract.go`, `internal/studio/submission_recovery_context.go`, `internal/studio/token_observation.go`, `internal/studio/token_submission_recovery.go`, `internal/studio/submission_contract_windows_test.go`, `internal/studio/submission_recovery_context_windows_test.go` and `internal/studio/token_submission_recovery_windows_test.go`.
- Approach: Remove current-rule ownership from the optional recovery projection; reuse existing request preparation and token observation owners. Remove superseded duplicated rules instead of retaining parallel contracts.
- Test scenarios: new worker and supervisor requests receive the same applicable descriptor without recovery marker or ContextView; fresh WorkUnit still receives current rules; absent proof works and malformed/stale present proof is rejected by its existing authentication. Frozen target Crew selects implementation/fix rules despite supervisor `token_assessment` output; ordinary Reviewer and stop keep their restrictions. Full Procedure changes alter Work consistently at cheap/detailed/grant checks; saved provider/assessment requests and Crew replay unchanged. Old proof cannot bypass current correction, scope or tree checks.

### U3. Exact candidate and live recovery validation

- Depends on U1, U2 and U4.
- Approach: Simplify changed code, independent review, fresh clean candidate verification, then approved existing runtime update/recovery commands for the same #434 task.
- Test scenarios: final candidate hard/blocking 0; related Go/web tests; same #434 provenance and excluded material preserved; live submission, seal/capture, Gate and Review observed for the same candidate. A precise owner/access blocker is evidence of incomplete acceptance, not a passing scenario.

## Verification Contract

Use the normal product API/UX to re-observe the retained #434 task and its first blocked boundary before broad validation. Use focused Studio and Bridge Go regressions, related web contract checks, and a newly built Windows `cmd/structurecheck` on the exact candidate. Check file/function limits and remove unnecessary duplication in the existing candidate. Preserve stdout JSON, stderr, command exit and candidate identity under the original repository's `.theora/scratch/issue-456-submission-scope`. Distinguish baseline failures, new regressions and unrun checks; do not claim a whole-suite pass from focused tests. Independent review and live acceptance evidence belong to [Draft PR #457](https://github.com/almightie0214/igor-theora/pull/457). Read actual normal API receipts for #434; fixture success does not substitute live acceptance.

## Definition of Done

R1-R9 are implemented and regression-tested on the exact candidate, with simplification, structure gate and independent review. The retained #434 task has resumed through normal owner commands, and actual submission, seal/capture, Gate and Review of the same candidate have been observed. A blocker leaves this acceptance incomplete and must be reported with its exact owner/access boundary; it is not an alternative success condition. Design agreement and this plan do not establish implementation or runtime PASS. Keep PR #457 Draft/not-ready and do not merge or close issues. Report final files/commit, tests, review, #434 receipts and remaining blockers without reusing an earlier candidate's validation.
