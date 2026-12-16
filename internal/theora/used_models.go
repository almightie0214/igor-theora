package theora

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
)

type usedModel struct {
	config.ModelName
	ContextWindow int `json:"context_window,omitzero"`
	// Efforts is null when neither the list nor a measurement says; [] when the model takes none.
	Efforts []string `json:"efforts"`
	Used    bool     `json:"used"`
	Roles   []string `json:"roles,omitempty"`
	New     bool     `json:"new,omitzero"`
}

type usedCatalog struct {
	Default  *config.Target    `json:"default"`
	Models   []usedModel       `json:"models"`
	Problems map[string]string `json:"problems"`
	// QueriedAt is the oldest lookup among the providers in this console run.
	QueriedAt *time.Time `json:"queried_at"`
	// EffortCandidates are what a conversation offers for a model whose efforts nobody knows yet;
	// its first request measures them.
	EffortCandidates []string `json:"effort_candidates"`
	unused           []config.ModelName
	usedBy           map[config.ModelName][]string
}

type lookup int

const (
	noLookup lookup = iota
	staleLookup
	fullLookup
)

func (a *consoleAPI) usedModels(r *http.Request) (any, error) {
	return a.readUsedModels(r.Context(), staleLookup)
}

func (a *consoleAPI) refreshUsedModels(r *http.Request) (any, error) {
	jobs, err := a.usedProviders(r.Context(), &usedCatalog{}, fullLookup)
	if err != nil {
		return nil, err
	}
	for _, job := range jobs {
		select {
		case <-job.done:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	return a.readUsedModels(r.Context(), noLookup)
}

func (a *consoleAPI) readUsedModels(ctx context.Context, mode lookup) (*usedCatalog, error) {
	roles, err := configuredRoles(a.home)
	if err != nil {
		return nil, err
	}
	unused, err := config.ReadUnusedModels(a.home)
	if err != nil {
		return nil, err
	}
	c := &usedCatalog{Models: []usedModel{}, Problems: map[string]string{}, EffortCandidates: provider.EffortCandidates, unused: unused}
	if len(roles.Assistant) > 0 {
		target := roles.Assistant[0]
		target.ContextWindow = 0
		c.Default = &target
	}
	c.usedBy = rolesUsing(roles)
	if _, err := a.usedProviders(ctx, c, mode); err != nil {
		return nil, err
	}
	return c, nil
}

// rolesUsing names the roles that keep each model in use. The default model stands for
// the assistant; the judge picks outside this list.
func rolesUsing(roles config.Roles) map[config.ModelName][]string {
	usedBy := map[config.ModelName][]string{}
	for role, targets := range roles.All() {
		if role == "assistant" || role == "judge" {
			continue
		}
		for _, t := range targets {
			name := config.ModelName{Provider: t.Provider, Model: t.Model}
			if !slices.Contains(usedBy[name], role) {
				usedBy[name] = append(usedBy[name], role)
			}
		}
	}
	return usedBy
}

func (c *usedCatalog) isDefault(name config.ModelName) bool {
	return c.Default != nil && c.Default.Provider == name.Provider && c.Default.Model == name.Model
}

func (c *usedCatalog) listed(name config.ModelName) bool {
	return slices.ContainsFunc(c.Models, func(m usedModel) bool { return m.ModelName == name })
}

// usedProviders reads each provider once unless a full refresh will read it after the jobs finish.
// staleLookup starts a lookup for a provider not looked up in this run, past six hours,
// or whose accounts changed since; fullLookup starts one for every provider.
func (a *consoleAPI) usedProviders(ctx context.Context, c *usedCatalog, mode lookup) ([]*catalogJob, error) {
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
	byProvider := make(map[string][]provider.AccountInfo)
	for _, account := range accounts {
		byProvider[account.Provider] = append(byProvider[account.Provider], account)
	}
	var jobs []*catalogJob
	for _, id := range slices.Sorted(maps.Keys(byProvider)) {
		group := byProvider[id]
		if !slices.ContainsFunc(group, func(account provider.AccountInfo) bool { return account.AuthError == "" }) {
			continue
		}
		p, ok := codex.ProviderByID(id)
		if !ok || p.JudgeOnly {
			continue
		}
		if mode == fullLookup {
			jobs = append(jobs, a.startCatalog(dir, p, true))
			continue
		}
		snapshot, err := provider.ReadCatalog(ctx, a.db, id, group)
		if err != nil {
			return nil, err
		}
		a.note(c, id, snapshot)
		if mode == staleLookup && snapshot.Stale {
			jobs = append(jobs, a.startCatalog(dir, p, false))
		}
	}
	return jobs, nil
}

func (a *consoleAPI) note(c *usedCatalog, id string, snapshot provider.CatalogSnapshot) {
	if snapshot.Problem != nil {
		c.Problems[id] = snapshot.Problem.Error()
	}
	if at := snapshot.At; !at.IsZero() && (c.QueriedAt == nil || at.Before(*c.QueriedAt)) {
		c.QueriedAt = &at
	}
	for _, model := range slices.Sorted(maps.Keys(snapshot.Models)) {
		info := snapshot.Models[model]
		if info.ManualOnly {
			continue
		}
		name := config.ModelName{Provider: id, Model: model}
		roles := c.usedBy[name]
		used := c.isDefault(name) || len(roles) > 0 || !slices.Contains(c.unused, name)
		c.Models = append(c.Models, usedModel{name, info.Window, info.Efforts, used, roles, a.db.IsNewModel(name)})
	}
}

func (a *consoleAPI) saveUsedModel(r *http.Request) (any, error) {
	var body struct {
		config.ModelName
		Used *bool `json:"used"`
	}
	if err := decode(r, &body, 4096); err != nil {
		return nil, err
	}
	if body.Used == nil {
		return nil, &apiError{400, "used에 켜기 여부가 필요합니다"}
	}
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	c, err := a.readUsedModels(r.Context(), noLookup)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(c.Models, func(m usedModel) bool { return m.ModelName == body.ModelName })
	switch {
	case i < 0:
		return nil, &apiError{400, "사용 모델 후보가 아닙니다"}
	case !*body.Used && c.isDefault(body.ModelName):
		return nil, &apiError{400, "새 대화의 기본 모델이라 끌 수 없습니다"}
	case !*body.Used && len(c.Models[i].Roles) > 0:
		return nil, &apiError{400, "역할이 쓰는 모델이라 끌 수 없습니다. 역할에서 빼야 끌 수 있습니다"}
	}
	unused := c.keptUnused(body.ModelName)
	if !*body.Used {
		unused = append(unused, body.ModelName)
	}
	if err := config.SaveUnusedModels(a.home, unused); err != nil {
		return nil, err
	}
	a.settingsChanged()
	return okResult(nil)
}

// keptUnused is the off list without changed. An entry goes only when its provider
// lists models without it; a provider signed out, unreadable or not yet listed keeps its entries.
func (c *usedCatalog) keptUnused(changed config.ModelName) []config.ModelName {
	unused := []config.ModelName{}
	for _, name := range c.unused {
		listing := slices.ContainsFunc(c.Models, func(m usedModel) bool { return m.Provider == name.Provider })
		if name != changed && (c.listed(name) || !listing) {
			unused = append(unused, name)
		}
	}
	return unused
}
