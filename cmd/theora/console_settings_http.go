package main

import (
	"errors"
	"net/http"
)

func consoleSettingsRoutes() []consoleRoute {
	read := func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
		c.settings(w, r)
	}
	return []consoleRoute{
		{path: "/settings", method: http.MethodGet, shell: true},
		{path: "/settings/theme", method: http.MethodGet, shell: true},
		{path: "/settings/gestures", method: http.MethodGet, shell: true},
		{path: "/api/settings", method: http.MethodGet, fetchSite: true, owned: true, serve: read},
		{path: "/api/settings/models", method: http.MethodGet, fetchSite: true, owned: true, serve: read},
	}
}

func (c *consoleControl) settings(w http.ResponseWriter, r *http.Request) {
	if !consoleReadSite(r) {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), 403)
		return
	}
	if r.URL.Path == "/api/settings/models" {
		value, err := c.settingsModels(r.Context())
		consoleJSON(w, value, err, statusForError(err))
		return
	}
	if r.URL.Query().Get("profiles") == "1" {
		refreshProfiles(r.Context(), c.home, accountProfileURLs)
	}
	value, err := consoleSettings(c.home)
	if err == nil {
		c.mu.Lock()
		value["login_error"] = c.loginError
		value["login"] = consoleRow{"seq": c.loginSeq, "active": c.login}
		c.mu.Unlock()
	}
	consoleJSON(w, value, err, statusForError(err))
}
