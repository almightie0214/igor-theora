package main

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
)

func configuredRoles(home string) (config.Roles, error) {
	roles, err := config.ReadRoles(home)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return roles, err
}

func (a *consoleAPI) roleSettings(*http.Request) (any, error) {
	roles, err := configuredRoles(a.home)
	if err != nil {
		return nil, err
	}
	lists := map[string][]config.Target{}
	for name, list := range roles.All() {
		if list == nil {
			list = []config.Target{}
		}
		lists[name] = list
	}
	var providers []string
	for _, p := range codex.Providers {
		providers = append(providers, p.ID)
	}
	return map[string]any{"roles": lists, "providers": providers, "judge_problems": a.judgeProblems.Targets(a.profile, roles.Judge)}, nil
}

func (a *consoleAPI) saveRoles(r *http.Request) (any, error) {
	var body struct {
		Roles config.Roles `json:"roles"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	if err := provider.CheckRoles(body.Roles); err != nil {
		return nil, &apiError{400, err.Error()}
	}
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	if err := config.SaveRoles(a.home, body.Roles); err != nil {
		return nil, err
	}
	a.loadConversationRoles()
	a.settingsChanged()
	return body, nil
}

func (a *consoleAPI) usageReport(r *http.Request) (any, error) {
	query := r.URL.Query()
	var since time.Time
	if value := query.Get("since"); value != "" {
		var err error
		since, err = time.Parse(time.RFC3339, value)
		if err != nil {
			return nil, &apiError{400, "since에 RFC3339 시각이 필요합니다"}
		}
	}
	return a.db.UsageReport(query.Get("project"), since)
}
