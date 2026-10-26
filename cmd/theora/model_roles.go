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

// dropUnknown skips an unknown window; otherwise the whole list is refused.
func resolveRoleList(name string, role config.Role, catalogs map[string]map[string]int, dropUnknown bool, logger *slog.Logger) (engine.Role, error) {
	var targets []codex.Target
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
		targets = append(targets, codex.Target{Provider: entry.Provider, Model: entry.Model, Effort: entry.Effort, ServiceTier: entry.ServiceTier, ContextTokens: window})
		sources = append(sources, source)
	}
	if len(targets) == 0 {
		return engine.Role{}, fmt.Errorf("%w: %v", errRunContextInvalid, lastErr)
	}
	result := engine.Role{Provider: targets[0].Provider, Model: targets[0].Model, Effort: targets[0].Effort, ServiceTier: targets[0].ServiceTier, ContextTokens: targets[0].ContextTokens}
	if len(targets) > 1 {
		result.Fallback = targets[1:]
	}
	for i, target := range targets {
		logger.Info("role context window", "role", name, "provider", target.Provider, "model", target.Model, "context_tokens", target.ContextTokens, "source", sources[i], "service_tier", target.ServiceTier)
	}
	return result, nil
}

func roleProviders(ctx context.Context, client func(context.Context, string) (*codex.Client, error)) map[string]bool {
	available := make(map[string]bool)
	for _, provider := range codex.Providers {
		_, err := client(ctx, provider.ID)
		var exhausted *codex.ErrAccountExhausted
		// Exhaustion is a request-time backoff, not missing setup (§8.4).
		if err == nil || errors.As(err, &exhausted) {
			available[provider.ID] = true
		}
	}
	return available
}

func availableRoles(roles config.Roles, available map[string]bool) config.Roles {
	for _, role := range []*config.Role{&roles.Implementer, &roles.Reviewer, &roles.Maestro, &roles.Briefer, &roles.Curator, &roles.Retro, &roles.Checker, &roles.Librarian} {
		var entries []config.Role
		for _, entry := range role.Entries() {
			if available[entry.Provider] {
				entries = append(entries, entry)
			}
		}
		*role = config.Role{}
		if len(entries) > 0 {
			*role = entries[0]
			role.Fallback = entries[1:]
		}
	}
	return roles
}
