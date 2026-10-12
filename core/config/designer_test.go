package config

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestDesignerRoleInheritsMaestro(t *testing.T) {
	parent := `[{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority","context_tokens":123},{"provider":"xai","model":"grok-4.7","effort":"low","context_tokens":456}]`
	for _, tc := range []struct {
		name, extra string
		length      int
	}{
		{"absent", "", 2},
		{"object", `,"designer":{"model":"draft-model"}`, 1},
		{"array", `,"designer":[{"provider":"claude","model":"claude-opus-4-6","effort":"low"},{"provider":"xai","model":"grok-4.7","effort":"high"}]`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg, _ := rolesFile(t, `{"roles":{"maestro":`+parent+tc.extra+`}}`)
			entries := cfg.Roles.Designer.Entries()
			if len(entries) != tc.length {
				t.Fatal(entries)
			}
			switch tc.name {
			case "absent":
				if !reflect.DeepEqual(cfg.Roles.Designer, cfg.Roles.Maestro) {
					t.Fatal(cfg.Roles)
				}
				cfg.Roles.Designer.Fallback[0].Model = "changed"
				if cfg.Roles.Maestro.Fallback[0].Model == "changed" {
					t.Fatal("shared inherited list")
				}
			case "object":
				want := cfg.Roles.Maestro.Entries()[0]
				want.Model = "draft-model"
				if !reflect.DeepEqual(entries[0], want) {
					t.Fatal(entries, want)
				}
			case "array":
				if entries[0].Provider != "claude" || entries[1].Provider != "xai" || entries[0].ContextTokens != 0 || entries[0].ServiceTier != "" {
					t.Fatal(entries)
				}
			}
		})
	}
	for _, raw := range []string{`[]`, `[{"model":"missing-provider"}]`, `{"provider":"invalid"}`, `{"context_tokens":-1}`, `{"unknown":1}`, `{"provider":"claude","service_tier":"priority"}`} {
		path, _, _ := rolesFile(t, `{}`)
		if err := os.WriteFile(path, []byte(`{"roles":{"designer":`+raw+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted designer %s", raw)
		}
	}
}

func TestSaveRolesDesignerKey(t *testing.T) {
	for _, tc := range []struct {
		name, extra  string
		changed, key bool
	}{
		{"inherited", "", false, false},
		{"changed", "", true, true},
		{"explicit", `,"designer":{}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, cfg, revision := rolesFile(t, `{"roles":{"maestro":[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},{"provider":"xai","model":"grok-4.7","effort":"high"}]`+tc.extra+`}}`)
			if tc.changed {
				cfg.Roles.Designer.Fallback[0].Model = "draft-model"
			}
			if _, err := SaveRoles(path, cfg.Roles, revision); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var raw struct{ Roles map[string]json.RawMessage }
			if err := json.Unmarshal(data, &raw); err != nil {
				t.Fatal(err)
			}
			if (raw.Roles["designer"] != nil) != tc.key {
				t.Fatal(string(data))
			}
			got, err := Load(path)
			if err != nil || !reflect.DeepEqual(got.Roles.Designer, cfg.Roles.Designer) {
				t.Fatal(got.Roles, err)
			}
		})
	}
	path, cfg, revision := rolesFile(t, `{}`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Designer.ContextTokens = -1
	if _, err := SaveRoles(path, cfg.Roles, revision); err == nil || !strings.Contains(err.Error(), "roles.designer") {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("invalid save changed config", err)
	}
}
