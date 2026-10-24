package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoleConfiguration(t *testing.T) {
	path, err := filepath.Abs("theora.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("registered provider", func(t *testing.T) {
		original := Providers
		defer func() { Providers = original }()
		Providers = append(append([]string{}, original...), "orca")
		cfg, err := Parse(path, []byte(`{"roles":{"implementer":{"provider":"orca","model":"model","effort":"high"}}}`))
		if err != nil || cfg.Roles.Implementer.Provider != "orca" {
			t.Fatalf("role=%+v err=%v", cfg.Roles.Implementer, err)
		}
	})
	for _, tc := range []struct {
		name, roles string
		check       func(*testing.T, Roles)
	}{
		{"coral", `"implementer":{"provider":"coral","model":"deepseek","effort":"high"}`, func(t *testing.T, r Roles) {
			if r.Implementer.Provider != "coral" {
				t.Fatal(r)
			}
		}},
		{"hive", `"implementer":{"provider":"hive","model":"zai-org/glm-5.3-flash","effort":"high"}`, func(t *testing.T, r Roles) {
			if r.Implementer.Provider != "hive" {
				t.Fatal(r)
			}
		}},
		{"inheritance", `"implementer":` + listJSON, func(t *testing.T, r Roles) {
			entries := r.Implementer.Entries()
			if len(entries) != 3 || entries[0].Provider != "xai" || entries[1].Provider != "codex" || entries[2].Provider != "claude" {
				t.Fatal(entries)
			}
			if !reflect.DeepEqual(r.Maestro, r.Implementer) || !reflect.DeepEqual(r.Briefer, r.Maestro) || !rolesEqual(r.Curator, Role{}) {
				t.Fatal(r)
			}
		}},
		{"object overrides first parent", `"implementer":` + listJSON + `,"maestro":{"effort":"low"}`, func(t *testing.T, r Roles) {
			want := Role{Provider: "xai", Model: "grok-4.7", Effort: "low"}
			if !reflect.DeepEqual(r.Maestro, want) || !reflect.DeepEqual(r.Briefer, want) {
				t.Fatal(r)
			}
		}},
		{"array does not inherit", `"maestro":{"service_tier":"priority"},"curator":[{"provider":"xai","model":"one","effort":"high"},{"provider":"codex","model":"two","effort":"low"}]`, func(t *testing.T, r Roles) {
			entries := r.Curator.Entries()
			if len(entries) != 2 || entries[0].ServiceTier != "" || entries[1].Model != "two" {
				t.Fatal(entries)
			}
		}},
		{"optional enabled", `"maestro":{"service_tier":"priority"},"curator":{"effort":"low"}`, func(t *testing.T, r Roles) {
			want := r.Maestro
			want.Effort = "low"
			if !reflect.DeepEqual(r.Curator, want) {
				t.Fatal(r)
			}
		}},
		{"explicit tier stops inheritance", `"implementer":{"service_tier":"priority"},"maestro":{"service_tier":"default"}`, func(t *testing.T, r Roles) {
			if r.Maestro.ServiceTier != "default" || r.Briefer.ServiceTier != "default" {
				t.Fatal(r)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse(path, []byte(`{"roles":{`+tc.roles+`}}`))
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, cfg.Roles)
		})
	}
	for _, raw := range []string{
		`"implementer":1`, `"implementer":[]`, `"implementer":[{"model":"m","effort":"high"}]`,
		`"implementer":[{"provider":"codex","model":"","effort":"high"}]`,
		`"implementer":[{"provider":"codex","model":"m"}]`,
		`"implementer":[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"m","effort":"low"}]`,
		`"implementer":{"provider":"xai","service_tier":"priority"}`, `"implementer":{"provider":"claude","service_tier":"priority"}`,
		`"implementer":{"provider":"openai"}`, `"curator":null`, `"curator":[]`,
		`"implementer":{"provider":""}`, `"implementer":{"model":""}`, `"implementer":{"effort":""}`,
		`"curator":{"effort":" "}`,
	} {
		if _, err := Parse(path, []byte(`{"roles":{`+raw+`}}`)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
