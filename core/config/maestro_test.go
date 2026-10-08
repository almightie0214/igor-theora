package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMaestroRoleConfigDefaults(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	cfg := Default(root, filepath.Join(root, "roles"))
	if !reflect.DeepEqual(cfg.Roles.Maestro, cfg.Roles.Implementer) || !reflect.DeepEqual(cfg.Roles.Maestro, cfg.Roles.Reviewer) {
		t.Fatalf("defaults=%+v", cfg.Roles)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{`{}`, `{"roles":{"maestro":{}}}`, `{"roles":{"maestro":{"effort":"low"}}}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		want := cfg.Roles.Implementer
		if strings.Contains(data, "low") {
			want.Effort = "low"
		}
		if !reflect.DeepEqual(got.Roles.Maestro, want) {
			t.Fatalf("Load(%s) maestro=%+v want=%+v", data, got.Roles.Maestro, want)
		}
	}
}

func TestMaestroRoleFollowsImplementer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		name string
		data string
		want Role
	}{
		{
			name: "omitted maestro",
			data: `{"roles":{"implementer":{"provider":"xai","model":"grok-4.7","effort":"low"}}}`,
			want: Role{Provider: "xai", Model: "grok-4.7", Effort: "low"},
		},
		{
			name: "partial maestro",
			data: `{"roles":{"implementer":{"provider":"xai","model":"grok-4.7","effort":"low"},"maestro":{"effort":"high"}}}`,
			want: Role{Provider: "xai", Model: "grok-4.7", Effort: "high"},
		},
		{
			name: "default implementer",
			data: `{}`,
			want: Default("", "").Roles.Implementer,
		},
		{
			name: "empty maestro",
			data: `{"roles":{"implementer":{"provider":"xai","model":"grok-4.7","effort":"low","context_tokens":12345},"maestro":{}}}`,
			want: Role{Provider: "xai", Model: "grok-4.7", Effort: "low", ContextTokens: 12345},
		},
		{
			name: "all five fields",
			data: `{"roles":{"implementer":{"model":"custom","effort":"low","context_tokens":12345,"service_tier":"priority"}}}`,
			want: Role{Provider: "codex", Model: "custom", Effort: "low", ContextTokens: 12345, ServiceTier: "priority"},
		},
		{
			name: "explicit zero and empty fields",
			data: `{"roles":{"implementer":{"context_tokens":12345,"service_tier":"priority"},"maestro":{"context_tokens":0,"service_tier":""}}}`,
			want: Default("", "").Roles.Implementer,
		},
		{
			name: "explicit provider and model",
			data: `{"roles":{"implementer":{"provider":"xai","model":"grok-4.7","effort":"low"},"maestro":{"provider":"codex","model":"custom","context_tokens":54321,"service_tier":"priority"}}}`,
			want: Role{Provider: "codex", Model: "custom", Effort: "low", ContextTokens: 54321, ServiceTier: "priority"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Roles.Maestro, tc.want) {
				t.Fatalf("maestro=%+v want=%+v", got.Roles.Maestro, tc.want)
			}
			if tc.data == `{}` && !reflect.DeepEqual(got.Roles.Implementer, tc.want) {
				t.Fatalf("implementer=%+v want=%+v", got.Roles.Implementer, tc.want)
			}
		})
	}
}

func TestMaestroContextTokensResolution(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	cfg := Default(root, filepath.Join(root, "roles"))
	for _, tc := range []struct {
		role    Role
		catalog map[string]int
		tokens  int
		source  string
	}{
		{Role{Provider: "codex", Model: "unknown", ContextTokens: 12345}, map[string]int{"unknown": 54321}, 12345, "config"},
		{Role{Provider: "codex", Model: "gpt-6.1-sol"}, map[string]int{"gpt-6.1-sol": 872000}, 872000, "catalog"},
		{cfg.Roles.Maestro, nil, 1050000, "table"},
		{Role{Provider: "xai", Model: "grok-4.7"}, nil, 500000, "table"},
		{Role{Provider: "claude", Model: "claude-opus-next"}, nil, 1000000, "table"},
	} {
		cfg.Roles.Maestro = tc.role
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || !reflect.DeepEqual(got.Roles.Maestro, tc.role) {
			t.Fatalf("round trip=%+v err=%v", got.Roles.Maestro, err)
		}
		tokens, source, err := ResolveContextTokens("maestro", got.Roles.Maestro, tc.catalog)
		if err != nil || tokens != tc.tokens || source != tc.source {
			t.Fatalf("resolution=%d/%s/%v", tokens, source, err)
		}
	}
	if err := os.WriteFile(path, []byte(`{"roles":{"maestro":{"model":"unknown"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("unknown model rejected on load: %v", err)
	}
	if _, _, err := ResolveContextTokens("maestro", got.Roles.Maestro, nil); err == nil || !strings.Contains(err.Error(), "roles.maestro") {
		t.Fatalf("unknown model resolution=%v", err)
	}
}

func TestMaestroRoleConfigRejectsInvalidValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, data := range []string{
		`{"roles":{"maestro":{"provider":"other"}}}`, `{"roles":{"maestro":{"provider":""}}}`,
		`{"roles":{"maestro":{"provider":null}}}`, `{"roles":{"maestro":{"model":null}}}`,
		`{"roles":{"maestro":{"context_tokens":-1}}}`, `{"roles":{"maestro":{"context_tokens":1.5}}}`,
		`{"roles":{"maestro":{"context_tokens":"1"}}}`, `{"roles":{"maestro":{"unknown":1}}}`,
		`{"roles":{"maestro":{"provider":"xai","service_tier":"priority"}}}`,
		`{"roles":{"implementer":{"service_tier":"priority"},"maestro":{"provider":"xai"}}}`,
		`{"roles":{"implementer":{"provider":"xai","model":"grok-4.7"},"maestro":{"model":1}}}`,
		`{"roles":{"implementer":{"provider":"xai","model":"grok-4.7"},"maestro":{"effort":null}}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("Load(%s) succeeded", data)
		}
	}
}
