package main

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

type listedModel struct {
	Provider       string   `json:"provider"`
	Model          string   `json:"model"`
	ContextWindow  int      `json:"context_window,omitzero"`
	ProviderWindow int      `json:"provider_context_window,omitzero"`
	Configured     bool     `json:"configured"`
	ManualOnly     bool     `json:"manual_only,omitzero"`
	Efforts        []string `json:"efforts"`
	Tiers          []string `json:"service_tiers"`
}

func (a *consoleAPI) listedModels(ctx context.Context, ids []string) ([]listedModel, error) {
	rows := []listedModel{}
	for _, id := range ids {
		catalog, err := a.db.LoadModels(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, name := range slices.Sorted(maps.Keys(catalog)) {
			info := catalog[name]
			rows = append(rows, listedModel{id, name, info.Window, info.ProviderWindow, info.Configured, info.ManualOnly, info.Efforts, info.ServiceTiers})
		}
	}
	return rows, nil
}

func (a *consoleAPI) models(r *http.Request) (any, error) {
	ids, err := a.db.ModelProviders()
	if err != nil {
		return nil, err
	}
	return a.listedModels(r.Context(), ids)
}

func (a *consoleAPI) refreshModels(r *http.Request) (any, error) {
	var body struct{ Provider string }
	if err := decode(r, &body, 1024); err != nil {
		return nil, err
	}
	p, ok := codex.ProviderByID(body.Provider)
	if !ok {
		return nil, &apiError{400, "알 수 없는 provider"}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	accounts, _, err := provider.Accounts(dir)
	if err != nil {
		return nil, err
	}
	a.catalogMu.Lock()
	job := a.startCatalog(dir, p, catalogRevisions(accounts, p.ID))
	a.catalogMu.Unlock()
	select {
	case <-job.done:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	rows, err := a.listedModels(r.Context(), []string{body.Provider})
	if err != nil {
		return nil, err
	}
	result := map[string]any{"models": rows}
	if job.err != nil {
		result["error"] = job.err.Error()
	}
	return result, nil
}

type catalogJob struct {
	done chan struct{}
	err  error
}

// accountRevision names an account (key, email) and its credentials (revision).
type accountRevision struct{ key, email, revision string }

// catalogQuery is a provider's last lookup in this console run.
type catalogQuery struct {
	at       time.Time
	problem  string
	accounts []accountRevision
}

func catalogRevisions(accounts []provider.AccountInfo, id string) []accountRevision {
	var revisions []accountRevision
	for _, a := range accounts {
		if a.Provider == id {
			revisions = append(revisions, accountRevision{a.Key, a.Email, a.Revision})
		}
	}
	return revisions
}

// The caller holds catalogMu. Both the picker and automatic discovery share the result.
func (a *consoleAPI) startCatalog(dir string, p codex.Provider, accounts []accountRevision) *catalogJob {
	if job := a.catalogJobs[p.ID]; job != nil {
		return job
	}
	job := &catalogJob{done: make(chan struct{})}
	if job.err = a.ctx.Err(); job.err != nil {
		close(job.done)
		return job
	}
	a.catalogJobs[p.ID] = job
	a.wg.Go(func() {
		before, err := a.db.LoadModels(a.ctx, p.ID)
		var after map[string]codex.Model
		if err == nil {
			err = provider.RefreshCatalog(a.ctx, dir, p, a.providerClient, a.db)
		}
		if err == nil {
			after, err = a.db.LoadModels(a.ctx, p.ID)
		}
		job.err = err
		a.catalogMu.Lock()
		delete(a.catalogJobs, p.ID)
		q := catalogQuery{at: time.Now(), accounts: accounts}
		if job.err != nil {
			q.problem = job.err.Error()
		}
		a.catalogQueries[p.ID] = q
		// A provider's first list has nothing to be new against.
		if slices.ContainsFunc(slices.Collect(maps.Values(before)), func(m codex.Model) bool { return !m.ManualOnly }) {
			for name := range after {
				if _, known := before[name]; !known {
					a.newModels[config.ModelName{Provider: p.ID, Model: name}] = true
				}
			}
		}
		close(job.done)
		a.catalogMu.Unlock()
		a.settingsChanged()
	})
	return job
}
