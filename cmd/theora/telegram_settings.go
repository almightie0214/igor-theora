package main

import (
	"errors"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func (c *consoleControl) settings(w http.ResponseWriter, r *http.Request, s *store.Store) {
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && site != "same-origin" && site != "none" {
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
		value["telegram"] = c.telegram.public()
		c.mu.Lock()
		value["login_error"] = c.loginError
		logins := make(map[string]portalLoginState, len(c.portalLogins))
		for key, state := range c.portalLogins {
			logins[key] = state
		}
		value["portal_logins"] = logins
		c.mu.Unlock()
	}
	consoleJSON(w, value, err, statusForError(err))
}
