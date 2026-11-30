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
	t.Run("CLI providers", func(t *testing.T) { checkCLIProviderConfiguration(t, path) })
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
		{"vertex", `"implementer":{"provider":"vertex","model":"gemini-4-argon","effort":"high"}`, func(t *testing.T, r Roles) {
			if r.Implementer.Provider != "vertex" {
				t.Fatal(r)
			}
		}},
		{"coral", `"implementer":{"provider":"coral","model":"deepseek","effort":"high"}`, func(t *testing.T, r Roles) {
			if r.Implementer.Provider != "coral" {
				t.Fatal(r)
			}
		}},
		{"tokenharbor", `"implementer":{"provider":"tokenharbor","model":"claude-opus-5.5","effort":"high"}`, func(t *testing.T, r Roles) {
			if r.Implementer.Provider != "tokenharbor" {
				t.Fatal(r)
			}
		}},
		{"hive", `"implementer":{"provider":"hive","model":"zai-org/glm-5.3-flash","effort":"high"}`, func(t *testing.T, r Roles) {
			if r.Implementer.Provider != "hive" {
				t.Fatal(r)
			}
		}},
		{"implementer list", `"implementer":` + listJSON, func(t *testing.T, r Roles) {
			entries := r.Implementer.Entries()
			if len(entries) != 3 || entries[0].Provider != "xai" || entries[1].Provider != "codex" || entries[2].Provider != "claude" {
				t.Fatal(entries)
			}
			if !rolesEqual(r.Retro, Role{}) || !rolesEqual(r.Reviewer, Role{}) {
				t.Fatal(r)
			}
		}},
		{"single item array does not inherit", `"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"},"retro":[{"provider":"xai","model":"one","effort":"high"}]`, func(t *testing.T, r Roles) {
			entries := r.Retro.Entries()
			if len(entries) != 1 || entries[0].ServiceTier != "" {
				t.Fatal(entries)
			}
		}},
		{"optional without reviewer", `"retro":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}`, func(t *testing.T, r Roles) {
			want := Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "low"}
			if !reflect.DeepEqual(r.Retro, want) {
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

func checkCLIProviderConfiguration(t *testing.T, path string) {
	for _, provider := range []string{"agy", "claudecode"} {
		t.Run(provider, func(t *testing.T) {
			raw := `{"roles":{"implementer":{"provider":"` + provider + `","model":"model","effort":"high"}},"models":{"shown":["` + provider + `:model"]}}`
			cfg, err := Parse(path, []byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Roles.Implementer.Provider != provider || !reflect.DeepEqual(cfg.Models.Shown, []string{provider + ":model"}) {
				t.Fatal(cfg.Roles, cfg.Models)
			}
			_, err = Parse(path, []byte(`{"judge":{"provider":"`+provider+`","model":"model"}}`))
			if err == nil || !strings.Contains(err.Error(), "judge.provider") {
				t.Fatalf("CLI judge accepted: %v", err)
			}
		})
	}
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
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, full, 0600); err != nil {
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
		{"reviewer", `{"effort":"high"}`, "provider"},
		{"retro", `{"provider":"codex","model":"m"}`, "effort"},
		{"retro", `{"provider":"codex","effort":"low"}`, "model"},
		{"checker", `{"model":"m","effort":"low"}`, "provider"},
		{"librarian", `{"provider":"codex","model":"m"}`, "effort"},
	} {
		raw := `{"roles":{"implementer":{"provider":"codex","model":"m","effort":"high"},"reviewer":{"provider":"codex","model":"parent","effort":"max","service_tier":"priority"},"` + tc.role + `":` + tc.entry + `}}`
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
		`"implementer":{"provider":"openai"}`, `"retro":null`, `"retro":[]`,
		`"implementer":{"provider":""}`, `"implementer":{"model":""}`, `"implementer":{"effort":""}`,
		`"retro":{"effort":" "}`, `"checker":{"provider":""}`, `"librarian":{"provider":""}`,
	} {
		if _, err := Parse(path, []byte(`{"roles":{`+raw+`}}`)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	// A removed role name is an unknown key, so its value is never decoded.
	for _, raw := range []string{
		`"curator":{}`, `"curator":{"provider":"codex","model":"m","effort":"high"}`, `"curator":[{"provider":"codex","model":"m","effort":"high"}]`,
	} {
		if cfg, err := Parse(path, []byte(`{"roles":{`+raw+`}}`)); err != nil || !reflect.DeepEqual(cfg.Ignored, IgnoredKeys{Home: []string{"roles.curator"}}) {
			t.Fatalf("%s: ignored=%#v error=%v", raw, cfg.Ignored, err)
		}
	}
	checkRoleUnknownMembers(t, path)
}

// Settings files ignore unknown role members; a standalone role value, as in a console request body, rejects them.
func checkRoleUnknownMembers(t *testing.T, path string) {
	for _, tc := range []struct{ role, entry, location string }{
		{"implementer", `{"provider":"codex","model":"m","effort":"high","efort":"low"}`, "roles.implementer.efort"},
		{"implementer", `[{"provider":"codex","model":"m","effort":"high"},{"provider":"claude","model":"n","effort":"low","efort":"low"}]`, "roles.implementer[1].efort"},
		{"retro", `{"provider":"codex","model":"m","effort":"low","efort":"low"}`, "roles.retro.efort"},
		{"retro", `[{"provider":"codex","model":"m","effort":"low","efort":"low"}]`, "roles.retro[0].efort"},
	} {
		cfg, err := Parse(path, []byte(`{"roles":{"`+tc.role+`":`+tc.entry+`}}`))
		if err != nil || !reflect.DeepEqual(cfg.Ignored, IgnoredKeys{Home: []string{tc.location}}) {
			t.Fatalf("settings %s: ignored=%#v error=%v", tc.entry, cfg.Ignored, err)
		}
		list := tc.entry
		if !strings.HasPrefix(list, "[") {
			list = "[" + list + "]"
		}
		for _, body := range []string{`{"before":[],"entries":` + list + `}`, `{"before":` + list + `,"entries":[]}`} {
			var input struct {
				Before  []Role `json:"before"`
				Entries []Role `json:"entries"`
			}
			decoder := json.NewDecoder(strings.NewReader(body))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&input); err == nil || !strings.Contains(err.Error(), `unknown field "efort"`) {
				t.Fatalf("request body %s: %+v error=%v", body, input, err)
			}
		}
		var single Role
		if err := json.Unmarshal([]byte(tc.entry), &single); err == nil || !strings.Contains(err.Error(), `unknown field "efort"`) {
			t.Fatalf("standalone role %s: %+v error=%v", tc.entry, single, err)
		}
	}
}

func checkOptionalRoleConfiguration(t *testing.T) {
	for name, read := range map[string]func(Roles) Role{
		"retro":     func(r Roles) Role { return r.Retro },
		"checker":   func(r Roles) Role { return r.Checker },
		"librarian": func(r Roles) Role { return r.Librarian },
	} {
		parents := `"reviewer":[{"provider":"codex","model":"parent","effort":"max","service_tier":"priority"},{"provider":"xai","model":"fallback","effort":"high"}]`
		t.Run(name+" omitted", func(t *testing.T) {
			cfg, err := Parse("theora.json", []byte(`{"roles":{`+parents+`}}`))
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(cfg.Roles)
			var fields map[string]json.RawMessage
			if err != nil || json.Unmarshal(data, &fields) != nil || fields[name] != nil || !rolesEqual(read(cfg.Roles), Role{}) {
				t.Fatal(string(data), cfg.Roles, err)
			}
		})
		for _, tc := range []struct{ label, entry, tier string }{
			{"inherited tier", `{"provider":"codex","model":"chosen","effort":"low"}`, "priority"},
			{"empty tier", `{"provider":"codex","model":"chosen","effort":"low","service_tier":""}`, ""},
			{"default tier", `{"provider":"codex","model":"chosen","effort":"low","service_tier":"default"}`, "default"},
			{"explicit tier", `{"provider":"codex","model":"chosen","effort":"low","service_tier":"flex"}`, "flex"},
			{"array", `[{"provider":"codex","model":"chosen","effort":"low"},{"provider":"xai","model":"second","effort":"high"}]`, ""},
		} {
			t.Run(name+" "+tc.label, func(t *testing.T) {
				cfg, err := Parse("theora.json", []byte(`{"roles":{`+parents+`,"`+name+`":`+tc.entry+`}}`))
				want := Role{Provider: "codex", Model: "chosen", Effort: "low", ServiceTier: tc.tier}
				if tc.label == "array" {
					want.Fallback = []Role{{Provider: "xai", Model: "second", Effort: "high"}}
				}
				if err != nil || !reflect.DeepEqual(read(cfg.Roles), want) {
					t.Fatal(read(cfg.Roles), want, err)
				}
			})
		}
	}
}

func checkOptionalRoleSave(t *testing.T, name string) {
	for _, tc := range []struct {
		label, reviewerTier, tier string
		array                     bool
	}{
		{"turn off inherited tier", "priority", "", false},
		{"explicit tier", "priority", "flex", false},
		{"array", "priority", "", true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			path := configHome(t)
			own := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
			writeSettingsFile(t, own, `{"project":{"branch":"main"}}`)
			raw := `{"roles":{"reviewer":{"provider":"codex","model":"parent","effort":"max","service_tier":"` + tc.reviewerTier + `"}},"limits":{"no_progress_window":7}}`
			writeSettingsFile(t, path, raw)
			want := Role{Provider: "codex", Model: "chosen", Effort: "low", ServiceTier: tc.tier}
			if tc.array {
				want.Fallback = []Role{{Provider: "xai", Model: "second", Effort: "high"}}
			}
			revision, err := SaveRole(path, name, nil, want.Entries(), nil)
			if err != nil {
				t.Fatal(err)
			}
			data := readSettingsFile(t, path)
			cfg, err := Load(own)
			role := map[string]Role{"retro": cfg.Roles.Retro, "checker": cfg.Roles.Checker, "librarian": cfg.Roles.Librarian}[name]
			if err != nil || !rolesEqual(role, want) || revision != rolesRevision(data) {
				t.Fatal(role, want, revision, err)
			}
			if !tc.array && tc.tier == "" && tc.reviewerTier == "priority" && role.ServiceTier != "default" {
				t.Fatal("off tier not explicit", role)
			}
			prior := rawFields(t, rawFields(t, []byte(raw))["roles"])
			saved := rawFields(t, rawFields(t, data)["roles"])
			if string(prior["reviewer"]) != string(saved["reviewer"]) || cfg.Limits.NoProgressWindow != 7 {
				t.Fatal("other settings changed", string(data))
			}
			checkOptionalRoleEdits(t, path, own, name, role)
		})
	}
}

func checkOptionalRoleEdits(t *testing.T, path, own, name string, role Role) {
	before := readSettingsFile(t, path)
	if _, err := SaveRole(path, name, nil, role.Entries(), nil); err != ErrConfigChanged {
		t.Fatal("stale role accepted", err)
	}
	if string(readSettingsFile(t, path)) != string(before) {
		t.Fatal("stale save changed file")
	}
	if _, err := SaveRole(path, name, role.Entries(), []Role{{Provider: "codex", Model: "invalid"}}, nil); err == nil {
		t.Fatal("invalid role accepted")
	}
	if string(readSettingsFile(t, path)) != string(before) {
		t.Fatal("invalid save changed file")
	}
	if _, err := SaveRole(path, name, role.Entries(), nil, nil); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(own)
	data, encodeErr := json.Marshal(cfg.Roles)
	if err != nil || encodeErr != nil || rawFields(t, data)[name] != nil || rawFields(t, rawFields(t, readSettingsFile(t, path))["roles"])[name] != nil {
		t.Fatal("disabled role retained", string(data), err, encodeErr)
	}
}
