package config

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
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
	t.Run("checker save and disable", checkCheckerRoleSave)
	for _, tc := range []struct {
		name, roles string
		check       func(*testing.T, Roles)
	}{
		{"empty required roles", ``, func(t *testing.T, r Roles) {
			if !reflect.DeepEqual(r, Roles{}) || validateRoles(r) != nil {
				t.Fatal(r)
			}
		}},
		{"checker omitted", ``, func(t *testing.T, r Roles) {
			data, err := json.Marshal(r)
			var fields map[string]json.RawMessage
			if err != nil || json.Unmarshal(data, &fields) != nil || fields["checker"] != nil || !rolesEqual(r.Checker, Role{}) {
				t.Fatal(string(data), r, err)
			}
		}},
		{"checker chooses model", `"maestro":` + listJSON + `,"checker":{"provider":"xai","model":"grok-4.7","effort":"low"}`, func(t *testing.T, r Roles) {
			want := r.Maestro.Entries()[0]
			want.Effort = "low"
			if !reflect.DeepEqual(r.Checker, want) {
				t.Fatal(r.Checker, want)
			}
		}},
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
			if !reflect.DeepEqual(r.Maestro, r.Implementer) || !reflect.DeepEqual(r.Briefer, r.Maestro) || !rolesEqual(r.Curator, Role{}) || !rolesEqual(r.Reviewer, Role{}) {
				t.Fatal(r)
			}
		}},
		{"object replaces first parent", `"implementer":` + listJSON + `,"maestro":{"provider":"xai","model":"grok-4.7","effort":"low"}`, func(t *testing.T, r Roles) {
			want := Role{Provider: "xai", Model: "grok-4.7", Effort: "low"}
			if !reflect.DeepEqual(r.Maestro, want) || !reflect.DeepEqual(r.Briefer, want) {
				t.Fatal(r)
			}
		}},
		{"array does not inherit", `"maestro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"},"curator":[{"provider":"xai","model":"one","effort":"high"},{"provider":"codex","model":"two","effort":"low"}]`, func(t *testing.T, r Roles) {
			entries := r.Curator.Entries()
			if len(entries) != 2 || entries[0].ServiceTier != "" || entries[1].Model != "two" {
				t.Fatal(entries)
			}
		}},
		{"optional enabled", `"maestro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"},"curator":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}`, func(t *testing.T, r Roles) {
			want := r.Maestro
			want.Effort = "low"
			if !reflect.DeepEqual(r.Curator, want) {
				t.Fatal(r)
			}
		}},
		{"explicit tier stops inheritance", `"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"},"maestro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"default"}`, func(t *testing.T, r Roles) {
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
	t.Run("required fields", func(t *testing.T) { checkRequiredRoleFields(t, path) })
}

func checkRequiredRoleFields(t *testing.T, path string) {
	for _, tc := range []struct{ role, entry, field string }{
		{"implementer", `{"model":"m","effort":"high"}`, "provider"},
		{"implementer", `{"provider":"codex","effort":"high"}`, "model"},
		{"implementer", `{"provider":"codex","model":"m"}`, "effort"},
		{"maestro", `{"effort":"high"}`, "provider"},
		{"briefer", `{"model":"m","effort":"high"}`, "provider"},
		{"curator", `{"provider":"codex","model":"m"}`, "effort"},
	} {
		raw := `{"roles":{"implementer":{"provider":"codex","model":"m","effort":"high"},"` + tc.role + `":` + tc.entry + `}}`
		if _, err := Parse(path, []byte(raw)); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Fatalf("accepted missing %s in %s: %v", tc.field, tc.role, err)
		}
	}
	for _, raw := range []string{
		`"implementer":1`, `"implementer":[]`, `"implementer":[{"model":"m","effort":"high"}]`,
		`"implementer":[{"provider":"codex","model":"","effort":"high"}]`,
		`"implementer":[{"provider":"codex","model":"m"}]`,
		`"implementer":[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"m","effort":"low"}]`,
		`"implementer":{"provider":"xai","service_tier":"priority"}`, `"implementer":{"provider":"claude","service_tier":"priority"}`,
		`"implementer":{"provider":"openai"}`, `"curator":null`, `"curator":[]`,
		`"implementer":{"provider":""}`, `"implementer":{"model":""}`, `"implementer":{"effort":""}`,
		`"curator":{"effort":" "}`, `"checker":{"provider":""}`,
	} {
		if _, err := Parse(path, []byte(`{"roles":{`+raw+`}}`)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func checkCheckerRoleSave(t *testing.T) {
	path, _, _ := rolesFile(t, `{"roles":{"maestro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"},"retro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	want := Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "low"}
	if _, err := SaveRole(path, "checker", nil, want.Entries()); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil || !reflect.DeepEqual(cfg.Roles.Checker, Role{Provider: want.Provider, Model: want.Model, Effort: want.Effort, ServiceTier: "default"}) {
		t.Fatal(cfg.Roles.Checker, err)
	}
	data, err := json.Marshal(cfg.Roles)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &fields) != nil || fields["checker"] == nil {
		t.Fatal(string(data), err)
	}
	if _, err := SaveRole(path, "checker", cfg.Roles.Checker.Entries(), nil); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse(path, assistantData(t, path))
	if err != nil || !rolesEqual(cfg.Roles.Checker, Role{}) || cfg.Roles.Retro.Provider == "" {
		t.Fatal(cfg.Roles, err)
	}
	var saved struct {
		Roles map[string]json.RawMessage
	}
	data = assistantData(t, path)
	if err := json.Unmarshal(data, &saved); err != nil || saved.Roles["checker"] != nil {
		t.Fatal(string(data), err)
	}
}
