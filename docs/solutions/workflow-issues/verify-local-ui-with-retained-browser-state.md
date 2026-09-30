---
title: Verify local UI with retained browser state
date: 2026-09-30
category: workflow-issues
module: Project connections
problem_type: workflow_issue
component: development_workflow
severity: high
applies_when:
  - "A local UI restores drafts or pending commands before owner queries complete"
  - "A browser action depends on a separate desktop process or window"
tags: [browser-state, local-ui, project-connections, verification]
---

# Verify local UI with retained browser state

## Context

Project connection passed HTTP checks and fresh headless-browser checks, but failed
in the user's existing Brave tab. The profile restored a role draft before the Crew
query returned. The old conflict rendering compared its revision with an absent
current revision and called `roleDraft` with a null configuration. Project open
then reported a generic connection failure even though its HTTP request succeeded.

The first folder picker also waited on a dialog launched by a hidden Windows
process. A running request and disabled button did not establish that the user
could see or operate the dialog. This path was replaced with in-page navigation.

## Guidance

Separate proof of owner/API success from proof of the user flow. Exercise the last
action in the real browser, including the state that existed before the change.
For restored drafts, verify both initial load and a later reconnect while the draft
remains present. Do not delete recovery data to make the test pass.

In `web/settings-summaries.js:60`, comparison is deferred until the owner snapshot
exists. `web/project-connections.js` closes the picker only after the selection
callback completes. This makes a frontend restoration failure distinct from an
HTTP registration failure.

## Why This Matters

A clean profile deliberately removes old state; it cannot establish that recovery
works. A backend response cannot establish that a desktop window is visible.
Neither limitation is revealed by a green result from the narrower check.

## When to Apply

- Connection, navigation, or settings changes that reuse project recovery state.
- Browser controls that launch another process, dialog, or host-side interaction.

## Examples

| Narrow evidence | Additional evidence needed |
| --- | --- |
| Open API returns a project | Select the folder in the UI and reach its project screen |
| Fresh browser loads | Existing saved draft survives load and reconnect without an exception |
| Button waits for a picker | The picker appears, permits selection/cancel, and restores usable controls |

## Related

- [Project folder contract](../../project-folders.md)
- [Retained-state regression](../../../web/test-project-picker-browser.mjs)
