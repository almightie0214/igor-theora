package config

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestCuratorRoleOptIn(t *testing.T) {
	t.Run("off by default", func(t *testing.T) {
		_, cfg, _ := rolesFile(t, `{}`)
		if !rolesEqual(cfg.Roles.Curator, Role{}) {
			t.Fatal(cfg.Roles)
		}
		data, err := json.Marshal(Default("project", "roles"))
		if err != nil || strings.Contains(string(data), "curator") {
			t.Fatal(string(data), err)
		}
	})
	t.Run("object inherits first maestro", func(t *testing.T) {
		_, cfg, _ := rolesFile(t, `{"roles":{"maestro":[{"provider":"codex","model":"first","effort":"high","context_tokens":42,"service_tier":"priority"},{"provider":"xai","model":"next","effort":"low"}],"curator":{"effort":"low"}}}`)
		want := Role{Provider: "codex", Model: "first", Effort: "low", ContextTokens: 42, ServiceTier: "priority"}
		if !reflect.DeepEqual(cfg.Roles.Curator, want) {
			t.Fatal(cfg.Roles.Curator)
		}
	})
	t.Run("array has no inheritance", func(t *testing.T) {
		_, cfg, _ := rolesFile(t, `{"roles":{"maestro":{"context_tokens":42,"service_tier":"priority"},"curator":[{"provider":"xai","model":"one","effort":"high"},{"provider":"codex","model":"two","effort":"low"}]}}`)
		r := cfg.Roles.Curator
		if r.Model != "one" || r.ContextTokens != 0 || r.ServiceTier != "" || len(r.Fallback) != 1 || r.Fallback[0].Model != "two" {
			t.Fatal(r)
		}
	})
	t.Run("invalid inputs", func(t *testing.T) {
		path, _, _ := rolesFile(t, `{}`)
		for _, raw := range []string{`[]`, `{"provider":"other"}`, `{"context_tokens":-1}`, `null`} {
			if err := os.WriteFile(path, []byte(`{"roles":{"curator":`+raw+`}}`), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatalf("accepted %s", raw)
			}
		}
	})
	t.Run("save explicit enable and disable", func(t *testing.T) {
		path, cfg, rev := rolesFile(t, `{}`)
		roles := cfg.Roles
		roles.Curator = roles.Maestro
		rev, err := SaveRoles(path, roles, rev)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		if !strings.Contains(string(data), `"curator"`) {
			t.Fatal(string(data))
		}
		got, err := Load(path)
		if err != nil || !rolesEqual(got.Roles.Curator, roles.Maestro) {
			t.Fatal(got.Roles.Curator, err)
		}
		roles.Curator = Role{}
		if _, err = SaveRoles(path, roles, rev); err != nil {
			t.Fatal(err)
		}
		data, _ = os.ReadFile(path)
		if strings.Contains(string(data), `"curator"`) {
			t.Fatal(string(data))
		}
		if got, err = Load(path); err != nil || !rolesEqual(got.Roles.Curator, Role{}) {
			t.Fatal(got.Roles.Curator, err)
		}
	})
}
