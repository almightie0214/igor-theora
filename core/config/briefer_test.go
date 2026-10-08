package config

import (
	"encoding/json"
	"os"
	"testing"
)

func TestBrieferRoleInheritsMaestro(t *testing.T) {
	for _, text := range []string{
		`{}`,
		`{"roles":{"implementer":{"provider":"xai","model":"grok-4.7","context_tokens":4321}}}`,
		`{"roles":{"implementer":{"effort":"low"},"maestro":{"model":"custom","context_tokens":1234,"service_tier":"priority"}}}`,
	} {
		_, cfg, _ := rolesFile(t, text)
		if !rolesEqual(cfg.Roles.Briefer, cfg.Roles.Maestro) {
			t.Fatalf("%s: %+v", text, cfg.Roles)
		}
	}
	_, cfg, _ := rolesFile(t, `{"roles":{"maestro":{"service_tier":"priority","context_tokens":1234},"briefer":{"service_tier":"","context_tokens":0,"effort":"low"}}}`)
	if cfg.Roles.Briefer.ServiceTier != "" || cfg.Roles.Briefer.ContextTokens != 0 || cfg.Roles.Briefer.Effort != "low" {
		t.Fatal(cfg.Roles)
	}
	path, _, _ := rolesFile(t, `{}`)
	for _, text := range []string{`{"provider":"other"}`, `{"provider":"xai","service_tier":"priority"}`, `{"context_tokens":-1}`, `{"unknown":1}`, `null`} {
		if err := os.WriteFile(path, []byte(`{"roles":{"briefer":`+text+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted %s", text)
		}
	}
}

func TestSaveRolesBrieferKey(t *testing.T) {
	for _, existing := range []bool{false, true} {
		raw := `{"roles":{"maestro":{"service_tier":"priority","context_tokens":1234}}}`
		if existing {
			raw = `{"roles":{"maestro":{"service_tier":"priority","context_tokens":1234},"briefer":{}}}`
		}
		path, cfg, revision := rolesFile(t, raw)
		next, err := SaveRoles(path, cfg.Roles, revision)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		var fields struct{ Roles map[string]json.RawMessage }
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if (fields.Roles["briefer"] != nil) != existing {
			t.Fatalf("briefer omission: %s", data)
		}
		cfg.Roles.Briefer.ServiceTier = ""
		cfg.Roles.Briefer.ContextTokens = 0
		if _, err := SaveRoles(path, cfg.Roles, next); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Roles.Briefer.ServiceTier != "default" || got.Roles.Briefer.ContextTokens != 0 {
			t.Fatalf("%+v %v", got.Roles, err)
		}
	}
}
