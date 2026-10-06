package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestServiceTierConfig(t *testing.T) {
	for _, name := range []string{"implementer", "reviewer", "maestro"} {
		for _, test := range []struct {
			provider, tier string
			wantError      bool
		}{
			{"codex", "priority", false},
			{"codex", "fast", false},
			{"codex", " arbitrary value ", false},
			{"codex", "", false},
			{"claude", "priority", true},
			{"xai", "priority", true},
			{"claude", "", false},
			{"xai", "", false},
		} {
			t.Run(name+"/"+test.provider+"/"+test.tier, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "theora.json")
				data, err := json.Marshal(map[string]any{"roles": map[string]Role{name: {Provider: test.provider, ServiceTier: test.tier}}})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				got, err := Load(path)
				if test.wantError {
					want := fmt.Sprintf("roles.%s.service_tier는 codex provider에만 쓴다", name)
					if err == nil || err.Error() != want {
						t.Fatalf("error = %v; want %q", err, want)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				role := got.Roles.Implementer
				switch name {
				case "reviewer":
					role = got.Roles.Reviewer
				case "maestro":
					role = got.Roles.Maestro
				}
				if role.ServiceTier != test.tier {
					t.Fatalf("tier = %q; want %q", role.ServiceTier, test.tier)
				}
			})
		}
	}
	path := filepath.Join(t.TempDir(), "theora.json")
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Roles.Implementer.ServiceTier != "" || got.Roles.Reviewer.ServiceTier != "" || got.Roles.Maestro.ServiceTier != "" {
		t.Fatalf("default tiers = %#v, %v", got.Roles, err)
	}
}
