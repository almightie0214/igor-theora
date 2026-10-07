package main

import (
	"errors"
	"net/http"
)

func (c *consoleControl) settings(w http.ResponseWriter, r *http.Request) {
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && site != "same-origin" && site != "none" {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), 403)
		return
	}
	value, err := consoleSettings(r.Context(), c.project, c.models)
	if err == nil {
		value["telegram"] = c.telegram.public()
		c.mu.Lock()
		value["login_error"] = c.loginError
		c.mu.Unlock()
	}
	consoleJSON(w, value, err, statusForError(err))
}
