package theora

import (
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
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

func (a *consoleAPI) models(r *http.Request) (any, error) {
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	providers, err := a.db.ModelProviders(registry)
	if err != nil {
		return nil, err
	}
	rows := []listedModel{}
	for _, p := range providers {
		catalog, err := a.db.LoadModels(r.Context(), p)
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

type catalogJob struct {
	done chan struct{}
	err  error
}

// The caller holds catalogMu. A refresh a person asks for and automatic discovery share the result.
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
		// The lists that Theora writes wait for the models of a new account.
		job.err = errors.Join(job.err, a.bindRoles())
		a.catalogMu.Lock()
		delete(a.catalogJobs, key)
		close(job.done)
		a.catalogMu.Unlock()
		a.settingsChanged()
	})
	return job
}
