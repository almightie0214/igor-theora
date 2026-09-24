---
title: Project Goal Task Workspace - Plan
type: feat
date: 2026-09-24
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Project Goal Task Workspace - Plan

## Goal Capsule

- **Objective:** A user can move from the current Project to a Goal and Task, understand that Task's content and current work without reading internal execution machinery, and start work from the object being viewed.
- **Means:** Recompose the existing shell, owner projections, scope controller, and continuous log reader instead of adding lifecycle state or a second log pipeline. (KTD1, KTD2, KTD3)
- **Authority:** GitHub issue #379 and the user-settled #380 placeholder decision govern product behavior; `README.md`, `docs/`, current owner APIs, and `AGENTS.md` govern implementation.
- **Execution profile:** Implement and verify only diff-related JavaScript, browser slices, documentation, and the structural gate. Do not run the full suite.
- **Stop conditions:** Stop if the UI would need to infer missing owner state, mutate on navigation, or connect stop controls before #380 supplies an authoritative command and receipt.
- **Shipping owner:** The implementing Codex run completes review, PR, CI, merge, and issue close-out.

---

## Product Contract

### Summary

Replace the execution-scope-centered workspace with Project → Goal → Task navigation, a two-tab Task reader, compact user-facing progress, and one chronological formatted log. Place start controls beside their Project, Goal, or Task target. Show stop controls as explicitly deferred placeholders until #380 provides the command contract.

### Problem Frame

The current workspace exposes scope selection, execution evidence, protected resources, NodeRun details, and attempt filtering before the user can answer basic questions: which Goal am I viewing, which Task should I open, what is it doing, and what has happened so far. Existing owner projections already contain the Task dependencies, lifecycle state, stage/round metadata, and public log records needed for a simpler reader.

### Requirements

**Navigation and reading context**

- R1. The current Project leads to its Goal list, the selected Goal leads to a Task dependency graph by default, and the user can switch that Goal to a Task list.
- R2. Opening another Task updates the selection while keeping Project and Goal context, view mode, and each Task's detail tab and log reading position available for restoration.
- R3. Navigation and selection are read-only until the user invokes an explicit execution action.
- R4. The Task graph shows Task-to-Task dependencies only and does not mix in internal execution stages.

**Task detail and progress**

- R5. Task detail has exactly two user tabs: `개요` for the Task specification and `진척` for compact progress above the work log.
- R6. Compact progress uses user-facing implementation, verification, review, correction, and integration stages while preserving concurrent active stages and unknown, waiting, stopped, failed, and completed owner states.
- R7. Repeated review and correction reuse one stage label; activating either label opens a round picker even when one round exists, while other recorded stages jump directly to their first log record.
- R8. Stage navigation moves within the complete current-work log and never filters out another recorded section.

**Formatted work log**

- R9. The log keeps owner chronology and groups consecutive records by actual speaker, role, stage, and round without importing Auto Relay's parser, schema, or lifecycle.
- R10. The reader shows an aligned time column, speaker and role cues beyond color, readable Markdown, indented Tool action/target/result rows, expandable long output, and distinct errors.
- R11. The sticky reader header follows the section currently being read rather than the latest running agent.
- R12. Refresh preserves expanded output and manual scroll position; new records auto-follow only when the user is already at the bottom and otherwise expose an unread action.
- R13. Narrow viewports reduce indentation and secondary columns before sacrificing log content or Task navigation.

**Execution controls and removed management UI**

- R14. Project, selected Goal, and selected Task each expose a start action backed by the existing scope preview and approval owner path for that exact target.
- R15. A waiting target shows only `실행`; an active target shows only disabled `정지` and `긴급정지` placeholders with concise #380 guidance.
- R16. Placeholder stop controls make no API request and never reuse Project pause or Task wake as stop behavior.
- R17. The normal workspace removes the large execution-scope panel, endpoint draft controls, execution-evidence details, protected-resource panels, NodeRun identifiers, and attempt/history filtering.
- R18. Failures that require user action remain as short owner-backed guidance without restoring the removed management panels.

### Key Decisions

- **Defer stop command wiring to #380.** (session-settled: user-directed — chosen over blocking #379 on the missing stop backend: the user requested buttons now and connection in #380) Governs R15, R16.
- **Keep one full current-work log.** Stage and round controls navigate rather than filter. Governs R7–R12.
- **Keep the user surface separate from execution diagnostics.** Owner records remain intact, but the normal workspace does not expose management evidence. Governs R17, R18.

### Acceptance Examples

- AE1. Covers R1–R4. Given a connected Project with two Goals, selecting a Goal shows only its Tasks in graph mode; changing Goal closes a selected Task outside the new Goal while preserving its reading state, and switching to list or opening a Task performs no mutation request.
- AE2. Covers R5–R8. Given implementation, two review rounds, one correction round, and integration records, the progress strip stays bounded; review/correction open their round pickers and every choice scrolls within the unchanged full log.
- AE3. Covers R9–R13. Given mixed agent messages, Tool calls, errors, and newly appended records, the reader groups and formats them in timestamp order; scrolling up prevents forced follow and keeps the visible section header accurate.
- AE4. Covers R14–R16. Given waiting Project, Goal, and Task targets, each start action submits its exact existing scope selection; given an active target, only disabled stop placeholders appear and clicking them sends nothing.
- AE5. Covers R17, R18. Given owner interruption guidance, the user sees its short next action without scope, resource-protection, NodeRun, revision, or lineage panels.

### Scope Boundaries

#### Deferred to Follow-Up Work

- #380 connects Project, Goal, and Task stop/emergency-stop commands, receipts, settlement states, and enabled-button transitions.
- #394 decides whether Task Run replaces or reshapes the current internal execution model.
- #382 owns persisted NodeRun time and token aggregation.

#### Outside this product change

- Past Task-run, Graph-revision, semantic-lineage, or arbitrary retry-history exploration.
- A new developer-admin screen, Project catalog API, log schema, speaker-prefix parser, or UI-owned lifecycle.
- Backend deletion of execution evidence that the user workspace no longer renders.

### Sources

- GitHub issue #379: product behavior and acceptance contract.
- `web/shell.js`, `web/tasks.js`, `web/task-graph.js`, `web/task-list.js`: current Project, Goal, Task, and detail navigation.
- `web/scope-model.js`: current preview, approval, CAS, receipt, and replay behavior.
- `web/run-detail.js`, `web/run-overview.js`, `web/run-progress.js`, `web/log-presentation.js`: current Task detail and continuous log reader.
- `internal/flow/execution_query.go`, `internal/studio/run_log_page.go`: owner stage, round, executor, event, and log evidence.
- Auto Relay `RichLogRenderer.svelte`, `livelog.ts`, and `theme-primitives.css`: visual reference only.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Reuse the current shell and recovery stores.** `shell.js` remains the three-region layout owner and `tasks.js` remains the Goal/view/search/scroll state owner; no parallel navigation store is added.
- KTD2. **Share one `ScopeController` across compact start controls.** Project, Goal, and Task actions set the existing selection before preview/approval, preserving command identity, revision checks, and exact replay. Starting freezes the initiating target and selection and locks every compact start control until that request resolves.
- KTD3. **Keep one owner-backed log pipeline.** `RunOverview` supplies events from the selected Task's current execution Graph ID and revision in owner chronology and enriches them with stage/round metadata; `run-progress.js` owns stable DOM, anchors, follow mode, unread state, and sticky read context. Regrouping preserves the first visible record identity and its viewport offset when an earlier event arrives late.
- KTD4. **Render disabled stop placeholders without handlers.** (session-settled: user-directed — chosen over wiring pause/wake or postponing the whole UI: those current commands do not mean stop) Implements R15, R16.
- KTD5. **Derive progress and navigation from owner state, not log text.** Task lifecycle/frontier data drives stage states; Run history and public event timestamps provide navigable stage/round starts. Use one mapping for progress and anchors:
  - `input`, `implement`, and `finalize_implementation` → implementation.
  - `prepare_integration` and `structural_gate` → verification.
  - `review` and review triage → review.
  - `fix` → correction.
  - `publish_integration` → integration.
  - Unknown stages → an explicit unknown state, never inferred completion.
- KTD6. **Reuse safe rich-text and Tool rendering.** Extend `log-presentation.js` and current CSS; do not add a dependency or copy Auto Relay parsing behavior.

### High-Level Technical Design

```mermaid
flowchart TB
  Project[Current Project] --> Goal[Selected Goal]
  Goal --> TaskView[Task graph or list]
  TaskView --> Task[Selected Task]
  Task --> Overview[Overview tab]
  Task --> Progress[Progress tab]
  Owners[Flow and Studio owner projections] --> TaskView
  Owners --> Progress
  Progress --> Stages[Compact user stages]
  Progress --> Log[Complete chronological log]
  Stages -->|scroll only| Log
```

```mermaid
flowchart TB
  Target[Project, Goal, or Task] --> Observed{Owner-observed state}
  Observed -->|waiting| Start[Start]
  Start --> Preview[Scope preview]
  Preview --> Approve[Scope approval with revisions]
  Observed -->|active| Stop[Disabled stop placeholders]
  Stop --> Deferred[#380 connection guidance]
  Observed -->|stale or unknown| Refresh[Short observation guidance]
```

### Assumptions

- The connected Project remains the Project selection mechanism because the current product has no Project catalog API.
- Terminal targets expose no fabricated restart action; the existing owner preview decides whether a later start is admissible.
- The current Task specification body is the `개요` source; no new design-content API is introduced.

### Sequencing

1. Simplify navigation and rehost shared execution controls before changing detail layout.
2. Make the full-log model expose stage/round anchors before adding progress navigation.
3. Apply grouped log presentation and responsive CSS without replacing the proven reader lifecycle.
4. Update design authorities and run only the focused checks named below.

---

## Implementation Units

### U1. Recompose Project, Goal, and Task navigation

- **Goal:** Make the selected Goal the stable context for its Task graph/list and remove endpoint/scope selection from navigation.
- **Requirements:** R1–R4, R17.
- **Dependencies:** None.
- **Files:** `web/shell.js`, `web/tasks.js`, `web/task-graph.js`, `web/task-list.js`, `web/shell.css`, `web/panels.css`, `web/test-workspace-browser.mjs`, `web/test-graph-browser.mjs`, `web/test-task-browser.mjs`, `web/test-task-graph.mjs`.
- **Approach:** Reuse the current Goal filter, sidebar buttons, graph viewport, Task detail binding, focus restoration, and recovery stores. Remove endpoint checkboxes, draft summaries, relation-to-endpoint markings, and the large scope-bar mount while retaining Task dependency edges. When Goal selection moves outside the open Task, close its detail and Task control while retaining that Task's recovery state.
- **Patterns to follow:** `tasks.js` replacement snapshots and per-mode scroll preservation; `task-graph.js` detail identity and graph viewport restoration.
- **Test scenarios:**
  - Covers AE1. Select each Goal from the sidebar/filter, switch graph/list, open multiple Tasks, and confirm the matching Task set and preserved view state.
  - Change Goal while another Goal's Task is open; close the mismatched detail/control and restore its prior tab and log position after returning.
  - Search and refresh while a Task is selected; keep focus, selected Goal, mode, graph viewport/list scroll, and detail identity.
  - Navigate, expand, and switch modes at 320px without an execution mutation or unreachable Goal/Task control.
- **Verification:** Focused model and browser slices demonstrate read-only Project → Goal → Task navigation and no scope panel or endpoint draft UI.

### U2. Rehost target-specific execution controls

- **Goal:** Put accurate start controls beside Project, Goal, and Task targets and render the user-settled stop placeholders.
- **Requirements:** R3, R14–R16, R18; KTD2, KTD4.
- **Dependencies:** U1.
- **Files:** `web/scope.js`, `web/scope-model.js`, `web/tasks.js`, `web/shell.js`, `web/task-graph.js`, `web/shell.css`, `web/test-scope.mjs`, `web/test-scope-browser.mjs`.
- **Approach:** Convert `scope.js` from a panel renderer into compact controls backed by one `ScopeController`. Map Project, Goal, and Task start targets to the existing scope modes. Apply one owner-state policy across all targets:
  - Current with any active descendant → disabled stop placeholders only.
  - Current with no active descendant and pending work → start only.
  - All terminal → status only.
  - Parked, failed, or stopped → owner next-action guidance only.
  - Stale, unknown, unauthorized, or command pending → no mutation control and short confirmation guidance.
  - Project and Goal aggregate descendant states in that priority order.
  - An additive preview proceeds through the normal explicit start action; a replacement preview that removes unfinished Tasks shows the removed targets beside the initiating control and requires a second explicit confirmation before approval.
  - The initiating target owns pending/replay status while all compact controls remain locked; late clicks cannot replace its frozen selection.
- **Execution note:** Preserve command journaling and exact replay before moving presentation code.
- **Patterns to follow:** Existing `ScopeController.start()`, `commandStatus()`, and revision reconciliation.
- **Test scenarios:**
  - Covers AE4. Start each target and assert exact Project, Goal, or through-Task preview/approval payloads and matching receipts.
  - Lose an approval response, retry the same command, and confirm controls remain locked until the existing receipt resolves.
  - Return a replacement preview with unfinished removed Tasks; show the exact removals and require explicit confirmation before approval.
  - Delay a Project preview and activate Goal/Task controls; keep the Project target and selection frozen and issue no second mutation.
  - Render waiting, active, stale, unauthorized, pending, accepted, and rejected states; active placeholders send no request.
- **Verification:** The focused scope controller/browser tests pass with no backend or lifecycle change.

### U3. Build compact progress and stage navigation

- **Goal:** Put bounded user-facing progress above a single complete Task log and navigate by recorded stage/round.
- **Requirements:** R5–R8, R11, R12; KTD3, KTD5.
- **Dependencies:** U1.
- **Files:** `web/run-detail.js`, `web/run-detail-model.js`, `web/run-overview.js`, `web/run-progress.js`, `web/task-graph-model.js`, `web/shell.css`, `web/test-run-detail.mjs`, `web/test-run-reader-browser.mjs`, `web/test-run-browser.mjs`.
- **Approach:** Rename the tabs to `개요` and `진척`, remove attempt filtering and the wake/resume toolbar, and restrict the reader to runs matching the selected Task's current execution Graph ID and revision. Aggregate every matched round and Node retry without losing parallel activity, then attach stable stage/round anchors to that chronology. Direct stages scroll immediately; review/correction always use a round picker.
- **Patterns to follow:** Existing task progress projection, per-Task tab recovery, `RunOverview` chronological sort, and `run-progress.js` stable entry map.
- **Test scenarios:**
  - Covers AE2. Collapse repeated review/correction into bounded labels while preserving multiple active stages and every recorded round choice.
  - Provide current and superseded execution Graph runs for one Task; render and navigate only the current Graph while retaining all of its rounds and Node retries.
  - Jump to direct and repeated stages, verify the same full log remains mounted, and disable stages without records.
  - Switch Tasks and tabs during polling, then return to the prior Task with its tab, scroll position, follow mode, and expansion state intact.
  - Surface stale, unavailable, unknown, failed, waiting, and parallel owner states without inventing completion or serial order.
- **Verification:** Focused detail/model/browser tests prove stage state, anchors, round selection, and reader preservation.

### U4. Format the full chronological work log

- **Goal:** Make messages, Tool activity, errors, and current reading context easy to scan on desktop and narrow screens.
- **Requirements:** R9–R13, R18; KTD3, KTD6.
- **Dependencies:** U3.
- **Files:** `web/log-presentation.js`, `web/run-progress.js`, `web/shell.css`, `web/test-log-presentation-browser.mjs`, `web/test-log-layout-browser.mjs`, `web/test-run-reader-browser.mjs`.
- **Approach:** Group consecutive records after owner chronology by speaker, role, stage, and round; show message bodies directly, keep Tool details expandable, and extend the out-of-scroll sticky header with the same metadata. Before regrouping, capture the first visible record identity and offset, then restore them after any earlier event insertion. Use border, indentation, labels, and icons alongside color; reduce indentation and time/source widths at narrow breakpoints.
- **Patterns to follow:** Existing safe Markdown renderer, Tool result summaries, chronological event sort, unread/follow logic, and expanded-detail preservation.
- **Test scenarios:**
  - Covers AE3. Render consecutive speakers and roles, nested Tool calls, Markdown, code, long output, and errors in one chronological reader with correct group boundaries.
  - Scroll across speaker, role, stage, and round boundaries and assert the sticky header follows the visible section.
  - Append records while at bottom and while reading history; auto-follow only in the first case and preserve expanded output in both.
  - Insert a late earlier-timestamped record above the viewport so it splits a speaker group; keep the same first visible record and offset, stage anchor, and sticky context.
  - At 320px, retain readable message width, wrapping, non-color cues, and accessible labels.
- **Verification:** Focused log presentation/layout/reader browser tests pass without a new parser, dependency, or backend field.

### U5. Align the design authorities and acceptance surface

- **Goal:** Make the source, user-facing design documents, and focused regression inventory describe one current UI contract.
- **Requirements:** R1–R18.
- **Dependencies:** U1–U4.
- **Files:** `docs/ui-design.md`, `web/README.md`, affected focused test files from U1–U4.
- **Approach:** Replace obsolete scope-bar, endpoint-selection, attempt-filter, and admin-evidence descriptions with the shipped navigation, two-tab detail, full-log navigation, and deferred stop-control contract. Preserve owner, revision, replay, security, and storage guarantees that remain true.
- **Test scenarios:**
  - Cross-check every #379 acceptance behavior against one focused browser or model assertion.
  - Confirm the docs do not claim stop completion, backend deletion, past-run exploration, or #394 execution-model changes.
- **Verification:** Documentation matches the final source and focused checks; no duplicate progress/status artifact is added.

---

## Verification Contract

| Scope | Focused checks | Done signal |
|---|---|---|
| Syntax and pure models | `node --check` for changed JavaScript; only the affected `web/test-*.mjs` model scripts | Changed modules parse and focused state/projection contracts pass. |
| Workspace navigation | `WORKSPACE_ONLY`, `GRAPH_ONLY`, and affected Task browser slices through `web/test-shell.mjs` | Project → Goal → Task, view/selection preservation, non-mutation, and 320px behavior pass. |
| Execution controls | `web/test-scope.mjs` and `SCOPE_UX_ONLY` | Exact start payloads/replay pass and stop placeholders issue no request. |
| Task progress and logs | `RUN_UI_ONLY` plus focused run-reader, log-presentation, and log-layout browser scripts | Stages, round navigation, chronology, sticky context, follow/unread, expansion, and narrow layout pass. |
| Structure | Build `./cmd/structurecheck` into `.theora/scratch` and run that exact binary against the repository | Exit 0 with canonical JSON and no hard violation. |

The full JavaScript, Go, browser, or repository suite is outside this run. A changed embedded asset list warrants only `go test ./web -count=1`; unchanged embedded names do not.

---

## Definition of Done

- Every R1–R18 behavior is present in source and traced to a focused test or explicit documentation-only check.
- Project, Goal, and Task navigation remains read-only until start; all three start targets preserve existing owner preview, approval, revision, receipt, and replay semantics.
- Active targets show disabled `정지` and `긴급정지` placeholders with #380 guidance and no handlers.
- Task detail exposes `개요` and `진척`, bounded progress, stage/round navigation, and one complete chronological formatted log.
- Desktop and 320px browser checks confirm navigation, readable log width, sticky context, and scroll/follow preservation.
- `docs/ui-design.md` and `web/README.md` match the shipped behavior without claiming #380 or #394 work.
- The structural gate and every selected focused check pass; the full suite is not run.
- Independent code review has no unresolved blocking finding, and abandoned or superseded implementation code is absent from the diff.
