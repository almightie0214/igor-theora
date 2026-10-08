package config

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

const listJSON = `[{"provider":"xai","model":"grok-4.7","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"low","service_tier":"default"},{"provider":"claude","model":"claude-opus-next","effort":"high"}]`

func TestRolesListFormat(t *testing.T) {
	for _, raw := range []string{`{"provider":"xai","model":"grok-4.7","effort":"high"}`, listJSON} {
		_, cfg, _ := rolesFile(t, `{"roles":{"implementer":`+raw+`}}`)
		entries := cfg.Roles.Implementer.Entries()
		if entries[0].Provider != "xai" {
			t.Fatal(entries)
		}
		if raw == listJSON && (len(entries) != 3 || entries[1].Provider != "codex" || entries[2].Provider != "claude") {
			t.Fatal(entries)
		}
		if raw != listJSON && len(entries) != 1 {
			t.Fatal(entries)
		}
	}
	for _, raw := range []string{
		`[]`, `[{"model":"m","effort":"high"}]`, `[{"provider":"codex","model":"","effort":"high"}]`,
		`[{"provider":"codex","model":"m"}]`, `[{"provider":"codex","model":"m","effort":""}]`,
		`[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"m","effort":"low"}]`,
		`[{"provider":"xai","model":"m","effort":"high","service_tier":"priority"}]`,
		`[{"provider":"claude","model":"m","effort":"high","context_tokens":-1}]`,
		`[{"provider":"codex","model":"m","effort":"high","unknown":1}]`, `[null]`,
	} {
		path, _, _ := rolesFile(t, `{}`)
		if err := os.WriteFile(path, []byte(`{"roles":{"implementer":`+raw+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestRolesListInheritance(t *testing.T) {
	for _, name := range []string{"maestro", "briefer"} {
		for _, raw := range []string{"", `{"effort":"low"}`, `[{"provider":"claude","model":"own","effort":"low"}]`} {
			fields := `"implementer":` + listJSON
			if name == "briefer" {
				fields += `,"maestro":` + listJSON
			}
			if raw != "" {
				fields += `,"` + name + `":` + raw
			}
			_, cfg, _ := rolesFile(t, `{"roles":{`+fields+`}}`)
			role := cfg.Roles.Maestro
			if name == "briefer" {
				role = cfg.Roles.Briefer
			}
			checkRoleInherited(t, raw, role, cfg.Roles.Implementer)
		}
	}
	path, _, _ := rolesFile(t, `{}`)
	if err := os.WriteFile(path, []byte(`{"roles":{"implementer":`+listJSON+`,"maestro":[{"model":"own","effort":"low"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("array inherited missing provider")
	}
}

func checkRoleInherited(t *testing.T, raw string, role, parent Role) {
	switch raw {
	case "":
		if !reflect.DeepEqual(role.Entries(), parent.Entries()) {
			t.Fatal(role)
		}
	case `{"effort":"low"}`:
		if len(role.Entries()) != 1 || role.Provider != "xai" || role.Model != "grok-4.7" || role.Effort != "low" {
			t.Fatal(role)
		}
	default:
		if len(role.Entries()) != 1 || role.Provider != "claude" || role.Model != "own" {
			t.Fatal(role)
		}
	}
}

func TestSaveRolesWritesList(t *testing.T) {
	text := `{"roles":{"implementer":` + listJSON + `},"limits":{ "max_total_tokens" : 123456 },"tools":{ "run_allow" : [["go"]] }}`
	path, cfg, revision := rolesFile(t, text)
	next, err := SaveRoles(path, cfg.Roles, revision)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(data, &fields)
	if string(fields["limits"]) != `{ "max_total_tokens" : 123456 }` || string(fields["tools"]) != `{ "run_allow" : [["go"]] }` {
		t.Fatal(string(data))
	}
	var roles map[string]json.RawMessage
	_ = json.Unmarshal(fields["roles"], &roles)
	if roles["maestro"] != nil || roles["briefer"] != nil || roles["implementer"][0] != '[' || roles["reviewer"][0] != '{' {
		t.Fatal(string(data))
	}
	loaded, err := Load(path)
	if err != nil || !reflect.DeepEqual(loaded.Roles, cfg.Roles) {
		t.Fatal(loaded.Roles, err)
	}
	cfg.Roles.Maestro = Role{Provider: "codex", Model: "own", Effort: "low"}
	cfg.Roles.Briefer = cfg.Roles.Maestro
	if _, err := SaveRoles(path, cfg.Roles, next); err != nil {
		t.Fatal(err)
	}
	loaded, err = Load(path)
	if err != nil || len(loaded.Roles.Maestro.Entries()) != 1 || loaded.Roles.Maestro.Model != "own" {
		t.Fatal(loaded, err)
	}
}
