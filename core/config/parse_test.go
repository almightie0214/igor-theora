package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseMatchesLoad(t *testing.T) {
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
