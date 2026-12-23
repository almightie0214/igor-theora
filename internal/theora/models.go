package theora

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

type listedModel struct {
	Transport      string   `json:"transport"`
	Isolation      string   `json:"isolation"`
	Provider       string   `json:"provider"`
	Model          string   `json:"model"`
	ContextWindow  int      `json:"context_window,omitzero"`
	ProviderWindow int      `json:"provider_context_window,omitzero"`
	Configured     bool     `json:"configured"`
	ManualOnly     bool     `json:"manual_only,omitzero"`
	Efforts        []string `json:"efforts"`
	Tiers          []string `json:"service_tiers"`
}

func (a *consoleAPI) listedModels(ctx context.Context, providers []codex.Provider) ([]listedModel, error) {
	rows := []listedModel{}
	for _, p := range providers {
		catalog, err := a.db.LoadModels(ctx, p)
		if err != nil {
			return nil, err
		}
		for _, name := range slices.Sorted(maps.Keys(catalog)) {
			info := catalog[name]
			if !p.SupportsServiceTier() {
				info.ServiceTiers = nil
			}
			rows = append(rows, listedModel{p.Transport(), p.Isolation(), p.ID, name, info.Window, info.ProviderWindow, info.Configured, info.ManualOnly, info.Efforts, info.ServiceTiers})
		}
	}
	return rows, nil
}

func (a *consoleAPI) models(r *http.Request) (any, error) {
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	providers, err := a.db.ModelProviders(registry)
	if err != nil {
		return nil, err
	}
	return a.listedModels(r.Context(), providers)
}

func (a *consoleAPI) refreshModels(r *http.Request) (any, error) {
	var body struct{ Provider string }
	if err := decode(r, &body, 1024); err != nil {
		return nil, err
	}
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	p, ok := registry.Find(body.Provider)
	if !ok {
		return nil, &apiError{400, lang.Errorf("알 수 없는 provider")}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	a.catalogMu.Lock()
	job := a.startCatalog(dir, p, true)
	a.catalogMu.Unlock()
	select {
	case <-job.done:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	rows, err := a.listedModels(r.Context(), []codex.Provider{p})
	if err != nil {
		return nil, err
	}
	result := map[string]any{"models": rows}
	if job.err != nil {
		result["error"] = a.language().Error(job.err)
	}
	return result, nil
}

type catalogJob struct {
	done chan struct{}
	err  error
}

// The caller holds catalogMu. Both the picker and automatic discovery share the result.
func (a *consoleAPI) startCatalog(dir string, p codex.Provider, force bool) *catalogJob {
	key := p.CatalogKey()
	if job := a.catalogJobs[key]; job != nil {
		return job
	}
	job := &catalogJob{done: make(chan struct{})}
	if job.err = a.ctx.Err(); job.err != nil {
		close(job.done)
		return job
	}
	a.catalogJobs[key] = job
	a.wg.Go(func() {
		job.err = provider.RefreshCatalog(a.ctx, dir, p, a.providerClient, a.db, force)
		a.catalogMu.Lock()
		delete(a.catalogJobs, key)
		close(job.done)
		a.catalogMu.Unlock()
		a.settingsChanged()
	})
	return job
}
