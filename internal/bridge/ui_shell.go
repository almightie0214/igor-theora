package bridge

import (
	"net/http"

	"github.com/almightie0214/igor-theora/web"
)

// serveShell exposes only non-sensitive presentation assets. It never bootstraps
// an operator session; API requests still pass the existing bearer/origin fence.
func (h *LocalAPI) serveShell(w http.ResponseWriter, r *http.Request) bool {
	assets := map[string]string{
		"/project-connections.js": "text/javascript; charset=utf-8",
		"/project-changes.js":     "text/javascript; charset=utf-8",
		"/account-summary.js":     "text/javascript; charset=utf-8",
		"/task-problems.js":       "text/javascript; charset=utf-8",
		"/log-details.js":         "text/javascript; charset=utf-8",
		"/log-call-details.js":    "text/javascript; charset=utf-8",
		"/ui-controls.css":        "text/css; charset=utf-8",
		"/role-model-picker.js":   "text/javascript; charset=utf-8",
		"/settings-summaries.js":  "text/javascript; charset=utf-8",
		"/activity-view.js":       "text/javascript; charset=utf-8",
		"/lucide.js":              "text/javascript; charset=utf-8", "/settings-view.js": "text/javascript; charset=utf-8",
		"/settings.css": "text/css; charset=utf-8", "/LUCIDE-LICENSE.txt": "text/plain; charset=utf-8",
		"/permissions.js":         "text/javascript; charset=utf-8",
		"/recovery-store.js":      "text/javascript; charset=utf-8",
		"/permission-model.js":    "text/javascript; charset=utf-8",
		"/log-text.js":            "text/javascript; charset=utf-8",
		"/marked.js":              "text/javascript; charset=utf-8",
		"/MARKED-LICENSE.txt":     "text/plain; charset=utf-8",
		"/log-presentation.js":    "text/javascript; charset=utf-8",
		"/development-session.js": "text/javascript; charset=utf-8",
		"/rotation-settings.js":   "text/javascript; charset=utf-8", "/rotation-settings-model.js": "text/javascript; charset=utf-8",
		"/account-settings.js": "text/javascript; charset=utf-8", "/account-settings-model.js": "text/javascript; charset=utf-8",
		"/role-settings.js": "text/javascript; charset=utf-8", "/role-settings-model.js": "text/javascript; charset=utf-8",
		"/": "text/html; charset=utf-8", "/main.js": "text/javascript; charset=utf-8",
		"/shell.js": "text/javascript; charset=utf-8", "/shell.css": "text/css; charset=utf-8",
		"/scope.js": "text/javascript; charset=utf-8", "/scope-model.js": "text/javascript; charset=utf-8",
		"/run-detail.js": "text/javascript; charset=utf-8", "/run-detail-model.js": "text/javascript; charset=utf-8",
		"/task-input.js": "text/javascript; charset=utf-8", "/task-input-model.js": "text/javascript; charset=utf-8", "/task-requirements.js": "text/javascript; charset=utf-8",
		"/run-evidence.js": "text/javascript; charset=utf-8", "/run-progress.js": "text/javascript; charset=utf-8",
		"/run-overview.js":   "text/javascript; charset=utf-8",
		"/run-log-stream.js": "text/javascript; charset=utf-8",
		"/lane-messages.js":  "text/javascript; charset=utf-8", "/lane-messages-model.js": "text/javascript; charset=utf-8",
		"/themes.css":        "text/css; charset=utf-8",
		"/graph-viewport.js": "text/javascript; charset=utf-8", "/graph-fullscreen.js": "text/javascript; charset=utf-8",
		"/task-graph.js": "text/javascript; charset=utf-8", "/task-graph-model.js": "text/javascript; charset=utf-8",
		"/goal-authoring.js": "text/javascript; charset=utf-8", "/goal-authoring-model.js": "text/javascript; charset=utf-8", "/goal-authoring.css": "text/css; charset=utf-8",
		"/authoring-case-model.js": "text/javascript; charset=utf-8", "/authoring-evidence.js": "text/javascript; charset=utf-8",
		"/tasks.js": "text/javascript; charset=utf-8", "/tasks-model.js": "text/javascript; charset=utf-8",
		"/task-list.js":           "text/javascript; charset=utf-8",
		"/projection-status.js":   "text/javascript; charset=utf-8",
		"/display-preferences.js": "text/javascript; charset=utf-8",
		"/panel-resize.js":        "text/javascript; charset=utf-8",
		"/panels.css":             "text/css; charset=utf-8",
	}
	media, ok := assets[r.URL.Path]
	if !ok || r.URL.RawQuery != "" {
		return false
	}
	if r.Host != h.session.host || r.Header.Get("Sec-Fetch-Site") == "cross-site" ||
		(r.Header.Get("Origin") != "" && r.Header.Get("Origin") != h.session.origin) {
		http.Error(w, "origin denied", http.StatusForbidden)
		return true
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "GET or HEAD required", http.StatusMethodNotAllowed)
		return true
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		http.Error(w, "session closed", http.StatusGone)
		return true
	}
	name := r.URL.Path[1:]
	if name == "" {
		name = "index.html"
	}
	data, err := web.Assets.ReadFile(name)
	if err != nil {
		http.Error(w, "asset unavailable", http.StatusInternalServerError)
		return true
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return true
}
