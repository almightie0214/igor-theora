package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadServiceTierDefaultStopsInheritance(t *testing.T) {
	for _, test := range []struct{ name, maestro, want string }{
		{"default", `,"maestro":{"service_tier":"default"}`, "default"},
		{"absent role", ``, "priority"},
		{"absent key", `,"maestro":{"model":"custom"}`, "priority"},
		{"empty", `,"maestro":{"service_tier":""}`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, cfg, _ := rolesFile(t, `{"roles":{"implementer":{"service_tier":"priority"}`+test.maestro+`}}`)
			if cfg.Roles.Maestro.ServiceTier != test.want {
				t.Fatalf("maestro tier = %q; want %q", cfg.Roles.Maestro.ServiceTier, test.want)
			}
		})
	}
}

func TestSaveRolesOmitsUnneededDefault(t *testing.T) {
	for _, tier := range []string{"", "default"} {
		path, cfg, revision := rolesFile(t, `{"roles":{"implementer":{"service_tier":"`+tier+`"}}}`)
		cfg.Roles.Maestro.ServiceTier = "default"
		cfg.Roles.Reviewer.ServiceTier = "default"
		if _, err := SaveRoles(path, cfg.Roles, revision); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var fields struct {
			Roles map[string]map[string]json.RawMessage
		}
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if _, ok := fields.Roles["maestro"]; ok {
			t.Fatalf("unnecessary maestro: %s", data)
		}
		for name, role := range fields.Roles {
			if _, ok := role["service_tier"]; ok {
				t.Fatalf("unnecessary tier for %s: %s", name, data)
			}
		}
	}
}

func TestServiceTierDefaultAllowedForAnyProvider(t *testing.T) {
	for _, name := range []string{"implementer", "reviewer", "maestro"} {
		for _, test := range []struct {
			provider, tier string
			wantError      bool
		}{
			{"codex", "default", false},
			{"claude", "default", false},
			{"xai", "default", false},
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
