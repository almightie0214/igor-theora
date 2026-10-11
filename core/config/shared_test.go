package config

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfigSharedPathsDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	want := []string{"docs/", "theora.budget.json"}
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

func TestConfigSharedPathsRejectsInvalid(t *testing.T) {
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
