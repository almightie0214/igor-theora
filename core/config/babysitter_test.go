package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestBabysitterRoleOptIn(t *testing.T) {
	_, cfg, _ := rolesFile(t, `{}`)
	if !rolesEqual(cfg.Roles.Babysitter, Role{}) {
		t.Fatal(cfg.Roles)
	}
	_, cfg, _ = rolesFile(t, `{"roles":{"maestro":[{"provider":"codex","model":"first","effort":"high","context_tokens":42,"service_tier":"priority"},{"provider":"xai","model":"next","effort":"low"}],"babysitter":{"effort":"low"}}}`)
	r := cfg.Roles.Babysitter
	if r.Model != "first" || r.Effort != "low" || r.ContextTokens != 42 || r.ServiceTier != "priority" || len(r.Fallback) != 0 {
		t.Fatal(r)
	}
	_, cfg, _ = rolesFile(t, `{"roles":{"maestro":{"context_tokens":42,"service_tier":"priority"},"babysitter":[{"provider":"xai","model":"one","effort":"high"},{"provider":"codex","model":"two","effort":"low"}]}}`)
	r = cfg.Roles.Babysitter
	if r.ContextTokens != 0 || r.ServiceTier != "" || len(r.Fallback) != 1 || r.Fallback[0].Model != "two" {
		t.Fatal(r)
	}
	path, _, _ := rolesFile(t, `{}`)
	for _, raw := range []string{`[]`, `[{"provider":"xai"}]`, `{"provider":"other"}`, `{"provider":"","model":"","context_tokens":-1}`, `{"provider":"","model":"","effort":"","service_tier":"","context_tokens":0}`, `{"context_tokens":-1}`, `{"provider":"xai","service_tier":"priority"}`, `null`, `{"unknown":1}`} {
		if err := os.WriteFile(path, []byte(`{"roles":{"babysitter":`+raw+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestSaveBabysitterInvalidValues(t *testing.T) {
	path, cfg, _ := rolesFile(t, `{}`)
	cfg.Roles.Babysitter = Role{ContextTokens: -1}
	if err := Save(path, cfg); err == nil {
		t.Fatal("accepted invalid optional role")
	}
	got, err := Load(path)
	if err != nil || !rolesEqual(got.Roles.Babysitter, Role{}) {
		t.Fatal(got, err)
	}
}

func TestSaveRolesBabysitterKey(t *testing.T) {
	path, cfg, rev := rolesFile(t, `{}`)
	data, err := json.Marshal(Default("project", "roles"))
	if err != nil || strings.Contains(string(data), "babysitter") {
		t.Fatal(string(data), err)
	}
	cfg.Roles.Babysitter = cfg.Roles.Maestro
	rev, err = SaveRoles(path, cfg.Roles, rev)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if !strings.Contains(string(data), `"babysitter"`) {
		t.Fatal(string(data))
	}
	got, err := Load(path)
	if err != nil || !rolesEqual(got.Roles.Babysitter, cfg.Roles.Maestro) {
		t.Fatal(got, err)
	}
	cfg.Roles.Babysitter = Role{}
	if _, err = SaveRoles(path, cfg.Roles, rev); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), `"babysitter"`) {
		t.Fatal(string(data))
	}
}
