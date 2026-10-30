package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func consoleShownWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/settings/models", true, false, consoleRouteBody{media: "application/json", limit: 64 * 1024}, func(c *consoleControl, _ context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
		return c.shownModels(data)
	})}
}

func (c *consoleControl) shownModels(data []byte) (consoleRow, int, error) {
	var input struct {
		Revision string `json:"revision"`
		config.Models
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	revision, err := config.SaveShownModels(settingsPath(), input.Models, input.Revision)
	code := 200
	if err != nil {
		code = 400
	}
	if errors.Is(err, config.ErrConfigChanged) {
		code = 409
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		code = 500
	}
	return consoleRow{"previous_revision": input.Revision, "revision": revision}, code, err
}

// Saved choices never depend on a live provider catalog or on configured roles.
func consoleSavedModels(models config.Models) map[string][]consoleModelItem {
	choices := map[string][]consoleModelItem{}
	for _, provider := range accountProviders {
		choices[provider] = []consoleModelItem{}
	}
	for _, key := range models.Shown {
		provider, id, _ := strings.Cut(key, ":")
		caps := models.Capabilities[key]
		tiers := []codex.ServiceTier(nil)
		if caps.ServiceTiers != nil {
			tiers = []codex.ServiceTier{}
		}
		for _, tier := range caps.ServiceTiers {
			tiers = append(tiers, codex.ServiceTier{ID: tier.ID, Name: tier.Name, Description: tier.Description})
		}
		choices[provider] = append(choices[provider], consoleModelItem{ID: id, Listed: true, ContextTokens: caps.ContextTokens, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: caps.ReasoningEfforts, ServiceTiers: tiers}})
	}
	return choices
}

func consoleSavedCatalog(models config.Models, provider string) map[string]int {
	windows := map[string]int{}
	for _, key := range models.Shown {
		p, id, _ := strings.Cut(key, ":")
		if p == provider {
			windows[id] = models.Capabilities[key].ContextTokens
		}
	}
	return windows
}
