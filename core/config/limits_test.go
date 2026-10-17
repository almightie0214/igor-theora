package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLimitsKeepsOtherKeys(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	original := []byte(`{
 "roles": { "implementer": {"model":"custom", "context_tokens":450000} },
 "limits": { "max_parallel_tasks":2, "max_attempts": 7, "max_run_duration": "37s" },
 "tools": { "run_allow": [["go", "test"]] },
 "models": { "shown": ["codex:custom"] }
}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(path), "old.json")
	if err := os.Link(path, old); err != nil {
		t.Fatal(err)
	}
	if err := SaveLimits(path, 16); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	checkLimitsRaw(t, original, data)
	// A hard link still contains the complete old file: publication was rename, not truncation.
	prior, err := os.ReadFile(old)
	if err != nil || string(prior) != string(original) {
		t.Fatalf("non-atomic replacement: %s %v", prior, err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.Limits.MaxParallelTasks != 16 {
		t.Fatal(cfg, err)
	}
	if err := SaveLimits(path, 1); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || cfg.Limits.MaxParallelTasks != 1 {
		t.Fatal(cfg, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 2 {
		t.Fatal("temporary file left behind", entries, err)
	}
}

func checkLimitsRaw(t *testing.T, original, data []byte) {
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(original, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"roles", "tools", "models"} {
		if string(before[key]) != string(after[key]) {
			t.Fatalf("%s raw content changed: %s", key, after[key])
		}
	}
	var a, b map[string]json.RawMessage
	if err := json.Unmarshal(before["limits"], &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after["limits"], &b); err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) || len(a) != len(b) || string(b["max_parallel_tasks"]) != "16" {
		t.Fatal(after)
	}
	for _, key := range []string{"max_attempts", "max_run_duration"} {
		if string(a[key]) != string(b[key]) {
			t.Fatalf("limits.%s changed", key)
		}
	}
}

func TestSaveLimitsRejectsInvalidConfig(t *testing.T) {
	t.Parallel()
	for _, original := range []string{
		`{"limits":{"unknown":5}}`, `{"tools":{"run_timeout":"0s"}}`,
		`{"roles":null}`, `{"limits":null}`, `null`, `[]`, `{`, `{} {}`,
	} {
		t.Run(original, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			if err := SaveLimits(path, 4); err == nil {
				t.Fatal("accepted invalid config")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != original {
				t.Fatal("failed save changed original", string(data), err)
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 1 {
				t.Fatal("temporary file left behind", entries, err)
			}
		})
	}
}

func TestSaveLimitsRange(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{-1, 0, 17} {
		if err := SaveLimits(path, n); err == nil {
			t.Fatal("accepted", n)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{}` {
		t.Fatal(string(data), err)
	}
	if err := SaveLimits(filepath.Join(t.TempDir(), "missing.json"), 2); err == nil {
		t.Fatal("accepted missing file")
	}
}
