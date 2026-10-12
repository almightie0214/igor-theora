package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRoleValidationOrder(t *testing.T) {
	providerError := "provider must be codex, claude, or xai"
	tierError := "service_tier는 codex provider에만 쓴다"
	contextError := "context_tokens must not be negative"
	for _, tc := range []struct {
		name    string
		bad     Role
		message string
	}{
		{"unknown provider", Role{Provider: "other"}, providerError},
		{"empty provider", Role{}, providerError},
		{"provider before tier and context", Role{Provider: "other", ServiceTier: "priority", ContextTokens: -1}, providerError},
		{"claude tier before context", Role{Provider: "claude", ServiceTier: "priority", ContextTokens: -1}, tierError},
		{"xai tier before context", Role{Provider: "xai", ServiceTier: "priority", ContextTokens: -1}, tierError},
		{"negative context", Role{Provider: "codex", ContextTokens: -1}, contextError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roles := Roles{Implementer: tc.bad, Reviewer: tc.bad, Maestro: tc.bad, Briefer: tc.bad}
			testRoleErrors(t, roles, [4]string{tc.message, tc.message, tc.message, tc.message})
		})
	}
	t.Run("role order before field order", func(t *testing.T) {
		roles := Roles{
			Implementer: Role{Provider: "codex", ContextTokens: -1},
			Reviewer:    Role{Provider: "xai", ServiceTier: "priority"},
			Maestro:     Role{Provider: "other"},
			Briefer:     Role{Provider: "codex", ContextTokens: -1},
		}
		testRoleErrors(t, roles, [4]string{contextError, tierError, providerError, contextError})
	})
	t.Run("valid roles", func(t *testing.T) {
		roles := Roles{
			Implementer: Role{Provider: "codex", ServiceTier: " arbitrary value ", ContextTokens: 123},
			Reviewer:    Role{Provider: "claude"},
			Maestro:     Role{Provider: "xai"},
			Briefer:     Role{Provider: "codex"},
			Designer:    Role{Provider: "codex"},
		}
		if err := validateRoles(roles); err != nil {
			t.Fatalf("valid roles rejected: %v", err)
		}
	})
	t.Run("omitted maestro inherits invalid tier", testInheritedTierError)
}

func testRoleErrors(t *testing.T, roles Roles, messages [4]string) {
	valid := Role{Provider: "codex"}
	roles.Designer = valid
	for index, name := range []string{"implementer", "reviewer", "maestro", "briefer"} {
		want := fmt.Sprintf("roles.%s.%s", name, messages[index])
		for iteration := 0; iteration < 100; iteration++ {
			if err := validateRoles(roles); err == nil || err.Error() != want {
				t.Fatalf("iteration %d: error = %v; want %q", iteration, err, want)
			}
		}
		switch name {
		case "implementer":
			roles.Implementer = valid
		case "reviewer":
			roles.Reviewer = valid
		case "maestro":
			roles.Maestro = valid
		case "briefer":
			roles.Briefer = valid
		}
	}
	if err := validateRoles(roles); err != nil {
		t.Fatalf("valid roles rejected: %v", err)
	}
}

func testInheritedTierError(t *testing.T) {
	for _, provider := range []string{"claude", "xai"} {
		t.Run(provider, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			data := fmt.Sprintf(`{"roles":{"implementer":{"provider":%q,"service_tier":"priority"}}}`, provider)
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			want := "roles.implementer.service_tier는 codex provider에만 쓴다"
			for iteration := 0; iteration < 100; iteration++ {
				if _, err := Load(path); err == nil || err.Error() != want {
					t.Fatalf("iteration %d: error = %v; want %q", iteration, err, want)
				}
			}
		})
	}
}
