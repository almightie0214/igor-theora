package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func checkLoadMCP(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mcp.json")
	servers, errs, err := LoadMCP(path)
	if err != nil || len(servers) != 0 || len(errs) != 0 {
		t.Fatal(servers, errs, err)
	}
	data := `{"servers":{
 "cmd":{"command":["uvx","mcp-server-fetch"],"env":{"KEY":"env-secret"},"tools":["fetch"]},
 "remote":{"url":"https://example.com/mcp","token":"token-secret"},
 "Bad":{"command":["uvx"],"token":"token-secret"},
 "both":{"command":["uvx"],"url":"https://example.com","env":{"KEY":"env-secret"}},
 "http":{"url":"http://example.com/token-secret"},
 "empty":{"command":[]},
 "blank":{"command":[""]},
 "shape":{"command":42,"token":"token-secret"},
 "null":null}}
 `
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	servers, errs, err = LoadMCP(path)
	if err != nil || len(servers) != 2 || len(errs) != 7 {
		t.Fatal(servers, errs, err)
	}
	if servers["cmd"].Env["KEY"] != "env-secret" || servers["remote"].Token != "token-secret" || servers["cmd"].Tools[0] != "fetch" {
		t.Fatal(servers)
	}
	for _, name := range []string{"Bad", "both", "http", "empty", "blank", "shape", "null"} {
		if errs[name] == "" || strings.Contains(errs[name], "token-secret") || strings.Contains(errs[name], "env-secret") {
			t.Fatal(name, errs[name])
		}
	}
}

func checkShownModelsConfig(t *testing.T) {
	for _, text := range []string{`{}`, `{"models":{}}`, `{"models":{"shown":[]}}`} {
		_, cfg, _ := rolesFile(t, text)
		if cfg.Models.Shown == nil || len(cfg.Models.Shown) != 0 {
			t.Fatal(cfg.Models)
		}
	}
	cfg := Default(t.TempDir(), t.TempDir())
	data, err := json.Marshal(cfg)
	if err != nil || !bytes.Contains(data, []byte(`"models":{"shown":[]}`)) || bytes.Contains(data, []byte(`"designer"`)) {
		t.Fatal(string(data), err)
	}
	for _, text := range []string{`{"models":{"shown":["foo:x"]}}`, `{"models":{"shown":["codex:"]}}`, `{"models":{"shown":["claude: "]}}`, `{"models":{"shown":["grok"]}}`, `{"models":{"other":[]}}`} {
		path, _, revision := rolesFile(t, `{}`)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal("invalid models loaded", text, revision)
		}
	}
	checkShownModelsSave(t)
}

func checkShownModelsSave(t *testing.T) {
	text := `{"roles": {"implementer": [{"provider":"xai","model":"grok-4.7","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}]}, "tools": {"run_allow": [["go"],["git","status"]]}, "limits": { "max_attempts" : 7 }, "models":{"shown":[]}}`
	path, _, revision := rolesFile(t, text)
	shown := []string{"xai:grok-4.7", "claude:claude-opus-5-5", "codex:gpt-6-astra"}
	next, err := SaveShownModels(path, Models{Shown: shown}, revision)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var before, after map[string]json.RawMessage
	_ = json.Unmarshal([]byte(text), &before)
	_ = json.Unmarshal(data, &after)
	for _, key := range []string{"roles", "tools", "limits"} {
		if !bytes.Equal(before[key], after[key]) {
			t.Fatal("changed key or array order", key, string(data))
		}
	}
	cfg, err := Load(path)
	if err != nil || !reflect.DeepEqual(cfg.Models.Shown, shown) || next != rolesRevision(data) {
		t.Fatal(cfg.Models, next, err)
	}
	if _, err := SaveShownModels(path, Models{}, revision); !errors.Is(err, ErrConfigChanged) {
		t.Fatal(err)
	}
	if _, err := SaveShownModels(path, Models{Shown: []string{"foo:x"}}, next); err == nil || !strings.Contains(err.Error(), "models.shown[0]") {
		t.Fatal(err)
	}
	unchanged, _ := os.ReadFile(path)
	if !bytes.Equal(data, unchanged) {
		t.Fatal("failed write changed file")
	}
	if _, err := SaveShownModels(path, Models{}, next); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || cfg.Models.Shown == nil || len(cfg.Models.Shown) != 0 {
		t.Fatal(cfg.Models, err)
	}
}

func checkParseMatchesLoad(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{`{}`, `{"roles":{"implementer":{"model":"gpt-6-luna"}}}`, `{"limits":{"tick_interval":"0s"}}`, `{bad`, `{"project":null}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		loaded, loadErr := Load(path)
		parsed, parseErr := Parse(path, []byte(data))
		if !reflect.DeepEqual(loaded, parsed) || !reflect.DeepEqual(loadErr, parseErr) {
			t.Fatalf("%s: Load=%+v %v Parse=%+v %v", data, loaded, loadErr, parsed, parseErr)
		}
		if parseErr == nil && parsed.Project.Path != filepath.Dir(filepath.Dir(filepath.Dir(path))) {
			t.Fatal(parsed.Project.Path)
		}
	}
}

func checkSaveRetro(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	original := []byte(`{"roles": {"retro": {}}, "limits": {"max_attempts":7}, "tools": {"run_allow":[["go"]]}}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	revision := rolesRevision(original)
	var before map[string]json.RawMessage
	if err := json.Unmarshal(original, &before); err != nil {
		t.Fatal(err)
	}
	for _, every := range []string{"off", "12h", "1d", "3d", "7d"} {
		next, err := SaveRetro(path, Retro{Every: every, At: "18:35"}, revision)
		if err != nil {
			t.Fatal(every, err)
		}
		data, err := os.ReadFile(path)
		if err != nil || next != rolesRevision(data) {
			t.Fatal(next, err)
		}
		var after map[string]json.RawMessage
		if err := json.Unmarshal(data, &after); err != nil {
			t.Fatal(err)
		}
		for key, raw := range before {
			if !bytes.Equal(raw, after[key]) {
				t.Fatal("other key changed", key)
			}
		}
		cfg, err := Load(path)
		if err != nil || cfg.Retro.Every != every || cfg.Retro.At != "18:35" || cfg.Limits.MaxAttempts != 7 || cfg.Roles.Retro.Provider == "" {
			t.Fatal(cfg, err)
		}
		revision = next
	}
}

const listJSON = `[{"provider":"xai","model":"grok-4.7","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"low","service_tier":"default"},{"provider":"claude","model":"claude-opus-next","effort":"high"}]`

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

func checkSaveRolesKeepsOtherKeys(t *testing.T) {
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
		if (roles["maestro"] != nil) != different || roles["designer"] != nil {
			t.Fatalf("maestro key: %s", after["roles"])
		}
		if bytes.Contains(data, []byte("tick_interval")) || next != rolesRevision(data) {
			t.Fatalf("data/revision: %s %s", data, next)
		}
		revision = next
	}
}

func checkSaveRolesRevisionConflict(t *testing.T) {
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

func checkSaveRolesInvalidLeavesFile(t *testing.T) {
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

func checkSaveRolesConcurrentRevision(t *testing.T) {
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

func checkConfigSharedPathsDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	want := []string{"docs/"}
	cfg, err := Parse(path, []byte(`{}`))
	if err != nil || !reflect.DeepEqual(cfg.Limits.SharedPaths, want) {
		t.Fatal(cfg.Limits, err)
	}
	a, b := Default("", ""), Default("", "")
	a.Limits.SharedPaths[0] = "changed/"
	if !reflect.DeepEqual(b.Limits.SharedPaths, want) {
		t.Fatal("defaults share memory")
	}
	for _, paths := range [][]string{{}, {"core/", `cmd\theora\`}, strings.Fields(strings.Repeat("docs/ ", 50))} {
		data, err := json.Marshal(map[string]any{"limits": map[string]any{"shared_paths": paths}})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err = Parse(path, data)
		if err != nil || !reflect.DeepEqual(cfg.Limits.SharedPaths, paths) {
			t.Fatal(cfg.Limits, err)
		}
	}
}

func checkConfigSharedPathsRejectsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, paths := range []any{
		[]string{""}, []string{"/tmp"}, []string{`C:\tmp`}, []string{`C:tmp`},
		[]string{`\\server\share`}, []string{"a/../b"}, []string{`a\..\b`}, []string{"a\x00b"},
		strings.Fields(strings.Repeat("docs/ ", 51)), nil, "docs/", []int{1},
	} {
		data, err := json.Marshal(map[string]any{"limits": map[string]any{"shared_paths": paths}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(path, data); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}
