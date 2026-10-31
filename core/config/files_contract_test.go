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
	for _, text := range []string{`{"models":{"shown":["foo:x"]}}`, `{"models":{"shown":["codex:"]}}`, `{"models":{"shown":["claude: "]}}`, `{"models":{"shown":["grok"]}}`, `{"models":{"shown":null}}`} {
		path, _, revision := rolesFile(t, `{}`)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(path, assistantData(t, path)); err == nil {
			t.Fatal("invalid models loaded", text, revision)
		}
	}
	checkShownModelsSave(t)
}

func checkShownModelsSave(t *testing.T) {
	text := `{"roles": {"implementer": [{"provider":"xai","model":"grok-4.7","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}]}, "tools": {"run_idle_timeout": "45m"}, "limits": { "no_progress_window" : 7 }, "models":{"shown":[]}}`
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
	cfg, err := Parse(path, assistantData(t, path))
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
	cfg, err = Parse(path, assistantData(t, path))
	if err != nil || cfg.Models.Shown == nil || len(cfg.Models.Shown) != 0 {
		t.Fatal(cfg.Models, err)
	}
}

func checkProjectPathLocation(t *testing.T) {
	root := t.TempDir()
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	data, err := json.Marshal(map[string]any{"project": map[string]string{"path": elsewhere}})
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "first")
	path := writeProjectConfig(t, folder, data)
	if cfg := loadProjectConfig(t, path, folder); !reflect.DeepEqual(cfg.Unknown, []string{"project.path"}) {
		t.Fatalf("unknown keys = %v; want the dropped key", cfg.Unknown)
	}
	if err := Save(path, loadProjectConfig(t, path, folder)); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := projectFields(t, saved)["path"]; ok {
		t.Fatalf("writer saved project.path: %s", saved)
	}
	loadProjectConfig(t, path, folder)
	moved := filepath.Join(root, "moved")
	loadProjectConfig(t, writeProjectConfig(t, moved, data), moved)
}

func writeProjectConfig(t *testing.T, dir string, data []byte) string {
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadProjectConfig(t *testing.T, path, folder string) Config {
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if cfg.Project.Path != folder {
		t.Fatalf("%s: project = %q; want %q", path, cfg.Project.Path, folder)
	}
	return cfg
}

func projectFields(t *testing.T, data []byte) map[string]json.RawMessage {
	var project map[string]json.RawMessage
	if err := json.Unmarshal(rawFields(t, data)["project"], &project); err != nil {
		t.Fatal(err)
	}
	return project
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
		parsed, parseErr := ParseWith(path, []byte(data), nil)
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
	original := []byte(`{"roles": {"retro": {"provider":"codex","model":"custom","effort":"high"}}, "limits": {"no_progress_window":7}, "tools": {"run_idle_timeout":"45m"}}`)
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
		cfg, err := Parse(path, assistantData(t, path))
		if err != nil || cfg.Retro.Every != every || cfg.Retro.At != "18:35" || cfg.Limits.NoProgressWindow != 7 || cfg.Roles.Retro.Provider == "" {
			t.Fatal(cfg, err)
		}
		revision = next
	}
}

const listJSON = `[{"provider":"xai","model":"grok-4.7","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"low","service_tier":"default"},{"provider":"claude","model":"claude-opus-next","effort":"high"}]`

func checkAmbiguousTopLevelKeys(t *testing.T) {
	for _, tc := range []struct{ name, text, key string }{
		{"duplicate limits", `{"limits":{"no_progress_window":7},"limits":{"max_fix_rounds":5}}`, "limits"},
		{"nonstandard roles", `{"ROLES":{"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}}}`, "ROLES"},
		{"folded unknown duplicates", `{"extra":1,"EXTRA":2}`, "EXTRA"},
		{"nonstandard folded roles", `{"roleſ":{}}`, "roleſ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, writer := range []struct {
				name string
				save func(string, Config, string) error
			}{
				{"retro", func(path string, _ Config, revision string) error {
					_, err := SaveRetro(path, Retro{Every: "off", At: "18:35"}, revision)
					return err
				}},
				{"models", func(path string, _ Config, revision string) error {
					_, err := SaveShownModels(path, Models{Shown: []string{"codex:new"}}, revision)
					return err
				}},
				{"limits", func(path string, _ Config, _ string) error { return SaveLimits(path, 4, 80, "30m", "20m", nil, nil) }},
				{"cache", func(path string, _ Config, _ string) error {
					return SaveChatMinutes(path, 12, nil)
				}},
				{"assistant", func(path string, _ Config, _ string) error {
					return SaveAssistantSettings(path, "", "sandbox", nil, 0.8, nil, nil)
				}},
				{"role", func(path string, cfg Config, _ string) error {
					_, err := SaveRole(path, "reviewer", cfg.Roles.Reviewer.Entries(), []Role{{Provider: "codex", Model: "new", Effort: "high"}}, nil)
					return err
				}},
			} {
				t.Run(writer.name, func(t *testing.T) {
					path, cfg, revision := rolesFile(t, tc.text)
					if err := writer.save(path, cfg, revision); err == nil || !strings.Contains(err.Error(), tc.key) {
						t.Fatalf("save error = %v; want key %q", err, tc.key)
					}
					if data, err := os.ReadFile(path); err != nil || string(data) != tc.text {
						t.Fatalf("rejected save changed file: %s %v", data, err)
					}
				})
			}
		})
	}
}

func rolesFile(t *testing.T, text string) (string, Config, string) {
	path := filepath.Join(t.TempDir(), "theora.json")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return path, cfg, rolesRevision([]byte(text))
}

func checkSaveRoleKeepsOtherKeys(t *testing.T) {
	text := `{"project": { "branch" : "main" }, "limits": {"no_progress_window" : 7}, "tools": { "run_idle_timeout": "45m" }, "roles": {"implementer":{"provider":"codex","model":"custom","effort":"high"}, "reviewer": { "provider":"codex", "model":"gpt-6.1-sol", "effort" : "low" }, "curator": {"provider":"codex","model":"custom","effort":"high"}, "retro": {"provider":"codex","model":"custom","effort":"high"}}}`
	path, cfg, _ := rolesFile(t, text)
	for _, name := range []string{"implementer", "maestro", "retro"} {
		before := cfg.Roles.Implementer.Entries()
		next := append([]Role{}, before...)
		next[0].Effort = "max"
		if name == "retro" {
			before = cfg.Roles.Retro.Entries()
			next = []Role{}
		}
		prior := rolesRevision(assistantData(t, path))
		previous := "untouched"
		revision, err := SaveRole(path, name, before, next, &previous)
		if err != nil || previous != prior {
			t.Fatal(name, err)
		}
		data, _ := os.ReadFile(path)
		var old, after map[string]json.RawMessage
		_ = json.Unmarshal([]byte(text), &old)
		_ = json.Unmarshal(data, &after)
		for _, key := range []string{"project", "limits", "tools"} {
			if !bytes.Equal(old[key], after[key]) {
				t.Fatal("other key changed", key)
			}
		}
		_ = json.Unmarshal(old["roles"], &old)
		_ = json.Unmarshal(after["roles"], &after)
		if !bytes.Equal(old["reviewer"], after["reviewer"]) || !bytes.Equal(old["curator"], after["curator"]) || after["maestro"] != nil || after["designer"] != nil || (name == "retro" && after["retro"] != nil) || bytes.Contains(data, []byte("tick_interval")) || revision != rolesRevision(data) {
			t.Fatalf("other role or revision changed: %s", data)
		}
		cfg.Roles.Implementer.Effort = "max"
	}
}

func checkSaveRoleConflict(t *testing.T) {
	path, cfg, revision := rolesFile(t, `{}`)
	before := cfg.Roles.Reviewer.Entries()
	next := []Role{{Provider: "codex", Model: "new", Effort: "high"}}
	if _, err := SaveShownModels(path, Models{Shown: []string{"codex:other"}}, revision); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"implementer", "reviewer"} {
		if _, err := SaveRole(path, name, before, next, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := SaveRole(path, "maestro", cfg.Roles.Maestro.Entries(), next, nil); !errors.Is(err, ErrConfigChanged) {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(path)
	previous := "untouched"
	if _, err := SaveRole(path, "reviewer", before, next, &previous); !errors.Is(err, ErrConfigChanged) || previous != "untouched" {
		t.Fatal("rejected role save changed previous revision", err, previous)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(original, after) {
		t.Fatal("stale save changed file")
	}
}

func checkSaveRoleInvalidLeavesFile(t *testing.T) {
	path, cfg, _ := rolesFile(t, `{}`)
	before := cfg.Roles.Reviewer.Entries()
	for _, list := range [][]Role{nil, {{}}, {before[0], before[0]}, {{Provider: "claude", Model: "opus", Effort: "high", ServiceTier: "priority"}}} {
		if _, err := SaveRole(path, "reviewer", before, list, nil); err == nil {
			t.Fatal("invalid role accepted", list)
		}
		data, _ := os.ReadFile(path)
		if string(data) != `{}` {
			t.Fatalf("changed: %s", data)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
}

func checkSaveRoleValidatesPublishedVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "theora.json")
	original := `{"project":{"branch":"main","settings":` + quoteJSON(t, dir) + `},"roles":{"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil || cfg.Project.Branch != "main" {
		t.Fatal(cfg, err)
	}
	before := cfg.Roles.Reviewer.Entries()
	invalid := []Role{{Provider: "claude", Model: "claude-opus-5-5", Effort: "high", ServiceTier: "priority"}}
	if _, err := SaveRole(path, "reviewer", before, invalid, nil); err == nil {
		t.Fatal("invalid role was published")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("failed save changed the file: %s %v", data, err)
	}
	if _, err := Parse(path, assistantData(t, path)); err != nil {
		t.Fatalf("the file no longer loads: %v", err)
	}
	valid := []Role{{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}}
	if _, err := SaveRole(path, "reviewer", before, valid, nil); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Parse(path, assistantData(t, path)); err != nil || cfg.Roles.Reviewer.Model != "claude-opus-5-5" {
		t.Fatal(cfg, err)
	}
}

func quoteJSON(t *testing.T, value string) string {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func checkSaveRoleConcurrent(t *testing.T) {
	path, cfg, _ := rolesFile(t, `{}`)
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, model := range []string{"one", "two"} {
		go func() {
			<-start
			_, err := SaveRole(path, "reviewer", cfg.Roles.Reviewer.Entries(), []Role{{Provider: "codex", Model: model, Effort: "high"}}, nil)
			done <- err
		}()
	}
	close(start)
	a, b := <-done, <-done
	if !((a == nil && errors.Is(b, ErrConfigChanged)) || (b == nil && errors.Is(a, ErrConfigChanged))) {
		t.Fatal(a, b)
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
