// Package web provides the dependency-free operating shell's static assets.
// UI data and mutation authority remain behind Bridge's authenticated API.
package web

import "embed"

// Assets contains only browser assets, never tests, host config or credentials.
//
//go:embed project-connections.js recovery-store.js goal-authoring.js goal-authoring-model.js goal-authoring.css role-model-picker.js display-preferences.js panel-resize.js panels.css settings-summaries.js activity-view.js lucide.js LUCIDE-LICENSE.txt settings-view.js settings.css development-session.js index.html main.js shell.js themes.css shell.css tasks.js task-list.js tasks-model.js task-graph.js task-graph-model.js projection-status.js graph-viewport.js graph-fullscreen.js scope.js scope-model.js run-evidence.js run-progress.js run-detail.js run-detail-model.js lane-messages.js lane-messages-model.js task-input.js task-input-model.js task-requirements.js role-settings.js role-settings-model.js account-settings.js account-settings-model.js rotation-settings.js rotation-settings-model.js
//go:embed project-changes.js log-text.js log-presentation.js run-overview.js run-log-stream.js
//go:embed account-summary.js task-problems.js log-details.js log-call-details.js ui-controls.css
//go:embed marked.js MARKED-LICENSE.txt
//go:embed authoring-case-model.js authoring-evidence.js
var Assets embed.FS
