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
	failure := provider.RefreshCatalog(r.Context(), dir, p, a.providerClient, a.db)
	rows, err := a.listedModels(r.Context(), []string{body.Provider})
	if err != nil {
		return nil, err
	}
	result := map[string]any{"models": rows}
	if failure != nil {
		result["error"] = failure.Error()
	} else {
		a.settingsChanged()
	}
	return result, nil
}
