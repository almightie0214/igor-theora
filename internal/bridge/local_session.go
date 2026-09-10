package bridge

import (
	"encoding/json"
	"net/http"
)

// This endpoint exposes only the configured Project, never a bearer. The
// caller has already passed the exact Host/Origin and loopback-peer fences.
func (h *LocalAPI) serveLocalSession(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/local-session" || !h.config.LocalAuthBypass {
		return false
	}
	if r.URL.RawQuery != "" || r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required without query", http.StatusMethodNotAllowed)
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct{ Project, Authentication string }{string(h.config.Project), "local-bypass"})
	return true
}
