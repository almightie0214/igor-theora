package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

func TestRoleConfiguration(t *testing.T) {
	testHome(t)
	for _, raw := range []string{
		`{}`,
		`{"roles":{"checker":[{"provider":"hive","model":"check-model","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}]}}`,
	} {
		cfg, err := config.Parse(filepath.Join(t.TempDir(), "theora.json"), []byte(raw))
		designOK(t, err)
		roles, err := runRoles(context.Background(), cfg.Roles, cfg.Models, func(provider string) (map[string]int, error) {
			if provider == "hive" {
				return map[string]int{"check-model": 50000}, nil
			}
			return nil, nil
		}, quietLogger())
		designOK(t, err)
		want := engine.Role{}
		if cfg.Roles.Checker.Provider != "" {
			want = engine.Role{Provider: "hive", Model: "check-model", Effort: "high", ContextTokens: 50000,
				Fallback: []codex.Target{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "low", ContextTokens: 1050000}}}
		}
		if !reflect.DeepEqual(roles.Checker, want) {
			t.Fatalf("checker = %+v; want %+v", roles.Checker, want)
		}
	}
	t.Run("contract source", func(t *testing.T) {
		project := t.TempDir()
		writeTestFile(t, filepath.Join(project, ".theora", "roles", "checker", "agent.md"), "project checker")
		harness := filepath.Join(t.TempDir(), "AGENTS.md")
		writeTestFile(t, harness, "harness")
		var logs bytes.Buffer
		designOK(t, logContractSources(config.Project{Path: project, RoleContracts: config.DefaultRoles(project), HarnessContract: harness}, slog.New(slog.NewJSONHandler(&logs, nil))))
		var record map[string]any
		designOK(t, json.Unmarshal(logs.Bytes(), &record))
		if record["checker"] != "project" {
			t.Fatalf("checker contract source = %v", record)
		}
	})
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

func writeProviderLogin(t *testing.T, path, name, tag string, expires, stamp time.Time) {
	data, err := json.Marshal(codex.Auth{Provider: name, AccessToken: tag + "-access", RefreshToken: tag + "-refresh", AccountID: tag + "-account", UserAgent: "claude-cli/" + tag, ExpiresAt: expires})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(data))
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}
