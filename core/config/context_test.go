package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextTokensResolutionOrder(t *testing.T) {
	cases := []struct {
		name, provider, model     string
		configured, catalog, want int
		source                    string
	}{
		{"config", "codex", "gpt-6.1-sol", 123, 872000, 123, "config"},
		{"catalog", "codex", "gpt-6.1-sol", 0, 872000, 872000, "catalog"},
		{"catalog-unknown", "codex", "new-model", 0, 456, 456, "catalog"},
		{"gpt", "codex", "gpt-6.1-sol", 0, 0, 1050000, "table"},
		{"grok", "xai", "grok-4.7", 0, 0, 500000, "table"},
		{"opus", "claude", "claude-opus-4-6", 0, 0, 1000000, "table"},
		{"opus-prefix", "claude", "claude-opus-future", 0, 0, 1000000, "table"},
		{"negative-catalog", "codex", "gpt-6.1-sol", 0, -1, 1050000, "table"},
		{"unknown", "codex", "new-model", 0, 0, 0, ""},
		{"catalog-xai", "xai", "new-model", 0, 456, 456, "catalog"},
		{"not-prefix", "claude", "not-claude-opus-4-6", 0, 0, 0, ""},
		{"not-exact", "codex", "gpt-6.1-sol-extra", 0, 0, 0, ""},
		{"negative-config", "codex", "gpt-6.1-sol", -1, 872000, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			role := Role{Provider: tc.provider, Model: tc.model, ContextTokens: tc.configured}
			got, source, err := ResolveContextTokens("reviewer", role, map[string]int{tc.model: tc.catalog})
			if got != tc.want || source != tc.source || (err != nil) != (tc.want == 0) {
				t.Fatalf("resolution = %d, %q, %v; want %d, %q", got, source, err, tc.want, tc.source)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "theora.json")
	data := `{"roles":{"reviewer":{"model":"unknown-model","context_tokens":0}}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unknown model rejected at load: %v", err)
	}
	_, _, err = ResolveContextTokens("reviewer", cfg.Roles.Reviewer, nil)
	if err == nil || err.Error() != "모델 unknown-model의 context_tokens를 roles.reviewer에 적어라" {
		t.Fatalf("unknown model resolution error: %v", err)
	}
	cfg.Roles.Reviewer.ContextTokens = 1000
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Roles.Reviewer.ContextTokens != 1000 {
		t.Fatalf("context_tokens round trip: %#v, %v", got, err)
	}
}

func TestResolveContextTokensAnyProviderCatalog(t *testing.T) {
	for _, role := range []Role{{Provider: "claude", Model: "claude-opus-4-5"}, {Provider: "xai", Model: "grok-4.7"}} {
		for _, tc := range []struct {
			configured int
			catalog    map[string]int
			want       int
			source     string
		}{
			{123, map[string]int{role.Model: 200000}, 123, "config"},
			{0, map[string]int{role.Model: 200000}, 200000, "catalog"},
			{0, map[string]int{"other": 200000}, map[string]int{"claude": 1000000, "xai": 500000}[role.Provider], "table"},
			{0, map[string]int{role.Model: 0}, map[string]int{"claude": 1000000, "xai": 500000}[role.Provider], "table"},
		} {
			role.ContextTokens = tc.configured
			got, source, err := ResolveContextTokens("reviewer", role, tc.catalog)
			if err != nil || got != tc.want || source != tc.source {
				t.Fatal(role, got, source, err)
			}
		}
	}
}

func TestMaxInputCharsKeyRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, value := range []string{"400000", "0", "null", `"bad"`} {
		if err := os.WriteFile(path, []byte(`{"limits":{"max_input_chars":`+value+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), "limits.max_input_chars는 roles.<role>.context_tokens로 옮겨졌다") {
			t.Fatalf("max_input_chars=%s error: %v", value, err)
		}
	}
}
