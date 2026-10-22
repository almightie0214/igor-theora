package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// checkConfigSharedSettingsKeyCase checks the merge reads keys with the same
// case-insensitive rule the rest of the loader uses: the own PROJECT block is
// kept and every spelling of it in the shared file is ignored (§11.1).
func checkConfigSharedSettingsKeyCase(t *testing.T) {
	root := t.TempDir()
	shared := t.TempDir()
	own := filepath.Join(root, ".theora", "config", "theora.json")
	// The shared file's PROJECT is not read; its own key spelling carries a
	// branch nobody asked for and must not reach the result.
	writeSettingsFile(t, filepath.Join(shared, "theora.json"), `{
 "PROJECT":{"branch":"other","role_contracts":"/elsewhere/roles"},
 "limits":{"max_attempts":7}
}`)
	writeSettingsJSON(t, own, map[string]any{
		"PROJECT": map[string]string{"branch": "topic", "settings": shared},
	})
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	want.Project.Settings = shared
	want.Limits.MaxAttempts = 7
	want.Unknown = nil
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	if dir := SettingsDir(own); dir != shared {
		t.Fatalf("SettingsDir = %q; want %q", dir, shared)
	}
}

// checkConfigSharedSettingsDuplicates checks the merge keeps the loader's own
// duplicate-object reading on both sides: each repeated limits object folds into
// the result instead of the last one replacing the others, and a repeated own
// project object does not lose the branch and settings the first one names
// (§11.1 duplicate objects).
func checkConfigSharedSettingsDuplicates(t *testing.T) {
	root := t.TempDir()
	shared := t.TempDir()
	own := filepath.Join(root, ".theora", "config", "theora.json")
	// Each repeated limits object contributes its own fields, as the loader reads
	// {"limits":{...},"limits":{...}} for one file.
	writeSettingsFile(t, filepath.Join(shared, "theora.json"), `{
 "limits":{"max_fix_rounds":5,"typo":1},
 "limits":{"max_attempts":7}
}`)
	// The own project is repeated too: the first names the shared directory and
	// the branch, the second only repeats another field.
	writeSettingsFile(t, own, `{
 "project":{"branch":"topic","settings":`+quoteJSON(t, shared)+`},
 "project":{"harness_contract":""}
}`)
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	want.Project.Settings = shared
	want.Project.HarnessContract = ""
	want.Limits.MaxFixRounds = 5
	want.Limits.MaxAttempts = 7
	want.Unknown = []string{"limits.typo"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
}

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

// checkConfigSharedSettingsErrors checks both files are validated: a missing,
// empty, null or broken shared file and a non-absolute key are configuration
// errors, and no unresolved spelling becomes a directory a writer would join.
// A named shared source is never read as absence, so an empty file cannot fall
// back to the own file's values or the defaults (§11.1).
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
	for _, tc := range []struct{ name, content string }{
		{"broken shared file", `{broken`},
		// A named but empty or null source is refused, not read as absent:
		// the own file's values must not silently become the defaults.
		{"empty shared file", ""},
		{"whitespace shared file", "\n\t\n"},
		{"null shared file", "null"},
		{"array shared file", "[]"},
		{"scalar shared file", "7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := t.TempDir()
			writeSettingsFile(t, filepath.Join(shared, "theora.json"), tc.content)
			writeSettingsJSON(t, own, map[string]any{
				"project": map[string]string{"branch": "main", "settings": shared},
				// The own file's other keys are dropped, so a fallback to them or
				// to the defaults would report a configuration nobody wrote.
				"limits": map[string]int{"max_attempts": 99},
			})
			cfg, err := Load(own)
			if err == nil {
				t.Fatalf("accepted a %s: %+v", tc.name, cfg)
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
