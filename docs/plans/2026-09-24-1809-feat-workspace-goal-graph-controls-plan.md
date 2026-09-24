---
title: Workspace Goal and Graph Controls - Plan
type: feat
date: 2026-09-24
artifact_contract: ce-unified-plan/v1
artifact_readiness: implementation-ready
product_contract_source: ce-plan-bootstrap
execution: code
---

# Workspace Goal and Graph Controls - Plan

## Goal Capsule

- **Objective:** A user can browse every Goal and Task in the workspace, understand a selected Task's dependency context, and start the intended work without leaving the main workspace or accidentally starting work through selection alone.
- **Means:** Recompose the existing Goal groups, scope controls, Graph viewport, and fullscreen presentation instead of adding a second navigation or execution model. (KTD1, KTD2, KTD3)
- **Authority:** GitHub issue #396 governs product behavior; issue #379 and the current Flow scope preview/approval contract remain in force.
- **Execution profile:** Use ponytail lite and run only diff-focused JavaScript/browser checks plus the structural gate; do not run the full suite.
- **Stop conditions:** Stop if the UI must invent dependency order, ready state, or completion semantics outside Flow, or if Goal start cannot be expressed as the existing final-Task `through_tasks` selection.
- **Shipping owner:** The implementing Codex run completes review, PR, CI, merge, and issue close-out.

---

## Product Contract

### Summary

Show every Goal as a collapsible workspace section with a sticky title and inline start control. Separate Task selection from Task start, highlight the selected Task and all direct or indirect predecessors, replace scroll-based Graph navigation with drag and pointer-centered wheel zoom, and show only the Graph in an app-internal expanded view.

### Problem Frame

The #379 workspace still splits Goal navigation between the sidebar and a dropdown, gives Graphs nested scrollbars and a selection-jump control, and uses native browser fullscreen for an app-wide presentation. These seams make Goal discovery and Graph manipulation indirect even though the existing workspace already renders collapsible Goal groups and sends exact Flow scope selections.

### Requirements

**Goal and Task navigation**

- R1. The sidebar Goal list and workspace Goal dropdown are removed, while every Goal remains visible as an independently collapsible workspace section.
- R2. Each expanded Goal has a visually distinct sticky title that changes as the user scrolls into the next Goal section.
- R3. Task selection highlights the selected Task strongly and every direct or indirect predecessor more lightly without creating an execution request.
- R4. Desktop and narrow viewports keep Goal sections, Task selection, and keyboard-accessible controls usable.

**Execution entry**

- R5. A Goal start control appears on hover and keyboard focus and starts the Goal's final Task through the existing Flow scope contract.
- R6. A Task start control appears on hover and keyboard focus and starts that Task through the existing `through_tasks` selection.
- R7. Goal start and final-Task start produce the same target and let Flow order unfinished predecessors without UI-owned sequencing or replay of completed predecessors.

**Graph interaction**

- R8. Graph controls are limited to zoom out, zoom in, 100%, fit, and expanded Graph view; refresh remains outside that control group.
- R9. The Graph has no internal scrollbars, pans by dragging empty background, and zooms around the pointer with the mouse wheel.
- R10. The decorative dotted workspace background is removed and no inert grid replaces it.
- R11. The expanded Graph view is an app-internal overlay containing only the Graph and its four viewport controls plus close, never a native fullscreen request.
- R12. Closing the expanded view by button or `Esc` restores focus and preserves Goal/Task selection, Graph pan, and zoom.

### Key Decisions

- **Keep Flow as the execution-order authority.** Goal and Task controls submit one existing target selection; the UI does not issue one request per predecessor. Governs R5–R7.
- **Make expansion presentation-only.** The same Graph viewport state is rendered in the workspace and overlay without a second execution or selection store. Governs R11, R12.
- **Keep five Graph actions only.** The four viewport actions and expanded view replace selection-jump and native fullscreen behavior. Governs R8, R9, R11.

### Acceptance Examples

- AE1. Covers R1–R4. Given several long Goal sections, the user can expand more than one, scroll with the current Goal title visible, choose a Task, and see all transitive predecessors without a mutation request.
- AE2. Covers R5–R7. Given a Goal whose final Task has completed and unfinished predecessors, Goal start and final-Task start send the same `through_tasks` endpoint and Flow decides the runnable dependency order.
- AE3. Covers R8–R10. Given a Graph larger than its viewport, dragging empty background pans it and wheel input zooms around the pointer without showing Graph scrollbars or decorative dots.
- AE4. Covers R11, R12. Given a selected Task and a moved/zoomed Graph, opening and closing the Graph overlay by button or `Esc` preserves that state, restores focus, and never calls the Fullscreen API.

### Scope Boundaries

#### Deferred to Follow-Up Work

- #380 owns normal stop and emergency-stop commands and settlement behavior.

#### Outside this product change

- Flow dependency, ready, claim, or completion semantics.
- Task detail, progress, and log redesign.
- Graph minimaps, inert grids, or a new Graph layout engine.

### Sources

- GitHub issue #396: behavior and acceptance contract.
- `docs/plans/2026-09-24-1433-feat-project-goal-task-workspace-plan.md`: the #379 workspace contract this change refines.
- `web/tasks.js`, `web/task-graph.js`, `web/scope.js`: current Goal groups, Task selection, and exact target execution controls.
- `web/graph-viewport.js`, `web/graph-fullscreen.js`: current scroll/zoom and native fullscreen behavior being replaced.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Render all Goal groups in the existing workspace owner.** Remove `goalFilter`, sidebar selection wiring, and the `<select>` while keeping the current `details` disclosure and recovery state.
- KTD2. **Route Goal start through the final Task endpoint.** Resolve the final declared Task from the Goal bundle and call the existing shared `ScopeController` with the same `through_tasks` selection used by that Task's start control.
- KTD3. **Extend the existing viewport state instead of adding a canvas model.** Store pan as presentation coordinates, apply it with SVG viewBox/transform behavior, and compute wheel zoom around the pointer; selection highlighting uses a transitive reverse-edge walk over the current bundle.
- KTD4. **Use one app overlay and move the existing viewport DOM into it.** Opening and closing rehomes the viewport, retains the same state object and handlers, restores its original position, and never calls `requestFullscreen()`.

### High-Level Technical Design

```mermaid
flowchart TB
  Goals[Workspace Goal sections] --> GoalStart[Goal start]
  Goals --> Tasks[Task rows and graph cards]
  GoalStart --> FinalTask[Final Task target]
  Tasks --> Select[Read-only selection]
  Tasks --> TaskStart[Task start]
  FinalTask --> Scope[Shared ScopeController]
  TaskStart --> Scope
  Select --> Highlight[Selected and predecessor highlight]
```

```mermaid
stateDiagram-v2
  [*] --> Workspace
  Workspace --> Expanded: expanded-view button
  Expanded --> Workspace: close or Esc
  Workspace --> Workspace: drag or wheel
  Expanded --> Expanded: drag or wheel
```

### Sequencing

1. Recompose Goal sections and target controls while preserving the shared scope controller.
2. Add predecessor presentation and direct manipulation to the existing Graph viewport.
3. Replace native fullscreen with the app overlay and then align docs and focused browser coverage.

---

## Implementation Units

### U1. Move Goal navigation and start controls into the workspace

- **Goal:** Make the workspace Goal sections the sole Goal navigation surface and expose hover/focus start controls for Goals and Tasks.
- **Requirements:** R1–R7.
- **Dependencies:** None.
- **Files:** `web/shell.js`, `web/tasks.js`, `web/task-list.js`, `web/task-graph.js`, `web/scope.js`, `web/shell.css`, `web/test-workspace-browser.mjs`, `web/test-scope-browser.mjs`, `web/test-task-graph.mjs`.
- **Approach:** Remove sidebar Goal rendering and the Goal picker. Render all filtered Goal groups, mount each Goal control in its sticky summary, and mount Task controls beside their row/card while keeping body selection read-only. Resolve Goal start to the Goal bundle's final Task and delegate both start paths to the existing scope owner.
- **Patterns to follow:** Existing `details.goal-group` recovery, `ScopeController.start()`, and `scopeSelection()`.
- **Test scenarios:**
  - Render several Goals, independently collapse them, and confirm neither the sidebar Goal list nor dropdown exists.
  - Scroll a long Goal list and confirm the visible Goal summary sticks until the next summary replaces it.
  - Select a Task body and assert no preview or approval request occurs.
  - Start a Goal and its final Task separately and assert identical `through_tasks` selections and owner-driven predecessor scope.
  - Reach Goal and Task start controls by keyboard at desktop and 320px widths.
- **Verification:** Focused workspace, scope, and Task graph browser/model checks prove one navigation surface and exact execution targets.

### U2. Add dependency highlighting and direct Graph manipulation

- **Goal:** Show a Task's full predecessor context and replace nested scrolling with drag pan and pointer-centered wheel zoom.
- **Requirements:** R3, R8–R10, R12.
- **Dependencies:** U1.
- **Files:** `web/task-graph.js`, `web/task-graph-model.js`, `web/graph-viewport.js`, `web/shell.css`, `web/test-task-graph.mjs`, `web/test-graph-browser.mjs`, `web/test-graph-resize-browser.mjs`, `web/test-viewport-browser.mjs`.
- **Approach:** Compute the transitive predecessor set from current edges, paint selected/predecessor states on rows, cards, and edges, remove the selection-jump control, and convert the viewport from scroll offsets to persistent pan/zoom coordinates. Start drag only on empty viewport background and leave buttons/cards keyboard-operable.
- **Execution note:** Add the smallest model check for transitive predecessors before changing presentation behavior.
- **Patterns to follow:** Existing Goal-keyed viewport state, rendered SVG bounds measurement, and `beforeRender`/`afterRender` restoration.
- **Test scenarios:**
  - Select the convergence Task in a branched graph and distinguish the Task from all direct and indirect predecessors while leaving unrelated Tasks unmarked.
  - Drag empty Graph background and confirm pan changes; dragging a Task control does not pan or suppress activation.
  - Wheel at two different pointer positions and confirm the pointed Graph coordinate remains stable while zoom changes.
  - Use zoom out, zoom in, 100%, and fit by keyboard and confirm no internal scrollbar or selection-jump control appears.
  - Re-render after owner status and resize changes and retain pan, zoom, selection, and dependency emphasis.
- **Verification:** Focused graph model and browser checks prove direct manipulation, accessible controls, and stable state.

### U3. Replace native fullscreen with a Graph-only app overlay

- **Goal:** Expand only the Graph inside the app and preserve the same viewport and selection state across the transition.
- **Requirements:** R8, R11, R12.
- **Dependencies:** U2.
- **Files:** `web/shell.js`, `web/tasks.js`, `web/graph-fullscreen.js`, `web/graph-viewport.js`, `web/panels.css`, `web/shell.css`, `web/test-viewport-browser.mjs`, `web/test-panels-browser.mjs`.
- **Approach:** Create one overlay owned by the shell, move the active Graph viewport into it, show the four viewport controls plus close, and return the viewport to its original Goal section on close. Preserve the opener for focus restoration and let modal-first `Esc` behavior remain authoritative.
- **Patterns to follow:** Current detail-panel focus restoration and viewport object/state reuse.
- **Test scenarios:**
  - Open the overlay and assert sidebar, Goal list, Task detail, and non-Graph toolbar content are absent.
  - Exercise all four viewport controls, background drag, and wheel zoom in the overlay.
  - Close by button and `Esc`, restore focus to the opener, and preserve pan, zoom, selected Task, and predecessor highlight.
  - Stub or spy on `requestFullscreen` and assert it is never called.
- **Verification:** Focused viewport and panel browser checks prove the overlay lifecycle and unchanged presentation state.

### U4. Align UI documentation and regression inventory

- **Goal:** Keep the design authorities and browser-check inventory consistent with the shipped workspace contract.
- **Requirements:** R1–R12.
- **Dependencies:** U1–U3.
- **Files:** `docs/ui-design.md`, `web/README.md`.
- **Approach:** Replace descriptions of sidebar/dropdown Goal navigation, scroll-based Graph movement, selection jump, and native fullscreen with the current workspace, direct manipulation, and overlay behavior.
- **Test scenarios:** Test expectation: none -- this unit records behavior already exercised by U1–U3.
- **Verification:** Documentation names the same controls, ownership, and state-preservation rules as the source and focused tests.

---

## Verification Contract

| Gate | Scope | Done signal |
|---|---|---|
| JavaScript syntax and model checks | Changed modules plus `web/test-task-graph.mjs` and any focused model check added for this change | Every changed module parses and the dependency/scope assertions pass |
| Focused browser checks | `web/test-workspace-browser.mjs`, `web/test-scope-browser.mjs`, `web/test-graph-browser.mjs`, `web/test-graph-resize-browser.mjs`, `web/test-viewport-browser.mjs`, and `web/test-panels-browser.mjs` only when touched behavior requires them | Desktop and 320px flows satisfy U1–U3 without mutation on selection |
| Structural gate | Build `cmd/structurecheck` into `.theora/scratch` and run it against the repository | Exit 0 with the candidate source tree |
| Full suite | Not applicable by user direction | Not run |

---

## Definition of Done

- Every R-ID is implemented by its linked unit and covered by a focused test scenario or documentation-only verification.
- Goal and Task selection remain read-only; both start controls delegate one exact endpoint to Flow.
- Graph drag, pointer-centered wheel zoom, four viewport controls, and Graph-only overlay work on desktop and narrow viewports.
- Native fullscreen, Goal dropdown/sidebar navigation, selection-jump, decorative dots, and internal Graph scrollbars are absent from source, tests, and docs.
- Focused checks and the structural gate pass, with no full-suite claim.
- Experimental or superseded code from the implementation is removed before shipping.
- The branch is reviewed, merged without force, and issue #396 is closed with the PR as evidence.
