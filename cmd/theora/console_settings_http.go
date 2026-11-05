package main

import (
	"errors"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func consoleSettingsRoutes() []consoleRoute {
	read := func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
		c.settings(w, r, target.Store)
	}
	return []consoleRoute{
		{path: "/settings", method: http.MethodGet, shell: true},
		{path: "/settings/theme", method: http.MethodGet, shell: true},
		{path: "/settings/gestures", method: http.MethodGet, shell: true},
		{path: "/api/settings", method: http.MethodGet, fetchSite: true, owned: true, serve: read},
		{path: "/api/settings/models", method: http.MethodGet, fetchSite: true, owned: true, serve: read},
	}
}

func (c *consoleControl) settings(w http.ResponseWriter, r *http.Request, s *store.Store) {
	if !consoleReadSite(r) {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), 403)
		return
	}
	if r.URL.Path == "/api/settings/models" {
		value, err := c.settingsModels(r.Context())
		consoleJSON(w, value, err, statusForError(err))
		return
	}
	value, err := consoleSettingsView(r.Context(), s, c.home, time.Now(), r.URL.Query().Get("profiles") == "1")
	if err == nil {
		c.mu.Lock()
		value["login_error"] = c.loginError
		value["login"] = consoleRow{"seq": c.loginSeq, "active": c.login}
		logins := make(map[string]portalLoginState, len(c.portalLogins))
		for key, state := range c.portalLogins {
			logins[key] = state
		}
		value["portal_logins"] = logins
		c.mu.Unlock()
	}
	consoleJSON(w, value, err, statusForError(err))
}
