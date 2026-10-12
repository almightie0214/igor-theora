package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

func runRoleCatalog(ctx context.Context, roles config.Roles, client func(string) (*codex.Client, error), logger *slog.Logger) (map[string]int, error) {
	catalog := map[string]int{}
	seen := map[string]bool{}
	for _, entry := range consoleRoleEntries(consoleRoleLists(roles)) {
		provider := entry.Provider
		if provider == "" || seen[provider] {
			continue
		}
		seen[provider] = true
		c, err := client(provider)
		var windows map[string]int
		if err == nil {
			if provider == "codex" {
				windows, err = c.Catalog(ctx)
			} else {
				windows, err = c.ModelWindows(ctx)
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			logger.Info(provider+" catalog unavailable; falling back to context table", "error", err)
			continue
		}
		for model, window := range windows {
			catalog[model] = window
		}
	}
	return catalog, nil
}

func resolveRoleList(name string, role config.Role, catalog map[string]int, logger *slog.Logger) (engine.Role, error) {
	entries := role.Entries()
	tokens := make([]int, len(entries))
	sources := make([]string, len(entries))
	minimum := 0
	result := engine.Role{Provider: role.Provider, Model: role.Model, Effort: role.Effort, ServiceTier: role.ServiceTier}
	for i, entry := range entries {
		var err error
		tokens[i], sources[i], err = config.ResolveContextTokens(name, entry, catalog)
		if err != nil {
			return engine.Role{}, fmt.Errorf("%w: %v", errRunContextInvalid, err)
		}
		if minimum == 0 || tokens[i] < minimum {
			minimum = tokens[i]
		}
		if i > 0 {
			result.Fallback = append(result.Fallback, codex.Target{Provider: entry.Provider, Model: entry.Model, Effort: entry.Effort, ServiceTier: entry.ServiceTier})
		}
	}
	for i, entry := range entries {
		logger.Info("role context window", "role", name, "provider", entry.Provider, "model", entry.Model, "context_tokens", tokens[i], "source", sources[i], "service_tier", entry.ServiceTier, "minimum", minimum)
	}
	result.ContextTokens = minimum
	return result, nil
}

func checkRoleClients(ctx context.Context, roles config.Roles, p *fileProvider) error {
	lists := []config.Role{roles.Implementer, roles.Reviewer, roles.Maestro, roles.Briefer, roles.Designer}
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
		// Restored cooldown remains a request-time backoff, as in §17.14.
		if err := checked[entry.Provider]; err == nil || errors.As(err, &exhausted) {
			return true
		}
	}
	return false
}
