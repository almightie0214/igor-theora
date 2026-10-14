package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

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
		{"designer", roles.Designer},
	} {
		if err := validateRoleList(entry.name, entry.role); err != nil {
			return err
		}
	}
	if !rolesEqual(roles.Babysitter, Role{}) {
		if err := validateRoleList("babysitter", roles.Babysitter); err != nil {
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
		switch role.Provider {
		case "codex", "claude", "xai":
		default:
			return fmt.Errorf("roles.%s.provider must be codex, claude, or xai", name)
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

func rejectMovedKeys(fields map[string]json.RawMessage) error {
	for key, value := range fields {
		if strings.EqualFold(key, "gate") {
			return fmt.Errorf("gate는 theora.gate.json으로 옮겨졌다")
		}
		if !strings.EqualFold(key, "limits") {
			continue
		}
		var limits map[string]json.RawMessage
		if err := json.Unmarshal(value, &limits); err != nil {
			return fmt.Errorf("decode limits: %w", err)
		}
		for key := range limits {
			if strings.EqualFold(key, "dirty_poll_interval") || strings.EqualFold(key, "dirty_wait_limit") {
				return fmt.Errorf("limits.dirty_poll_interval·dirty_wait_limit는 지운다")
			}
			if strings.EqualFold(key, "max_input_chars") {
				return fmt.Errorf("limits.max_input_chars는 roles.<role>.context_tokens로 옮겨졌다")
			}
		}
	}
	return nil
}
