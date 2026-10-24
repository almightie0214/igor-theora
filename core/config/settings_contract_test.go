package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func configHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return filepath.Join(home, ".theora", "config", "theora.json")
}

func checkConfigSharedSettingsKeyCase(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	own := filepath.Join(root, ".theora", "config", "theora.json")
	writeSettingsFile(t, shared, `{
 "PROJECT":{"branch":"other","role_contracts":"/elsewhere/roles"},
 "limits":{"max_attempts":7}
}`)
	writeSettingsJSON(t, own, map[string]any{
		"PROJECT": map[string]string{"branch": "topic", "settings": "ignored"},
	})
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	want.Limits.MaxAttempts = 7
	want.Unknown = []string{"PROJECT.settings"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	if dir, err := SettingsDir(); err != nil || dir != filepath.Dir(shared) {
		t.Fatalf("SettingsDir = %q, %v; want %q", dir, err, filepath.Dir(shared))
	}
}

func checkConfigSharedSettingsDuplicates(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	own := filepath.Join(root, ".theora", "config", "theora.json")
	writeSettingsFile(t, shared, `{
 "limits":{"max_fix_rounds":5,"typo":1},
 "limits":{"max_attempts":7}
}`)
	writeSettingsFile(t, own, `{
 "project":{"branch":"topic"},
 "project":{"harness_contract":""}
}`)
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	want.Project.HarnessContract = ""
	want.Limits.MaxFixRounds = 5
	want.Limits.MaxAttempts = 7
	want.Unknown = []string{"limits.typo"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
}

func checkConfigSharedSettings(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	own := filepath.Join(root, ".theora", "config", "theora.json")
	writeSettingsFile(t, shared, `{
 "project":{"branch":"other","role_contracts":"/elsewhere/roles"},
 "roles":{"reviewer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"}},
 "limits":{"max_attempts":7},
 "retro":{"every":"off"},
 "unknown_shared":1
}`)
	writeSettingsJSON(t, own, map[string]any{
		"project": map[string]string{"branch": "main", "settings": "ignored"},
		"roles":   map[string]any{"reviewer": map[string]string{"provider": "codex", "model": "ignored", "effort": "low"}},
		"limits":  map[string]int{"max_attempts": 99},
	})
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Roles.Reviewer = Role{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}
	want.Limits.MaxAttempts = 7
	want.Retro.Every = "off"
	want.Unknown = []string{"limits", "project.settings", "roles", "unknown_shared"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	same, err := ParseWith(own, readSettingsFile(t, own), readSettingsFile(t, shared))
	if err != nil || !reflect.DeepEqual(same, cfg) {
		t.Fatalf("ParseWith = %+v, %v; want %+v", same, err, cfg)
	}
}

func checkConfigSharedSettingsAbsent(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	path := filepath.Join(root, ".theora", "config", "theora.json")
	data := `{"project":{"branch":"topic","settings":null},"limits":{"max_attempts":5},"roles":{"reviewer":{"model":"custom"}}}`
	writeSettingsFile(t, path, data)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	want.Unknown = []string{"limits", "project.settings", "roles"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	own, home, err := Sources(path)
	if err != nil || string(own) != data || string(home) != "{}" {
		t.Fatalf("Sources = %s, %s, %v", own, home, err)
	}
	parsed, err := ParseWith(path, own, nil)
	if err != nil || !reflect.DeepEqual(parsed, cfg) {
		t.Fatalf("ParseWith absent home = %+v, %v", parsed, err)
	}
	if _, err := os.Stat(shared); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load created home file: %v", err)
	}
}

func checkConfigSharedSettingsErrors(t *testing.T) {
	own := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	for _, tc := range []struct{ name, content string }{
		{"broken home file", `{broken`},
		{"empty home file", ""},
		{"whitespace home file", "\n\t\n"},
		{"null home file", "null"},
		{"array home file", "[]"},
		{"scalar home file", "7"},
		{"trailing home value", `{} {}`},
		{"invalid known home value", `{"limits":{"max_attempts":null}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := configHome(t)
			writeSettingsFile(t, shared, tc.content)
			writeSettingsJSON(t, own, map[string]any{
				"project": map[string]string{"branch": "main"},
				"limits":  map[string]int{"max_attempts": 99},
			})
			cfg, err := Load(own)
			if err == nil {
				t.Fatalf("accepted a %s: %+v", tc.name, cfg)
			}
		})
	}
}

func checkFirstConfigSave(t *testing.T) {
	for _, tc := range []struct {
		name  string
		save  func(string, Config) error
		check func(Config) bool
	}{
		{"role", func(path string, cfg Config) error {
			_, err := SaveRole(path, "reviewer", cfg.Roles.Reviewer.Entries(), []Role{{Provider: "codex", Model: "custom", Effort: "high"}})
			return err
		}, func(cfg Config) bool { return cfg.Roles.Reviewer.Model == "custom" }},
		{"limits", func(path string, _ Config) error { return SaveLimits(path, 4, 80) },
			func(cfg Config) bool { return cfg.Limits.MaxParallelTasks == 4 && cfg.Limits.CompactionPercent == 80 }},
		{"cache", func(path string, _ Config) error { return SaveKeepAlive(path, map[string]bool{"codex": true}) },
			func(cfg Config) bool { return cfg.Cache.Enabled("codex") }},
		{"models", func(path string, _ Config) error {
			_, err := SaveShownModels(path, Models{Shown: []string{"codex:custom"}}, rolesRevision([]byte("{}")))
			return err
		}, func(cfg Config) bool { return reflect.DeepEqual(cfg.Models.Shown, []string{"codex:custom"}) }},
		{"retro", func(path string, _ Config) error {
			_, err := SaveRetro(path, Retro{Every: "off", At: "12:34"}, rolesRevision([]byte("{}")))
			return err
		}, func(cfg Config) bool { return cfg.Retro.Every == "off" && cfg.Retro.At == "12:34" }},
		{"assistant", func(path string, _ Config) error {
			return SaveAssistantSettings(path, "", "sandbox", nil, 0.8, nil)
		}, func(cfg Config) bool { return cfg.Assistant != nil && cfg.Assistant.DetectThreshold == 0.8 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := configHome(t)
			cfg, err := Parse(path, []byte("{}"))
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.save(path, cfg); err != nil {
				t.Fatal(err)
			}
			got, err := Parse(path, readSettingsFile(t, path))
			if err != nil || !tc.check(got) {
				t.Fatalf("first save = %+v, %v", got, err)
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 1 || entries[0].Name() != "theora.json" {
				t.Fatalf("first save left files: %v, %v", entries, err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		save func(string) error
	}{
		{"models stale initial revision", func(path string) error {
			_, err := SaveShownModels(path, Models{}, "")
			return err
		}},
		{"retro stale initial revision", func(path string) error {
			_, err := SaveRetro(path, Retro{Every: "off", At: "12:34"}, "")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := configHome(t)
			if err := tc.save(path); !errors.Is(err, ErrConfigChanged) {
				t.Fatalf("stale initial revision: %v", err)
			}
			if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("rejected initial save created directory: %v", err)
			}
		})
	}
}

func writeSettingsFile(t *testing.T, path, data string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeSettingsJSON(t *testing.T, path string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeSettingsFile(t, path, string(data))
}

func readSettingsFile(t *testing.T, path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
