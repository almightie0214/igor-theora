---
title: Owner State and Log Layout - Plan
type: fix
date: 2026-09-23
artifact_contract: ce-unified-plan/v1
artifact_readiness: implementation-ready
product_contract_source: ce-plan-bootstrap
execution: code
---

# Owner State and Log Layout - Plan

## Goal Capsule

- **Objective:** Operators see one consistent current Task state across project totals, cards, and detail, and reach chronological model and Tool activity before recovery evidence.
- **Means:** Keep current lifecycle presentation on the Flow Task-list snapshot, separate execution interruption evidence from lifecycle state, and move full briefing and operation evidence behind native disclosures after the log reader (KTD1–KTD3).
- **Authority:** GitHub issue #330 defines behavior and scope; `docs/ui-design.md` defines operating UI interaction; owner projections remain the only source of lifecycle and recovery facts.
- **Execution profile:** Frontend presentation and focused documentation/tests first. Change backend projections only if implementation proves a required owner field is absent.
- **Stop conditions:** Stop rather than infer when the current lifecycle snapshot is unavailable, when owner identity/revision cannot be matched, or when the change would enter #379–#382 scope.
- **Tail ownership:** The implementing run owns focused browser evidence, independent review, the fresh structure gate, PR checks, and merge.

---

## Product Contract

### Summary

Fix the operating UI so current lifecycle counts and Task status come from one Flow snapshot, while recovery evidence remains clearly historical or unavailable. Make the chronological model and Tool log the main content of the work-log tab, collapse long owner evidence by default, and remove copy that repeats the current selection or dependency context.

### Problem Frame

The shell currently computes project metrics from `/api/flow/tasks/query`, while Task cards and detail can replace that lifecycle with a separately timed `/api/execution/query` briefing state. Operators can therefore see zero running Tasks in the header while a card appears active, or see an old interruption as the current state. The work-log tab also expands recovery briefing and operation protection before the model and Tool timeline, delaying the information users opened the tab to read.

### Requirements

**Current lifecycle and totals**

- R1. The project summary, Task cards, and Task detail use the same `/api/flow/tasks/query` snapshot for current Task lifecycle.
- R2. The summary labels its scope and displays independent total, running, and completed counts without presenting the total as a completion fraction.
- R3. Execution briefings may add interruption, owner, next-action, and freshness evidence, but historical or separately observed evidence does not replace the current Flow lifecycle.
- R4. A failed, stale, missing, or identity-mismatched execution observation is shown as unavailable evidence and is not combined with a prior observation to synthesize a current state.

**Work-log presentation**

- R5. The work-log tab places chronological model messages and Tool activity in the primary region before full briefing and operation evidence.
- R6. A concise current blocker, owner, and required action may precede the evidence disclosures only when it comes from a matching current briefing; full workspace, budget, checkpoint, source, revision, and operation evidence remains available in collapsed detail.
- R7. A rendered log entry and the empty-log notice are mutually exclusive, while automatic refresh, attempt filtering, output expansion, read position, and bottom-follow behavior remain unchanged.

**Copy and identification**

- R8. Remove the listed repeated page description, selection heading, dependency footer, and duplicate endpoint/dependency legend copy.
- R9. After copy removal, endpoint selection, dependency relationships, execution targets, current state, and errors remain identifiable with text and icons at desktop and 320px widths.

### Acceptance Examples

- AE1. Covers R1–R3. Given seven Tasks with two active and three succeeded in one Flow list snapshot, the header reads `전체 7개 · 진행 중 2개 · 완료 3개`, the matching cards and detail use those lifecycle values, and no `7/7` progress-like label appears.
- AE2. Covers R3–R4. Given an active Task and a matching briefing containing a prior interruption, the card remains `진행 중` and exposes the interruption as evidence rather than relabeling the Task `중단 · 확인 필요`.
- AE3. Covers R4. Given a fresh Task-list snapshot and a failed or revision-mismatched execution query, the lifecycle remains tied to the list snapshot and recovery evidence is marked unavailable without reusing the earlier briefing as current.
- AE4. Covers R5–R7. Given at least one model or Tool event, the log reader appears before collapsed evidence and `아직 작업 로그가 없습니다` is hidden; filtering and polling preserve the same reader DOM, expansion state, position, and follow mode.
- AE5. Covers R8–R9. Given desktop and 320px layouts after the duplicate copy is removed, a keyboard or touch user can still identify and change endpoints, read direct predecessors, distinguish state and errors, and find the execution target.

### Scope Boundaries

#### Deferred to Follow-Up Work

- #379 owns Task-to-Execution-Node navigation, scope-bar changes, and viewport gestures.
- #380 owns Project, Task, and Node stop commands and effect settlement.
- #381 owns human-readable Goal and Task key contracts.
- #382 owns semantic round, workflow attempt, Node retry, duration, and usage projection changes.
- #258 owns broad `mountTasks` and CSS decomposition; this fix does not wait on that refactor.

#### Outside This Change

- No lifecycle writer, scheduler, scope approval, or recovery authority moves into the browser.
- No compatibility branch, historical data correction, new dependency, or new backend aggregate is added unless the current owner APIs lack evidence required by R1–R7.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Flow list lifecycle stays authoritative and is refreshed while the workspace is active.** `taskStatus` keeps `goal.Tasks[task]` as its lifecycle and treats matching briefings as explanatory evidence. A background list refresh advances the shared lifecycle snapshot; failure retains it only with stale freshness. This fixes every graph, list, detail, recovery-link, and edge consumer at their shared seam instead of adding guards to each caller. Governs R1, R3, R4.
- KTD2. **Summary counts are explicit projections of the same list snapshot.** `renderOverview` computes total, active, and succeeded independently and publishes scope-specific labels; filters change navigation selection but not project totals. Governs R1, R2.
- KTD3. **The existing log reader remains intact.** `run-detail.js` changes region order and wraps evidence in native closed disclosures; `run-progress.js` retains chronology, polling, DOM identity, expansion, position, and follow ownership. Governs R5–R7.
- KTD4. **Copy is deleted at its current presentation owners.** Accessible names and state/dependency text already carried by controls and rows remain; no replacement help framework or preference is introduced. Governs R8, R9.

### High-Level Technical Design

```mermaid
flowchart TB
  A[Flow Task-list snapshot] --> B[Project counts]
  A --> C[Task lifecycle on cards and detail]
  D[Execution projection] --> E[Interruption and freshness evidence]
  E --> C
  F[Studio event and log pages] --> G[Chronological log reader]
  E --> H[Collapsed briefing and operation details]
  G --> I[Work-log primary region]
  H --> I
```

The arrows describe presentation ownership. Execution evidence augments the lifecycle label but does not write or replace it, and evidence disclosures do not own the chronological reader.

### Assumptions

- The current Flow Task-list projection is sufficient to identify total, active, and succeeded Tasks for the selected Project, and can be refreshed without adding a new aggregate endpoint.
- A matching execution projection can supply interruption and freshness evidence without being treated as the current Task lifecycle.
- Existing checkbox names, Task-row predecessor text, graph selection markers, and error/status regions satisfy identification after decorative copy is removed; browser tests will prove this rather than adding new help text pre-emptively.

### Sequencing

Implement the shared lifecycle/count contract first so browser fixtures have one state model. Then change log composition without rebuilding the reader. Remove duplicate copy and update documentation after the retained accessibility signals are verified.

---

## Implementation Units

### U1. Unify current Task state and explicit project counts

- **Goal:** Make the header, cards, and detail show the same current lifecycle and separate recovery evidence from that lifecycle.
- **Requirements:** R1–R4; AE1–AE3.
- **Dependencies:** None.
- **Files:** `web/task-graph-model.js`, `web/task-graph.js`, `web/shell.js`, `web/tasks.js`, `web/tasks-model.js`, `web/run-detail-model.js`, `web/run-detail.js`, `web/test-task-status.mjs`, `web/test-tasks.mjs`, `web/test-run-detail.mjs`, `web/test-workspace-browser.mjs`, and, only if the browser fixture exposes a narrower owner contract gap, the directly owning projection test.
- **Approach:**
  1. Change the shared status model so `goal.Tasks[task]` remains the current state and matching briefings contribute interruption text, recovery surfaces, and explicit observation status only.
  2. Refresh the Flow Task-list snapshot in the background while the connected workspace is active. Keep the prior snapshot current only while the request is in flight; mark it stale on failure and fence overlapping responses.
  3. Preserve execution generation/request fencing and clear a failed Goal observation rather than retaining it as current evidence.
  4. On Task-detail execution failure, stale owner status, or Graph identity/revision mismatch, suppress retained briefing and operation evidence behind an unavailable status while preserving cached chronological logs and local reader state.
  5. Replace ambiguous metric and progress copy with Project scope plus independent total, active, and succeeded counts from the list snapshot.
  6. Keep Goal filters presentation-only and avoid a new project-wide controller or backend projection.
- **Execution note:** Add the mixed-state and historical-interruption regressions before changing the shared status seam.
- **Patterns to follow:** `ownerProjectionStatus` for failed/stale parts; `taskGraphView.observe` for generation fencing; `renderOverview` for shell-only metrics.
- **Test scenarios:**
  - Covers AE1. Render seven Tasks with two active and three succeeded, then assert the explicit counts, matching card/detail state, and absence of completion-like `7/7` copy.
  - Covers AE2. Pair an active list Task with a briefing that carries a prior interruption and assert the lifecycle remains active while the evidence text remains available.
  - Covers AE3. Exercise query failure, stale status, Graph revision mismatch, and a late prior-generation response in both Task cards and Task detail; assert none replaces current list lifecycle or leaves retained briefing/operation evidence presented as current.
  - Drive a Task transition outside a local UI mutation and assert the background Flow-list refresh updates header, cards, and detail together; then fail the next refresh and assert the retained snapshot is labeled stale.
  - Change the Goal filter and assert Project totals do not become filtered totals.
- **Verification:** Model tests prove the status contract, and the real browser fixture proves one refresh generation cannot display conflicting lifecycle labels.

### U2. Put chronological logs first and collapse full owner evidence

- **Goal:** Make model and Tool activity the first work-log content while retaining concise recovery guidance and all backend evidence.
- **Requirements:** R5–R7; AE4.
- **Dependencies:** U1.
- **Files:** `web/run-detail.js`, `web/run-evidence.js`, `web/run-progress.js` only if the empty-state invariant needs a focused correction, `web/shell.css` only for the retained layout, `web/test-run-browser.mjs`, `web/test-run-reader-browser.mjs`, `web/test-log-layout-browser.mjs`, `web/test-run-detail.mjs`.
- **Approach:**
  1. Move the existing `[data-panel]` log reader ahead of full briefing and operation sections without changing its mount key or refresh ownership.
  2. Derive a compact current briefing line for blocker, owner, and next action only from the selected current attempt.
  3. Place full briefing and operation rendering inside native disclosures with clear accessible summaries. Start them closed for a new attempt selection, then preserve their open state and focused summary across polling updates for that selection.
  4. Keep the existing empty-node toggle tied to rendered entries and preserve all reader state contracts.
- **Patterns to follow:** Native `<details>` disclosure already used in the UI; `createProgressView` remains the only owner of log DOM and reader state.
- **Test scenarios:**
  - Covers AE4. Assert DOM order is compact current guidance, chronological reader, then closed briefing/operation details.
  - With one model or Tool event, assert the empty notice is hidden; with briefing evidence but no event, assert the true empty notice remains.
  - Switch attempt filters and receive polling updates while an output is expanded and the user is scrolled back; assert filter, DOM identity, expansion, position, and follow mode remain.
  - Expand briefing or operation evidence, focus its summary, and receive a changed owner projection; assert the disclosure and focus remain for the same attempt, then switch attempts and assert the new disclosure starts closed.
  - Render long evidence at desktop and 320px; assert disclosures stay closed initially, accessible, and within the panel width.
- **Verification:** Focused model/browser tests show log-first ordering and no regression in continuous reading behavior.

### U3. Remove duplicate copy and align UI documentation

- **Goal:** Delete redundant headings and guidance while preserving endpoint, dependency, target, state, and error identification.
- **Requirements:** R8, R9; AE5.
- **Dependencies:** U1, U2.
- **Files:** `web/shell.js`, `web/tasks.js`, `web/task-graph.js`, `web/test-workspace-browser.mjs`, `web/test-graph-browser.mjs`, `web/test-run-browser.mjs`, `docs/ui-design.md`, `web/README.md`.
- **Approach:**
  1. Remove the page tagline, selection-help title/body, dependency footer, and repeated graph legend phrases named by #330.
  2. Retain accessible endpoint names, selected-state text, target presentation, and status/error regions. Show the existing predecessor, successor, and parallel relation labels on the relevant Graph cards instead of relying on the removed legend or color alone.
  3. Update both UI documents to state the single lifecycle/count source, explicit metric wording, log-first order, and collapsed evidence placement.
- **Patterns to follow:** Existing control-level `aria-label`, visible Task-row dependency text, and icon-plus-text state presentation.
- **Test scenarios:**
  - Covers AE5. Assert removed strings are absent while endpoint controls, predecessor names, selected state, current lifecycle, and errors still have visible or accessible text; assert selected-Task Graph relations have visible predecessor, successor, and parallel labels.
  - Exercise keyboard endpoint selection and Task detail entry after help-copy removal.
  - Capture desktop and 320px states for the mixed Task summary and log-first detail, and assert no horizontal overflow.
- **Verification:** Browser evidence confirms the leaner UI remains operable without color-only meaning, and both documents describe the rendered contract.

---

## Verification Contract

| Gate | Scope | Done signal |
| --- | --- | --- |
| Focused model checks | `node --test web/test-task-status.mjs web/test-run-detail.mjs` | Lifecycle/evidence separation, projection failure, log selection, and identity fences pass. |
| Focused browser checks | The affected workspace, graph, run-detail, reader, and log-layout browser cases through the repository browser harness | Mixed counts, card/detail agreement, log-first disclosure, true empty state, retained reader behavior, keyboard access, desktop, and 320px pass with screenshots in `.theora/scratch/issue-330/`. |
| Web package check | `npm run check` from `web` | JavaScript syntax and focused non-browser regressions pass. |
| Browser suite | `npm test` from `web`, only when the focused cases use or affect the combined shell harness | Combined browser regression passes within the user-approved split or 40-minute timeout. |
| Structural gate | Freshly build `./cmd/structurecheck` into `.theora/scratch/issue-330/`, then run that exact binary with `-root .` | Exit 0 with no hard or blocking violation; JSON stdout and diagnostic stderr are retained. |
| Diff hygiene and review | `git diff --check` plus independent `ce-code-review` on the final tree | No whitespace defects and no actionable blocking finding. |

The full Go suite is not required for a frontend-only result. Run focused owner/backend tests if implementation changes an owner projection; run the full suite only when the change or a focused failure expands the risk, using a 40-minute timeout or split packages.

---

## Definition of Done

- U1 is complete when one Flow list snapshot drives current header/card/detail lifecycle, explicit total/running/completed counts are covered, and stale or historical execution evidence cannot override it.
- U2 is complete when chronological logs are primary, full evidence is collapsed but available, and all continuous-reader behaviors remain covered.
- U3 is complete when the named duplicate copy is absent, retained identification works at desktop and 320px, and `docs/ui-design.md` and `web/README.md` agree with source.
- Focused checks, applicable browser coverage, the fresh structure gate, diff hygiene, and independent review pass on the final tree.
- No compatibility layer, speculative abstraction, new dependency, abandoned experiment, generated browser profile, or scratch artifact remains in tracked source.
