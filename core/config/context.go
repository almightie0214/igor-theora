package config

import (
	"fmt"
	"slices"
	"strings"
)

// Providers lists the provider names accepted in roles and shown models.
var Providers = []string{"codex", "claude", "xai", "coral"}

// ResolveContextTokens is run-time resolution, not configuration loading.
// The source is config, catalog, or table for the adopted window.
func ResolveContextTokens(name string, role Role, catalog map[string]int) (int, string, error) {
	if role.ContextTokens < 0 {
		return 0, "", fmt.Errorf("roles.%s.context_tokens must not be negative", name)
	}
	if role.ContextTokens > 0 {
		return role.ContextTokens, "config", nil
	}
	if catalog[role.Model] > 0 {
		return catalog[role.Model], "catalog", nil
	}
	switch role.Model {
	case "gpt-6.1-sol":
		return 1050000, "table", nil
	case "grok-4.7":
		return 500000, "table", nil
	}
	if strings.HasPrefix(role.Model, "claude-opus-") {
		return 1000000, "table", nil
	}
	return 0, "", fmt.Errorf("모델 %s의 context_tokens를 roles.%s에 적어라", role.Model, name)
}

func validateRoles(roles Roles) error {
	// Keep the first error stable, including when Maestro inherits invalid settings.
	for _, entry := range []struct {
		name string
		role Role
	}{
		{"implementer", roles.Implementer},
		{"reviewer", roles.Reviewer},
		{"maestro", roles.Maestro},
		{"briefer", roles.Briefer},
	} {
		if err := validateRoleList(entry.name, entry.role); err != nil {
			return err
		}
	}
	if !rolesEqual(roles.Curator, Role{}) {
		if err := validateRoleList("curator", roles.Curator); err != nil {
			return err
		}
	}
	if !rolesEqual(roles.Retro, Role{}) {
		return validateRoleList("retro", roles.Retro)
	}
	return nil
}

func validateRoleList(name string, list Role) error {
	seen := make(map[string]bool)
	for _, role := range list.Entries() {
		if !slices.Contains(Providers, role.Provider) {
			return fmt.Errorf("roles.%s.provider must be one of %s", name, strings.Join(Providers, ", "))
		}
		if role.ServiceTier != "" && role.ServiceTier != "default" && role.Provider != "codex" {
			return fmt.Errorf("roles.%s.service_tier는 codex provider에만 쓴다", name)
		}
		if role.ContextTokens < 0 {
			return fmt.Errorf("roles.%s.context_tokens must not be negative", name)
		}
		key := role.Provider + "/" + role.Model
		if seen[key] {
			return fmt.Errorf("roles.%s duplicate target %s", name, key)
		}
		seen[key] = true
	}
	return nil
}
