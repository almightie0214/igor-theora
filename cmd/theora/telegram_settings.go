package main

import (
	"errors"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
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
	value, err := consoleSettingsView(r.Context(), s, c.project, time.Now())
	if err == nil {
		c.mu.Lock()
		value["models"] = consoleModelChoices(value["roles"].(map[string][]config.Role), c.listed, c.catalog)
		c.mu.Unlock()
		value["telegram"] = c.telegram.public()
		c.mu.Lock()
		value["login_error"] = c.loginError
		c.mu.Unlock()
	}
	consoleJSON(w, value, err, statusForError(err))
}
