package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

// liveRoleWindows reads one provider's own live window list for role windows.
func liveRoleWindows(ctx context.Context, client func(string) (*codex.Client, error)) func(string) (map[string]int, error) {
	return func(provider string) (map[string]int, error) {
		c, err := client(provider)
		if err != nil {
			return nil, err
		}
		if provider == "codex" {
			return c.Catalog(ctx)
		}
		return c.ModelWindows(ctx)
	}
}

// runRoleCatalog keeps a per-provider catalog: saved `models.shown`
// capabilities first, then that provider's live windows for the rest.
func runRoleCatalog(ctx context.Context, roles config.Roles, models config.Models, live func(string) (map[string]int, error), logger *slog.Logger) (map[string]map[string]int, error) {
	catalogs := map[string]map[string]int{}
	for _, entry := range consoleRoleEntries(consoleRoleLists(roles)) {
		provider := entry.Provider
		if provider == "" || catalogs[provider] != nil {
			continue
		}
		saved := consoleSavedCatalog(models, provider)
		windows, err := live(provider)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			logger.Info(provider+" catalog unavailable; falling back to context table", "error", err)
		}
		for model, window := range windows {
			if window > 0 && saved[model] <= 0 {
				saved[model] = window
			}
		}
		catalogs[provider] = saved
	}
	return catalogs, nil
}

// resolveRoleList adopts each entry's window from its own provider catalog.
// dropUnknown shortens the chain for unknown windows; compare keeps it intact.
func resolveRoleList(name string, role config.Role, catalogs map[string]map[string]int, dropUnknown bool, logger *slog.Logger) (engine.Role, error) {
	var targets []codex.Target
	var windows []int
	var sources []string
	var lastErr error
	for i, entry := range role.Entries() {
		window, source, err := config.ResolveContextTokens(name, entry, catalogs[entry.Provider])
		if err != nil {
			if !dropUnknown {
				return engine.Role{}, fmt.Errorf("%w: %v", errRunContextInvalid, err)
			}
			logger.Warn("role context window unknown", "role", name, "index", i, "provider", entry.Provider, "model", entry.Model)
			lastErr = err
			continue
		}
		targets = append(targets, codex.Target{Provider: entry.Provider, Model: entry.Model, Effort: entry.Effort, ServiceTier: entry.ServiceTier})
		windows, sources = append(windows, window), append(sources, source)
	}
	if len(targets) == 0 {
		return engine.Role{}, fmt.Errorf("%w: %v", errRunContextInvalid, lastErr)
	}
	first := targets[0]
	result := engine.Role{Provider: first.Provider, Model: first.Model, Effort: first.Effort, ServiceTier: first.ServiceTier, ContextTokens: slices.Min(windows)}
	if len(targets) > 1 {
		result.Fallback = targets[1:]
	}
	for i, target := range targets {
		logger.Info("role context window", "role", name, "provider", target.Provider, "model", target.Model, "context_tokens", windows[i], "source", sources[i], "service_tier", target.ServiceTier, "minimum", result.ContextTokens)
	}
	return result, nil
}

func checkRoleClients(ctx context.Context, roles config.Roles, p *fileProvider) error {
	lists := []config.Role{roles.Implementer, roles.Reviewer, roles.Maestro, roles.Briefer}
	checked := make(map[string]error)
	for _, role := range lists {
		for _, entry := range role.Entries() {
			if _, found := checked[entry.Provider]; found {
				continue
			}
			_, err := p.client(ctx, entry.Provider)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			checked[entry.Provider] = err
			var exhausted *codex.ErrAccountExhausted
			if err != nil && !errors.As(err, &exhausted) {
				p.logger.Info("role provider unavailable at start", "provider", entry.Provider, "error", err)
			}
		}
	}
	for _, role := range lists {
		if !listHasClient(role, checked) {
			return checked[role.Provider]
		}
	}
	return nil
}

func listHasClient(role config.Role, checked map[string]error) bool {
	for _, entry := range role.Entries() {
		var exhausted *codex.ErrAccountExhausted
		// Restored cooldown remains a request-time backoff, as in §8.4.
		if err := checked[entry.Provider]; err == nil || errors.As(err, &exhausted) {
			return true
		}
	}
	return false
}
