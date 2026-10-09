package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestShownModelsConfig(t *testing.T) {
	for _, text := range []string{`{}`, `{"models":{}}`, `{"models":{"shown":[]}}`} {
		_, cfg, _ := rolesFile(t, text)
		if cfg.Models.Shown == nil || len(cfg.Models.Shown) != 0 {
			t.Fatal(cfg.Models)
		}
	}
	cfg := Default(t.TempDir(), t.TempDir())
	data, err := json.Marshal(cfg)
	if err != nil || !bytes.Contains(data, []byte(`"models":{"shown":[]}`)) {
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
	next, err := SaveShownModels(path, shown, revision)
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
	if _, err := SaveShownModels(path, nil, revision); !errors.Is(err, ErrConfigChanged) {
		t.Fatal(err)
	}
	if _, err := SaveShownModels(path, []string{"foo:x"}, next); err == nil || !strings.Contains(err.Error(), "models.shown[0]") {
		t.Fatal(err)
	}
	unchanged, _ := os.ReadFile(path)
	if !bytes.Equal(data, unchanged) {
		t.Fatal("failed write changed file")
	}
	if _, err := SaveShownModels(path, nil, next); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || cfg.Models.Shown == nil || len(cfg.Models.Shown) != 0 {
		t.Fatal(cfg.Models, err)
	}
}
