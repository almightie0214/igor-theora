package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

type roleWindowLog struct {
	Msg           string `json:"msg"`
	Role          string `json:"role"`
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	Source        string `json:"source"`
	Index         int    `json:"index"`
	ContextTokens int    `json:"context_tokens"`
}

func TestRoleWindows(t *testing.T) {
	testHome(t)
	t.Run("ChainWindows", roleWindowChains)
	t.Run("StartAndReloadWindows", roleWindowStart)
	t.Run("account filter before window filter", roleWindowAccounts)
	t.Run("CompareWindows", roleWindowCompare)
}

func roleChain(entries []config.Role) config.Role {
	role := entries[0]
	role.Fallback = append([]config.Role(nil), entries[1:]...)
	return role
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func roleWindowLogs(t *testing.T, log *bytes.Buffer) ([]int, []roleWindowLog) {
	var warns []int
	var infos []roleWindowLog
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		var record roleWindowLog
		if line == "" {
			continue
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		switch record.Msg {
		case "role context window unknown":
			warns = append(warns, record.Index)
		case "role context window":
			infos = append(infos, record)
		}
	}
	return warns, infos
}

// A 403 live catalog still leaves the operator's stored window.
func savedWindows() config.Models {
	return config.Models{
		Shown: []string{"coral:deepseek-v4.1-flash-fast", "coral:shared"},
		Capabilities: map[string]config.ModelCapability{
			"coral:deepseek-v4.1-flash-fast": {ContextTokens: 1048576},
			"coral:shared":                   {ContextTokens: 1048576},
		},
	}
}

func failedCatalog(string) (map[string]int, error) { return nil, errors.New("catalog 403") }

func windowClient(byProvider map[string]map[string]int) func(string) (map[string]int, error) {
	return func(provider string) (map[string]int, error) {
		windows, found := byProvider[provider]
		if !found {
			return nil, errors.New("catalog 403")
		}
		return windows, nil
	}
}

type roleWindowCase struct {
	name        string
	models      config.Models
	chain       []config.Role
	live        func(string) (map[string]int, error)
	compare     bool
	want        engine.Role
	wantSources []string
	wantWarn    []int
	wantErr     string
}

func roleWindowChains(t *testing.T) {
	testHome(t)
	flash := config.Role{Provider: "coral", Model: "deepseek-v4.1-flash-fast", Effort: "high"}
	cancel := config.Role{Provider: "coral", Model: "unknown", Effort: "high"}
	sol := config.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
	opus := config.Role{Provider: "claude", Model: "claude-opus-5-5", Effort: "low"}
	sharedCoral := config.Role{Provider: "coral", Model: "shared", Effort: "high"}
	sharedXAI := config.Role{Provider: "xai", Model: "shared", Effort: "low"}
	xaiOnly := windowClient(map[string]map[string]int{"xai": {"shared": 200000}})
	for _, tc := range []roleWindowCase{
		{name: "saved window survives failed catalog", models: savedWindows(), live: failedCatalog,
			chain: []config.Role{flash, sol},
			want: engine.Role{Provider: "coral", Model: "deepseek-v4.1-flash-fast", Effort: "high", ContextTokens: 1048576,
				Fallback: []codex.Target{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high", ContextTokens: 1050000}}},
			wantSources: []string{"catalog", "table"}},
		{name: "unknown first entry leaves the rest", models: savedWindows(), live: failedCatalog,
			chain:       []config.Role{cancel, sol, opus},
			want:        engine.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high", ContextTokens: 1050000, Fallback: []codex.Target{{Provider: "claude", Model: "claude-opus-5-5", Effort: "low", ContextTokens: 1000000}}},
			wantSources: []string{"table", "table"}, wantWarn: []int{0}},
		{name: "no entry keeps a window", models: savedWindows(), live: failedCatalog,
			chain:    []config.Role{cancel, {Provider: "xai", Model: "unknown-two", Effort: "low"}},
			wantErr:  "unknown-two",
			wantWarn: []int{0, 1}},
		{name: "another provider's saved window is not borrowed", models: savedWindows(), live: failedCatalog,
			chain:       []config.Role{sharedCoral, sharedXAI},
			want:        engine.Role{Provider: "coral", Model: "shared", Effort: "high", ContextTokens: 1048576},
			wantSources: []string{"catalog"}, wantWarn: []int{1}},
		{name: "same model name keeps each provider's own window", models: savedWindows(), live: xaiOnly,
			chain:       []config.Role{sharedCoral, sharedXAI},
			want:        engine.Role{Provider: "coral", Model: "shared", Effort: "high", ContextTokens: 1048576, Fallback: []codex.Target{{Provider: "xai", Model: "shared", Effort: "low", ContextTokens: 200000}}},
			wantSources: []string{"catalog", "catalog"}},
		{name: "compare keeps the requested chain", models: savedWindows(), live: failedCatalog, compare: true,
			chain:   []config.Role{cancel, sol},
			wantErr: "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			role := roleChain(tc.chain)
			log := &bytes.Buffer{}
			logger := slog.New(slog.NewJSONHandler(log, nil))
			catalogs, err := runRoleCatalog(context.Background(), config.Roles{Implementer: role}, tc.models, tc.live, logger)
			if err != nil {
				t.Fatal(err)
			}
			got, err := resolveRoleList("implementer", role, catalogs, !tc.compare, logger)
			warns, infos := roleWindowLogs(t, log)
			if !reflect.DeepEqual(warns, tc.wantWarn) {
				t.Fatalf("warned entries: %v want %v", warns, tc.wantWarn)
			}
			if tc.wantErr != "" {
				roleWindowRefused(t, err, infos, tc.wantErr)
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("role: %+v %v; want %+v", got, err, tc.want)
			}
			roleWindowReported(t, got, infos, tc.wantSources)
		})
	}
	roleWindowLeftoverKey(t)
}

// A leftover context_tokens key is unknown input; the saved capability decides the window.
func roleWindowLeftoverKey(t *testing.T) {
	data := `{"roles":{"implementer":[{"provider":"coral","model":"deepseek-v4.1-flash-fast","effort":"high","context_tokens":500000}]},"models":{"shown":["coral:deepseek-v4.1-flash-fast"],"capabilities":{"coral:deepseek-v4.1-flash-fast":{"context_tokens":1048576}}}}`
	cfg, err := config.Parse(filepath.Join(t.TempDir(), "theora.json"), []byte(data))
	if err != nil || !reflect.DeepEqual(cfg.Unknown, []string{"roles.implementer[0].context_tokens"}) {
		t.Fatalf("leftover key = %v, %v", cfg.Unknown, err)
	}
	log := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(log, nil))
	catalogs, err := runRoleCatalog(context.Background(), config.Roles{Implementer: cfg.Roles.Implementer}, cfg.Models, failedCatalog, logger)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveRoleList("implementer", cfg.Roles.Implementer, catalogs, true, logger)
	want := engine.Role{Provider: "coral", Model: "deepseek-v4.1-flash-fast", Effort: "high", ContextTokens: 1048576}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("leftover role window: %+v %v", got, err)
	}
	_, infos := roleWindowLogs(t, log)
	roleWindowReported(t, got, infos, []string{"catalog"})
}

func roleWindowRefused(t *testing.T, err error, infos []roleWindowLog, want string) {
	if !errors.Is(err, errRunContextInvalid) || err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v; want %s error", err, want)
	}
	if len(infos) != 0 {
		t.Fatalf("kept windows after refusal: %+v", infos)
	}
}

func roleWindowReported(t *testing.T, got engine.Role, infos []roleWindowLog, wantSources []string) {
	var models, sources []string
	for _, record := range infos {
		models, sources = append(models, record.Model), append(sources, record.Source)
	}
	kept := []string{got.Model}
	for _, target := range got.Fallback {
		kept = append(kept, target.Model)
	}
	if !reflect.DeepEqual(sources, wantSources) || !reflect.DeepEqual(models, kept) {
		t.Fatalf("reported windows: %v sources %v want %v %v", models, sources, kept, wantSources)
	}
}

func roleWindowStart(t *testing.T) {
	testHome(t)
	startRole := `{"roles":{"implementer":[{"provider":"coral","model":"deepseek-v4.1-flash-fast","effort":"high"},{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},{"provider":"claude","model":"claude-opus-5-5","effort":"low"}]},"models":{"shown":["coral:deepseek-v4.1-flash-fast"],"capabilities":{"coral:deepseek-v4.1-flash-fast":{"context_tokens":1048576}}}}`
	cfg, err := config.Parse(filepath.Join(t.TempDir(), "theora.json"), []byte(startRole))
	if err != nil {
		t.Fatal(err)
	}
	roles, err := runRoles(context.Background(), cfg.Roles, cfg.Models, map[string]bool{"coral": true, "codex": true, "claude": true}, failedCatalog, quietLogger())
	want := engine.Role{Provider: "coral", Model: "deepseek-v4.1-flash-fast", Effort: "high", ContextTokens: 1048576,
		Fallback: []codex.Target{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high", ContextTokens: 1050000}, {Provider: "claude", Model: "claude-opus-5-5", Effort: "low", ContextTokens: 1000000}}}
	if err != nil || !reflect.DeepEqual(roles.Implementer, want) || !reflect.DeepEqual(roles.Maestro, want) {
		t.Fatalf("engine start: %+v %v", roles, err)
	}
	// Reload reads the same bytes and must keep the same chain.
	path := settingsFileIn("theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(startRole), 0600); err != nil {
		t.Fatal(err)
	}
	client := settingsClients(t)
	if s, _, err := newSettingsReader(quietLogger(), client).reload(context.Background()); err != nil || !reflect.DeepEqual(s.Roles.Implementer, want) {
		t.Fatalf("settings reload: %+v %v", s, err)
	}
	// Only a role with no known entry left refuses the start.
	unknown := strings.ReplaceAll(startRole, `},{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},{"provider":"claude","model":"claude-opus-5-5","effort":"low"}`, `}`)
	cfg, err = config.Parse(filepath.Join(t.TempDir(), "theora.json"), []byte(strings.ReplaceAll(unknown, `"coral:deepseek-v4.1-flash-fast"`, `"coral:unknown"`)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runRoles(context.Background(), cfg.Roles, cfg.Models, map[string]bool{"coral": true}, failedCatalog, quietLogger()); !errors.Is(err, errRunContextInvalid) {
		t.Fatalf("start without any known window: %v", err)
	}
}

func roleWindowAccounts(t *testing.T) {
	testHome(t)
	role := roleChain([]config.Role{{Provider: "coral", Model: "missing-account", Effort: "high"}, {Provider: "codex", Model: "unknown", Effort: "high"}, {Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}})
	var log bytes.Buffer
	roles, err := runRoles(context.Background(), config.Roles{Implementer: role}, config.Models{}, map[string]bool{"codex": true}, failedCatalog, slog.New(slog.NewJSONHandler(&log, nil)))
	if err != nil || roles.Implementer.Model != "gpt-6.1-sol" || len(roles.Implementer.Fallback) != 0 {
		t.Fatal(roles, err)
	}
	warns, _ := roleWindowLogs(t, &log)
	if !reflect.DeepEqual(warns, []int{0}) {
		t.Fatal("accountless entry reached window validation", warns, log.String())
	}
}

func roleWindowCompare(t *testing.T) {
	testHome(t)
	ctx := context.Background()
	_, s, cfg := compareFixture(t)
	models := config.Models{
		Shown: []string{"codex:first", "claude:second", "codex:other", "codex:reviewer", "claude:grader"},
		Capabilities: map[string]config.ModelCapability{
			"codex:first": {ContextTokens: 400000}, "claude:second": {ContextTokens: 200000}, "codex:other": {ContextTokens: 300000},
			"codex:reviewer": {ContextTokens: 250000}, "claude:grader": {ContextTokens: 200000},
		},
	}
	catalog := func(role config.Role) (map[string]map[string]int, error) {
		catalogs, err := runRoleCatalog(ctx, config.Roles{Implementer: role}, models, failedCatalog, quietLogger())
		return catalogs, err
	}
	if code, err := addCompare(ctx, s, comparePlanJSON("windows", "a", "b"), cfg, io.Discard, "127.0.0.1:0", catalog, quietLogger()); code != 0 || err != nil {
		t.Fatalf("compare with saved windows: %d %v", code, err)
	}
	tasks, err := s.Tasks(ctx, "theora-compare-windows")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		var meta compareTaskMeta
		if err := json.Unmarshal([]byte(task.Compare), &meta); err != nil {
			t.Fatal(err)
		}
		want := engine.Role{Provider: "codex", Model: "other", Effort: "low", ContextTokens: 300000}
		if meta.Arm == "a" {
			want = engine.Role{Provider: "codex", Model: "first", Effort: "high", ServiceTier: "default", ContextTokens: 400000, Fallback: []codex.Target{{Provider: "claude", Model: "second", Effort: "medium", ContextTokens: 200000}}}
		}
		if !reflect.DeepEqual(meta.Role, want) {
			t.Fatalf("compare window: %+v", meta.Role)
		}
	}
	// An arm entry with no known window refuses the comparison.
	unknownArm := strings.ReplaceAll(string(comparePlanJSON("unknown", "a", "b")), `"second"`, `"unlisted"`)
	if code, err := addCompare(ctx, s, []byte(unknownArm), cfg, io.Discard, "127.0.0.1:0", catalog, quietLogger()); code != 2 || !errors.Is(err, errRunContextInvalid) {
		t.Fatalf("compare with an unknown entry: %d %v", code, err)
	}
}
