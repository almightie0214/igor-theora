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
	t.Run("account availability", roleAccounts)
	t.Run("comparison arms without accounts", roleCompareAccounts)
	for _, raw := range []string{
		`{}`,
		`{"roles":{"checker":[{"provider":"hive","model":"check-model","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}]}}`,
	} {
		cfg, err := config.Parse(filepath.Join(t.TempDir(), "theora.json"), []byte(raw))
		designOK(t, err)
		roles, err := runRoles(context.Background(), cfg.Roles, cfg.Models, map[string]bool{"hive": true, "codex": true}, func(provider string) (map[string]int, error) {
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

func roleAccounts(t *testing.T) {
	testHome(t)
	p := newFileProvider(t.TempDir(), quietLogger())
	ctx := context.Background()
	available := roleProviders(ctx, p.client)
	role := roleChain([]config.Role{{Provider: "codex", Model: "unknown", Effort: "high"}, {Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}})
	for _, connected := range []bool{false, true} {
		if connected {
			writeTestFile(t, filepath.Join(p.dir, "claude-auth.json"), `{"provider":"claude","api_key":"test-key"}`)
			available = roleProviders(ctx, p.client)
		}
		roles, err := runRoles(ctx, config.Roles{Implementer: role, Librarian: role}, config.Models{}, available, failedCatalog, quietLogger())
		designOK(t, err)
		want := engine.Role{}
		if connected {
			want = engine.Role{Provider: "claude", Model: "claude-opus-5-5", Effort: "high", ContextTokens: 1000000}
		}
		if !reflect.DeepEqual(roles.Implementer, want) || !reflect.DeepEqual(roles.Librarian, want) {
			t.Fatal("account filtering", roles, want)
		}
	}
}

func roleCompareAccounts(t *testing.T) {
	testHome(t)
	_, s, cfg := compareFixture(t)
	var plan map[string]any
	designOK(t, json.Unmarshal(comparePlanJSON("accountless", "a", "b"), &plan))
	cfg.Roles.Reviewer = config.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
	plan["grader"] = []config.Role{{Provider: "xai", Model: "grok-4.7", Effort: "high"}}
	plan["arms"] = map[string]any{
		"a": map[string]any{"implementer": []config.Role{{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}}},
		"b": map[string]any{"implementer": []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}}},
	}
	catalog := func(role config.Role) (map[string]map[string]int, error) {
		return runRoleCatalog(context.Background(), config.Roles{Implementer: role}, config.Models{}, failedCatalog, quietLogger())
	}
	code, err := addCompare(context.Background(), s, mustJSON(t, plan), cfg, &bytes.Buffer{}, "127.0.0.1:0", catalog, quietLogger())
	if code != 0 || err != nil {
		t.Fatal("accountless comparison failed", code, err)
	}
	tasks, err := s.Tasks(context.Background(), "theora-compare-accountless")
	designOK(t, err)
	if len(tasks) != 4 {
		t.Fatal("comparison dropped accountless arms", tasks)
	}
	for _, task := range tasks {
		var meta compareTaskMeta
		designOK(t, json.Unmarshal([]byte(task.Compare), &meta))
		want := map[string]string{"a": "claude-opus-5-5", "b": "gpt-6.1-sol"}[meta.Arm]
		if meta.Role.Model != want || meta.Role.ContextTokens == 0 || meta.Reviewer.Model != "gpt-6.1-sol" || meta.Grader.Model != "grok-4.7" {
			t.Fatal("comparison did not freeze accountless models", meta)
		}
	}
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
