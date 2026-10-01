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
- Authority: GitHub issue #456 and the user-approved direction carried from #434.
- Means: Extend the existing Role submission and correction contract, keeping Studio the workspace/Git writer and Flow the lifecycle writer.
- Stop conditions: Preserve uncertain effects, stale leases, private material and existing #434 state. Do not merge or close either issue.

## Product Contract

### Problem Frame

Seal and capture reject all ignored material. A precondition rejection after the model terminal is also recorded as an unknown Git effect, unnecessarily parking completed work.

### Requirements

- R1. A successful implementation names its submitted change paths. Every normal tracked/untracked change is covered, so omission is corrected before terminal acceptance.
- R2. Ignored material requires acknowledgment of the observed excluded inventory. Disclosure is bounded metadata and an opaque digest; content and sensitive raw paths never enter public DTOs, logs or implementation artifacts.
- R3. Required ignored source is corrected through the workspace's current ignore/source rules before submission. No classifier or automatic forced staging is introduced.
- R4. The selected tree, immutable Git retention, parent identity and exact downstream candidate gate/review remain authoritative. Original workspace tests alone are not final acceptance.
- R5. Invalid scope uses durable normal model correction before Git effects. Actual interrupted Git effects retain receipt-based reconciliation and idempotency.
- R6. Preserve the same #434 Task, Session, workspace, checkpoint recovery and excluded material; resume only through existing owner commands.

### Scope Boundaries

No #434 quota implementation, new runner, compatibility schema, temporary-file classifier, OS security change, credential change, deletion, reset/clean, or external shipping, merge or close of this #456 candidate. The explicitly authorized #434 integration into its existing local bare target remains part of normal Flow gate/review execution; that authorization does not extend to other external publishing or repository operations.

## Planning Contract

- KTD1. Extend LoopOutput with a submitted-path scope and opaque excluded-inventory acknowledgment, validated in consumePlannedTurn with existing submission_processing correction. This instantiates R1-R3 and R5. (session-settled: user-approved — chosen over classifying temporary files: explicit submission and acknowledgment protect omission without guessing file semantics.)
- KTD2. Use HEAD-based isolated Git index and literal paths. Seal scope/inventory digests in the existing comparable ImplementationSubmission; finalization stages the sealed tree rather than polluted existing index or all workspace content. Governs R4.
- KTD3. Source capture accepts only acknowledged ignored remainder. Candidate allocation and structural gate keep strict clean-checkout validation. Checkpoint preservation remains a normal nonignored Git snapshot and can preserve work with ignored material present. Governs R4-R6.

Implementation decision: finalization keeps its existing durable owner intent before source revalidation. Moving revalidation before the intent left a deterministic finalizer without a model checkpoint or an owner receipt for normal recovery; configured scoped Start could not recover that state. Git commit/capture still starts only after source validation. Changed sealed input therefore keeps the original owner recovery path, while model submission scope rejection carries no-start evidence and remains correctable. Checkpoint preservation validates both the original index and an interrupted pre-intent index copy before writing any retained snapshot. Its new-path inspection disables rename detection and applies current ignore rules, so force-staged ignored destinations or stale copies cannot enter the index parent. Already-bound owner intents and native receipts remain authoritative.

### High-Level Technical Design

Recovery decision: an authenticated submission no-start confirmation settles only that operation. An old immutable effect_unknown result still retains quarantined occupancy. The existing explicit Start/TaskCompletion owner path may continue the same WorkUnit, Session and workspace only after exact source/result confirmation, actual Studio accounting and continuation readiness, and independent effect checks. It atomically releases the original occupancy and appends typed checkpoint/accounting lineage; it does not rewrite history, relax generic resume, mint success or replace the work closure.

Review correction: a source without a seal-submission operation remains eligible for its existing owner-verified recovery path. A present submission operation with missing or stale no-start evidence remains blocked; absence of that evidence is not an operational no-start proof.

Supervisor recovery decision: budget preflight runs before the worker can correct a retained terminal submission. Project the accepted exact no-start continuation and current compiled submission rules into the existing admission and supervisor Work digest, including bounded historical scope-field presence and normal owner correction availability. This supplies current facts without choosing supervisor advice, accepting the old output, exposing private ignored inventory, or granting budget. The existing recovery projection recognizes only the authenticated historical Run after its accepted TaskCompletion receipt, settled effects and released occupancy; this replaces private snapshot exceptions so ordinary downstream development and gate observation share one owner interpretation. Independent history remains protected and raw results remain immutable.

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

### Assumptions

The existing trusted-local server can be queried using its configured exact Origin. Runtime update depends on current process permissions; permission failure is reported without creating a duplicate server or changing security.

## Implementation Units

### U1. Submission, seal and capture contract

- Files: internal/studio/loop_protocol.go, submission_processing.go, tool_processing_turn.go, loop_checkpoint_turn.go, implementation_submission.go, implementation_commit.go, implementation_git.go and focused submission/commit/capture tests.
- Approach: KTD1-KTD3; reuse workspace path validation, ownership receipts, lease and correction persistence. Preserve fixed comparable receipt identity.
- Execution note: First reproduce old ignored rejection with focused tests, then change the full chain.
- Test scenarios: ignored cache remains intact; missing new paths corrected; required ignored source requires workspace correction; stale ack corrected; traversal/pathspec/symlink/hidden index rejected; staged ignored secret not silently captured; retries/reopen preserve exact effects; polluted source cannot be gate input.

### U2. Bridge effect classification and Role/docs integration

- Depends on U1.
- Files: internal/bridge/development_model.go and related submission/effect recovery tests, roles/implementer/agent.md, roles/fixer/agent.md, docs/execution-recovery-contract.md, docs/inbox/immutable-git-artifacts-need-reachability-and-real-object-reads.md.
- Approach: Reject correctable scope before Git reservation; retain unknown child distinction and sealed-tree finalization.
- Test scenarios: actual model receives correction and continues; stopped output/checkpoint does not require completed scope; pre-effect scope error is not permanent unknown; actual uncertain Git effect remains unknown; final candidate workflow stays exact.

### U3. Exact candidate and live recovery validation

- Depends on U1 and U2.
- Approach: Simplify changed code, independent review, fresh clean candidate verification, then approved existing runtime update/recovery commands for the same #434 task.
- Test scenarios: final candidate hard/blocking 0; related Go/web tests; same #434 provenance and excluded material preserved; seal/capture/gate/review observed or precise owner/access blocker recorded.

## Verification Contract

Use focused Studio and Bridge Go tests, related web contract checks, and a freshly built cmd/structurecheck on the exact clean candidate. Preserve stdout JSON, stderr, command exit and candidate identity under the original repository's .theora/scratch/issue-456-submission-scope. Read actual normal API receipts for #434; fixture success does not substitute live acceptance.

## Definition of Done

R1-R5 are implemented and regression-tested on the exact candidate, with independent review and structure gate. R6 has observed normal-flow evidence or a precise blocker. Report final files/commit, tests, review, #434 receipts and remaining blockers without merging, closing or claiming unrun validation.
