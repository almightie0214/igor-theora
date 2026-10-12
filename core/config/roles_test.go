package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func rolesFile(t *testing.T, text string) (string, Config, string) {
	path := filepath.Join(t.TempDir(), "theora.json")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, cfg, rolesRevision([]byte(text))
}

func TestSaveRolesKeepsOtherKeys(t *testing.T) {
	text := `{"project": { "branch" : "main" }, "limits": {"max_attempts" : 7}, "tools": { "run_allow": [["go"]] }, "roles": {"implementer":{"model":"custom"}}}`
	path, cfg, revision := rolesFile(t, text)
	for _, different := range []bool{false, true} {
		if different {
			cfg.Roles.Maestro.Model = "other"
		}
		next, err := SaveRoles(path, cfg.Roles, revision)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var before, after map[string]json.RawMessage
		_ = json.Unmarshal([]byte(text), &before)
		_ = json.Unmarshal(data, &after)
		for _, key := range []string{"project", "limits", "tools"} {
			if !bytes.Equal(before[key], after[key]) {
				t.Fatalf("%s changed: %s", key, after[key])
			}
		}
		var roles map[string]json.RawMessage
		_ = json.Unmarshal(after["roles"], &roles)
		if (roles["maestro"] != nil) != different {
			t.Fatalf("maestro key: %s", after["roles"])
		}
		if bytes.Contains(data, []byte("tick_interval")) || next != rolesRevision(data) {
			t.Fatalf("data/revision: %s %s", data, next)
		}
		revision = next
	}
}

func TestSaveRolesRevisionConflict(t *testing.T) {
	path, cfg, revision := rolesFile(t, `{}`)
	cfg.Roles.Reviewer.Model = "new"
	if _, err := SaveRoles(path, cfg.Roles, revision); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if _, err := SaveRoles(path, cfg.Roles, revision); !errors.Is(err, ErrConfigChanged) {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("stale save changed file")
	}
}

func TestSaveRolesInvalidLeavesFile(t *testing.T) {
	path, cfg, revision := rolesFile(t, `{}`)
	cfg.Roles.Reviewer.Provider = "claude"
	cfg.Roles.Reviewer.ServiceTier = "priority"
	if _, err := SaveRoles(path, cfg.Roles, revision); err == nil {
		t.Fatal("invalid role accepted")
	}
	data, _ := os.ReadFile(path)
	if string(data) != `{}` {
		t.Fatalf("changed: %s", data)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
}

func TestSaveRolesWritesDefaultForFastOff(t *testing.T) {
	for _, test := range []struct{ provider, tier string }{
		{"codex", ""}, {"claude", ""}, {"xai", ""},
		{"codex", "default"}, {"claude", "default"}, {"xai", "default"},
	} {
		t.Run(test.provider+"/"+test.tier, func(t *testing.T) {
			path, cfg, revision := rolesFile(t, `{}`)
			cfg.Roles.Implementer.ServiceTier = "priority"
			cfg.Roles.Implementer.ContextTokens = 400000
			cfg.Roles.Maestro.Provider = test.provider
			cfg.Roles.Maestro.ServiceTier = test.tier
			next, err := SaveRoles(path, cfg.Roles, revision)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			want := cfg.Roles
			want.Maestro.ServiceTier = "default"
			// Briefer inherits Maestro's serialized fast-off value.
			want.Briefer.ServiceTier = "default"
			want.Designer.ServiceTier = "default"
			if err != nil || !reflect.DeepEqual(got.Roles, want) {
				t.Fatalf("round trip: %+v want %+v: %v", got.Roles, want, err)
			}
			data, _ := os.ReadFile(path)
			var fields map[string]json.RawMessage
			_ = json.Unmarshal(data, &fields)
			var roles map[string]json.RawMessage
			_ = json.Unmarshal(fields["roles"], &roles)
			var maestro map[string]json.RawMessage
			_ = json.Unmarshal(roles["maestro"], &maestro)
			if string(maestro["service_tier"]) != `"default"` || string(maestro["context_tokens"]) != "0" || bytes.Contains(data, []byte(`"service_tier":""`)) {
				t.Fatalf("missing explicit values: %s", roles["maestro"])
			}
			cfg.Roles.Implementer.ServiceTier = ""
			cfg.Roles.Implementer.ContextTokens = 0
			if _, err := SaveRoles(path, cfg.Roles, next); err != nil {
				t.Fatal(err)
			}
			data, _ = os.ReadFile(path)
			if bytes.Contains(data, []byte("service_tier")) || bytes.Contains(data, []byte("context_tokens")) {
				t.Fatalf("unnecessary zeros: %s", data)
			}
		})
	}
}

func TestSaveRolesConcurrentRevision(t *testing.T) {
	path, cfg, revision := rolesFile(t, `{}`)
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, model := range []string{"one", "two"} {
		roles := cfg.Roles
		roles.Reviewer.Model = model
		go func() { <-start; _, err := SaveRoles(path, roles, revision); done <- err }()
	}
	close(start)
	success, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-done
		if err == nil {
			success++
		} else if errors.Is(err, ErrConfigChanged) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatal(success, conflicts)
	}
}

func TestLoadMaestroExplicitZeroAndAbsent(t *testing.T) {
	for _, extra := range []string{``, `,"maestro":{"service_tier":"","context_tokens":0}`} {
		text := `{"roles":{"implementer":{"service_tier":"priority","context_tokens":400000}` + extra + `}}`
		_, cfg, _ := rolesFile(t, text)
		want := cfg.Roles.Implementer
		if extra != "" {
			want.ServiceTier = ""
			want.ContextTokens = 0
		}
		if !reflect.DeepEqual(cfg.Roles.Maestro, want) {
			t.Fatalf("maestro: %+v want %+v", cfg.Roles.Maestro, want)
		}
	}
}
