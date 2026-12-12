package main

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
)

type chatModel struct {
	config.ModelName
	ContextWindow int      `json:"context_window"`
	Efforts       []string `json:"efforts"`
	Shown         bool     `json:"shown"`
}

type chatCatalog struct {
	Default   *config.Target    `json:"default"`
	Models    []chatModel       `json:"models"`
	Problems  map[string]string `json:"problems"`
	selected  []config.ModelName
	providers map[string]bool
}

func (a *consoleAPI) chatModels(r *http.Request) (any, error) {
	return a.readChatCatalog(r.Context(), true)
}

func (a *consoleAPI) readChatCatalog(ctx context.Context, discover bool) (*chatCatalog, error) {
	roles, err := configuredRoles(a.home)
	if err != nil {
		return nil, err
	}
	selected, err := config.ReadChatModels(a.home, roles)
	if err != nil {
		return nil, err
	}
	c := &chatCatalog{Models: []chatModel{}, Problems: map[string]string{}, selected: selected}
	if len(roles.Assistant) > 0 {
		target := roles.Assistant[0]
		target.ContextWindow = 0
		c.Default = &target
	}
	c.providers, err = a.chatProviders(discover, c.Problems)
	if err != nil {
		return nil, err
	}
	rows, err := a.listedModels(ctx, slices.Sorted(maps.Keys(c.providers)))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		// A model the provider did not list is not offered. For a listed model without catalog
		// efforts the candidates are offered; its first request measures them and the list narrows.
		efforts := row.Efforts
		if efforts == nil {
			efforts = provider.EffortCandidates
		}
		if row.ContextWindow > 0 && len(efforts) > 0 && !row.ManualOnly {
			name := config.ModelName{Provider: row.Provider, Model: row.Model}
			isDefault := c.Default != nil && c.Default.Provider == name.Provider && c.Default.Model == name.Model
			c.Models = append(c.Models, chatModel{name, row.ContextWindow, efforts, isDefault || slices.Contains(selected, name)})
		}
	}
	return c, nil
}

// A present key is a usable provider. Its value is true until its first successful catalog.
func (a *consoleAPI) chatProviders(discover bool, problems map[string]string) (map[string]bool, error) {
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	a.catalogMu.Lock()
	defer a.catalogMu.Unlock()
	accounts, _, err := provider.Accounts(dir)
	if err != nil {
		return nil, err
	}
	cached, err := a.db.CatalogProviders()
	if err != nil {
		return nil, err
	}
	providers := map[string]bool{}
	for _, account := range accounts {
		id := account.Provider
		if _, seen := providers[id]; seen || account.AuthError != "" {
			continue
		}
		p, ok := codex.ProviderByID(id)
		if !ok || p.JudgeOnly {
			continue
		}
		providers[id] = !slices.Contains(cached, id)
		if !providers[id] {
			continue
		}
		revisions := catalogRevisions(accounts, id)
		if problem, failed := a.catalogProblems[id]; failed && slices.Equal(problem.accounts, revisions) {
			problems[id] = problem.reason
			continue
		}
		delete(a.catalogProblems, id)
		if discover {
			a.startCatalog(dir, p, revisions)
		}
	}
	maps.DeleteFunc(a.catalogProblems, func(id string, _ catalogProblem) bool { return !providers[id] })
	return providers, nil
}

func (a *consoleAPI) saveChatModels(r *http.Request) (any, error) {
	var body struct {
		config.ModelName
		Shown *bool `json:"shown"`
	}
	if err := decode(r, &body, 4096); err != nil {
		return nil, err
	}
	if body.Shown == nil {
		return nil, &apiError{400, "shown에 체크 여부가 필요합니다"}
	}
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	c, err := a.readChatCatalog(r.Context(), false)
	if err != nil {
		return nil, err
	}
	candidates := make(map[config.ModelName]bool, len(c.Models))
	for _, m := range c.Models {
		candidates[m.ModelName] = true
	}
	if !candidates[body.ModelName] {
		return nil, &apiError{400, "대화에서 고를 수 없는 모델입니다"}
	}
	selected := []config.ModelName{}
	for _, name := range c.selected {
		if name != body.ModelName && (candidates[name] || c.providers[name.Provider]) {
			selected = append(selected, name)
		}
	}
	if *body.Shown {
		selected = append(selected, body.ModelName)
	}
	if err := config.SaveChatModels(a.home, selected); err != nil {
		return nil, err
	}
	a.settingsChanged()
	return okResult(nil)
}
