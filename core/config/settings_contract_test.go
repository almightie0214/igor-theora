package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// checkConfigSharedSettings covers the project.settings merge: the shared file
// supplies every key outside project, the own file supplies only project, and
// its other keys are dropped like unknown keys because they are never read.
func checkConfigSharedSettings(t *testing.T) {
	root := t.TempDir()
	shared := t.TempDir()
	own := filepath.Join(root, ".theora", "config", "theora.json")
	writeSettingsFile(t, filepath.Join(shared, "theora.json"), `{
 "project":{"branch":"other","role_contracts":"/elsewhere/roles"},
 "roles":{"reviewer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"}},
 "limits":{"max_attempts":7},
 "retro":{"every":"off"},
 "unknown_shared":1
}`)
	writeSettingsJSON(t, own, map[string]any{
		"project": map[string]string{"branch": "main", "settings": shared},
		"roles":   map[string]any{"reviewer": map[string]string{"provider": "codex", "model": "ignored", "effort": "low"}},
		"limits":  map[string]int{"max_attempts": 99},
	})
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Roles.Reviewer = Role{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}
	want.Project.Branch = "main"
	want.Project.Settings = shared
	want.Limits.MaxAttempts = 7
	want.Retro.Every = "off"
	want.Unknown = []string{"limits", "roles", "unknown_shared"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	if dir := SettingsDir(own); dir != shared {
		t.Fatalf("SettingsDir = %q; want %q", dir, shared)
	}
	// The same version read as bytes is the same configuration, which is how a
	// reload verifies exactly the two files it hashed.
	same, err := ParseWith(own, readSettingsFile(t, own), readSettingsFile(t, filepath.Join(shared, "theora.json")))
	if err != nil || !reflect.DeepEqual(same, cfg) {
		t.Fatalf("ParseWith = %+v, %v; want %+v", same, err, cfg)
	}
}

// checkConfigSharedSettingsAbsent checks a file without the key keeps its own
// bytes as the only source, so a project that shares nothing behaves as before.
func checkConfigSharedSettingsAbsent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	data := `{"project":{"branch":"topic"},"limits":{"max_attempts":5},"roles":{"reviewer":{"model":"custom"}}}`
	writeSettingsFile(t, path, data)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, parseErr := Parse(path, []byte(data))
	if parseErr != nil || !reflect.DeepEqual(cfg, parsed) {
		t.Fatalf("Load = %+v, %v; Parse = %+v, %v", cfg, err, parsed, parseErr)
	}
	if dir := SettingsDir(path); dir != filepath.Dir(path) {
		t.Fatalf("SettingsDir = %q; want the own directory", dir)
	}
	if cfg.Project.Branch != "topic" || cfg.Limits.MaxAttempts != 5 || cfg.Roles.Reviewer.Model != "custom" {
		t.Fatal(cfg)
	}
}

// checkConfigSharedSettingsErrors checks both files are validated: a missing or
// broken shared file and a non-absolute key are configuration errors, and no
// unresolved spelling becomes a directory a writer would join.
func checkConfigSharedSettingsErrors(t *testing.T) {
	own := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	for _, tc := range []struct {
		name, settings string
		resolve        bool
	}{
		{"missing shared file", filepath.Join(t.TempDir(), "gone"), true},
		// A relative target is never joined: it is a configuration error at
		// load, so the writer keeps the file's own directory.
		{"relative settings", "config", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSettingsJSON(t, own, map[string]any{"project": map[string]string{"branch": "main", "settings": tc.settings}})
			if _, err := Load(own); err == nil {
				t.Fatal("accepted", tc.settings)
			}
			want := filepath.Dir(own)
			if tc.resolve {
				want = tc.settings
			}
			if dir := SettingsDir(own); dir != want {
				t.Fatalf("SettingsDir = %q; want %q", dir, want)
			}
		})
	}
	broken := t.TempDir()
	writeSettingsFile(t, filepath.Join(broken, "theora.json"), `{broken`)
	writeSettingsJSON(t, own, map[string]any{"project": map[string]string{"branch": "main", "settings": broken}})
	if _, err := Load(own); err == nil {
		t.Fatal("accepted a broken shared file")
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
