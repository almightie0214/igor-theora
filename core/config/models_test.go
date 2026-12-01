package config

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestShownModelCapabilities(t *testing.T) {
	t.Run("registered provider", func(t *testing.T) {
		original := Providers
		defer func() { Providers = original }()
		Providers = append(append([]string{}, original...), "orca")
		path, _, revision := rolesFile(t, `{}`)
		models := Models{Shown: []string{"orca:model"}}
		if _, err := SaveShownModels(path, models, revision); err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse(path, readSettingsFile(t, path))
		if err != nil || !reflect.DeepEqual(cfg.Models.Shown, models.Shown) {
			t.Fatalf("shown=%v err=%v", cfg.Models.Shown, err)
		}
	})
	path, _, revision := rolesFile(t, `{"models":{"shown":["codex:old"]},"limits":{ "no_progress_window":7 }}`)
	caps := ModelCapability{ContextTokens: 1234, ReasoningEfforts: []string{"high", "max"}, ServiceTiers: []ModelServiceTier{{ID: "priority", Name: "Fast", Description: "extra"}}}
	models := Models{Shown: []string{"codex:new", "claude:empty", "xai:unknown", "xai:context", "coral:deepseek"}, Capabilities: map[string]ModelCapability{"codex:new": caps, "claude:empty": {ReasoningEfforts: []string{}, ServiceTiers: []ModelServiceTier{}}, "xai:context": {ContextTokens: 5678}, "codex:hidden": caps}}
	next, err := SaveShownModels(path, models, revision)
	if err != nil {
		t.Fatal(err)
	}
	delete(models.Capabilities, "codex:hidden")
	cfg, err := Parse(path, readSettingsFile(t, path))
	if err != nil || !reflect.DeepEqual(cfg.Models, models) {
		t.Fatal(cfg.Models, err)
	}
	before, _ := os.ReadFile(path)
	if !bytes.Contains(before, []byte(`{ "no_progress_window":7 }`)) {
		t.Fatal(string(before))
	}
	if _, err := SaveShownModels(path, models, revision); !errors.Is(err, ErrConfigChanged) {
		t.Fatal(err)
	}
	for _, text := range []string{
		`{"models":{"shown":["openai:deepseek"]}}`,
		`{"models":{"capabilities":{"bad:x":{}}}}`,
		`{"models":{"capabilities":{"codex:":{}}}}`,
		`{"models":{"capabilities":{"codex:x":{"context_tokens":-1}}}}`,
		`{"models":{"capabilities":{"codex:x":{"reasoning_efforts":"high"}}}}`,
		`{"models":{"capabilities":{"codex:x":{"service_tiers":[{"id":1}]}}}}`,
	} {
		if _, err := Parse(path, []byte(text)); err == nil {
			t.Fatal("accepted", text)
		}
	}
	models.Capabilities["codex:new"] = ModelCapability{ContextTokens: -1}
	if _, err := SaveShownModels(path, models, next); err == nil {
		t.Fatal("negative window saved")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("invalid write changed file")
	}
	if _, err := SaveShownModels(path, Models{}, next); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse(path, readSettingsFile(t, path))
	if err != nil || len(cfg.Models.Capabilities) != 0 || len(cfg.Models.Shown) != 0 {
		t.Fatal(cfg.Models, err)
	}
}
