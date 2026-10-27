package config

import (
	"encoding/json"
	"os"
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
	t.Run("optional roles", checkOptionalRoleConfiguration)
	t.Run("serialized roles", checkRoleRoundTrips)
	t.Run("invalid roles", func(t *testing.T) { checkRoleConfigurationErrors(t, path) })
	for _, tc := range []struct {
		name, roles string
		check       func(*testing.T, Roles)
	}{
		{"empty required roles", ``, func(t *testing.T, r Roles) {
			if !reflect.DeepEqual(r, Roles{}) || validateRoles(r) != nil {
				t.Fatal(r)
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

func checkRoleRoundTrips(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"empty", `{}`},
		{"implementer only", `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`},
		{"reviewer only", `{"roles":{"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, ".theora", "config", "theora.json")
			cfg, err := Parse(path, []byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			roles, err := json.Marshal(cfg.Roles)
			if err != nil {
				t.Fatal(err)
			}
			full, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string][]byte{"roles": []byte(`{"roles":` + string(roles) + `}`), "config": full, "saved": saved} {
				t.Run(name, func(t *testing.T) {
					got, err := Parse(path, data)
					if err != nil || !reflect.DeepEqual(got.Roles, cfg.Roles) {
						t.Fatalf("serialized roles changed meaning: roles=%+v want=%+v err=%v", got.Roles, cfg.Roles, err)
					}
				})
			}
		})
	}
}

func checkRequiredRoleFields(t *testing.T, path string) {
	for _, tc := range []struct{ role, entry, field string }{
		{"implementer", `{"model":"m","effort":"high"}`, "provider"},
		{"implementer", `{"provider":"codex","effort":"high"}`, "model"},
		{"implementer", `{"provider":"codex","model":"m"}`, "effort"},
		{"maestro", `{"effort":"high"}`, "provider"},
		{"briefer", `{"model":"m","effort":"high"}`, "provider"},
		{"curator", `{"provider":"codex","model":"m"}`, "effort"},
		{"librarian", `{"provider":"codex","model":"m"}`, "effort"},
	} {
		raw := `{"roles":{"implementer":{"provider":"codex","model":"m","effort":"high"},"` + tc.role + `":` + tc.entry + `}}`
		if _, err := Parse(path, []byte(raw)); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Fatalf("accepted missing %s in %s: %v", tc.field, tc.role, err)
		}
	}
}

func checkRoleConfigurationErrors(t *testing.T, path string) {
	for _, raw := range []string{
		`"implementer":1`, `"implementer":[]`, `"implementer":[{"model":"m","effort":"high"}]`,
		`"implementer":[{"provider":"codex","model":"","effort":"high"}]`,
		`"implementer":[{"provider":"codex","model":"m"}]`,
		`"implementer":[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"m","effort":"low"}]`,
		`"implementer":{"provider":"xai","service_tier":"priority"}`, `"implementer":{"provider":"claude","service_tier":"priority"}`,
		`"implementer":{"provider":"openai"}`, `"curator":null`, `"curator":[]`,
		`"implementer":{"provider":""}`, `"implementer":{"model":""}`, `"implementer":{"effort":""}`,
		`"curator":{"effort":" "}`, `"checker":{"provider":""}`, `"librarian":{"provider":""}`,
	} {
		if _, err := Parse(path, []byte(`{"roles":{`+raw+`}}`)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func checkOptionalRoleConfiguration(t *testing.T) {
	for name, read := range map[string]func(Roles) Role{
		"checker":   func(r Roles) Role { return r.Checker },
		"librarian": func(r Roles) Role { return r.Librarian },
	} {
		t.Run(name+" omitted", func(t *testing.T) {
			cfg, err := Parse("theora.json", []byte(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(cfg.Roles)
			var fields map[string]json.RawMessage
			if err != nil || json.Unmarshal(data, &fields) != nil || fields[name] != nil || !rolesEqual(read(cfg.Roles), Role{}) {
				t.Fatal(string(data), cfg.Roles, err)
			}
		})
		t.Run(name+" chooses model", func(t *testing.T) {
			cfg, err := Parse("theora.json", []byte(`{"roles":{"maestro":`+listJSON+`,"`+name+`":{"provider":"xai","model":"grok-4.7","effort":"low"}}}`))
			if err != nil {
				t.Fatal(err)
			}
			want := cfg.Roles.Maestro.Entries()[0]
			want.Effort = "low"
			if !reflect.DeepEqual(read(cfg.Roles), want) {
				t.Fatal(read(cfg.Roles), want)
			}
		})
		t.Run(name+" save and disable", func(t *testing.T) { checkOptionalRoleSave(t, name) })
	}
}

func checkOptionalRoleSave(t *testing.T, name string) {
	path, _, _ := rolesFile(t, `{"roles":{"maestro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"},"retro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	want := Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "low"}
	if _, err := SaveRole(path, name, nil, want.Entries()); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(path, assistantData(t, path))
	role := map[string]Role{"checker": cfg.Roles.Checker, "librarian": cfg.Roles.Librarian}[name]
	if err != nil || !reflect.DeepEqual(role, Role{Provider: want.Provider, Model: want.Model, Effort: want.Effort, ServiceTier: "default"}) {
		t.Fatal(role, err)
	}
	data, err := json.Marshal(cfg.Roles)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &fields) != nil || fields[name] == nil {
		t.Fatal(string(data), err)
	}
	if _, err := SaveRole(path, name, role.Entries(), nil); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse(path, assistantData(t, path))
	role = map[string]Role{"checker": cfg.Roles.Checker, "librarian": cfg.Roles.Librarian}[name]
	if err != nil || !rolesEqual(role, Role{}) || cfg.Roles.Retro.Provider == "" {
		t.Fatal(cfg.Roles, err)
	}
	var saved struct {
		Roles map[string]json.RawMessage
	}
	data = assistantData(t, path)
	if err := json.Unmarshal(data, &saved); err != nil || saved.Roles[name] != nil {
		t.Fatal(string(data), err)
	}
}
