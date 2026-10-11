package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func settingsFile(t *testing.T) (*settingsReader, *bytes.Buffer) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	r := newSettingsReader(cfg, slog.New(slog.NewJSONHandler(log, nil)), func(context.Context, string) (*codex.Client, error) { return nil, codex.ErrNotLoggedIn })
	return r, log
}

func putSettings(t *testing.T, r *settingsReader, data string) {
	if err := os.WriteFile(r.path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsReaderSharedPaths(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	ctx := context.Background()
	first, err := r.reload(ctx)
	if err != nil || first == nil || strings.Join(first.Limits.SharedPaths, ",") != "docs/,theora.budget.json" {
		t.Fatal(first, err)
	}
	putSettings(t, r, `{"limits":{"shared_paths":["docs/design/","README.md"]}}`)
	next, err := r.reload(ctx)
	if err != nil || next == nil || strings.Join(next.Limits.SharedPaths, ",") != "docs/design/,README.md" {
		t.Fatal(next, err)
	}
	if same, err := r.reload(ctx); same != nil || err != nil {
		t.Fatal(same, err)
	}
	putSettings(t, r, `{"limits":{"shared_paths":[]}}`)
	if empty, err := r.reload(ctx); err != nil || empty == nil || len(empty.Limits.SharedPaths) != 0 {
		t.Fatal(empty, err)
	}
}

func TestSettingsReloadFileVersions(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	ctx := context.Background()
	first, err := r.reload(ctx)
	if err != nil || first == nil || first.Roles.Implementer.ContextTokens != 1050000 {
		t.Fatal(first, err)
	}
	if s, err := r.reload(ctx); s != nil || err != nil {
		t.Fatal(s, err)
	}
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5"}}}`)
	if s, err := r.reload(ctx); err != nil || s == nil || s.Roles.Implementer.Model != "claude-opus-5-5" || s.Roles.Implementer.ContextTokens != 1000000 {
		t.Fatal(s, err)
	}
}

func TestSettingsReloadCatalog(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	calls := make(chan struct{}, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls <- struct{}{}
		_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-6.1-sol","max_context_window":872000}]}`))
	}))
	defer server.Close()
	r.client = func(context.Context, string) (*codex.Client, error) {
		auth := &codex.Auth{Provider: "codex", AccessToken: "fixture", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
		return codex.NewClient(auth, codex.Options{CatalogURL: server.URL, ModelsURL: server.URL}), nil
	}
	s, err := r.reload(context.Background())
	if err != nil || s == nil || s.Roles.Implementer.ContextTokens != 872000 {
		t.Fatal(s, err)
	}
	if len(calls) != 1 {
		t.Fatal("catalog requests", len(calls))
	}
	if s, err := r.reload(context.Background()); s != nil || err != nil {
		t.Fatal(s, err)
	}
	if len(calls) != 1 {
		t.Fatal("unchanged file queried catalog")
	}
}

func TestSettingsReloadAssembly(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "codex-auth.json"), `{"provider":"codex","account_id":"fixture-account","access_token":"fixture","refresh_token":"fixture","expires_at":"2099-01-01T00:00:00Z"}`)
	deps, closeStore, err := localRunDeps(t, context.Background(), cfg, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore()
	if deps.Reload == nil {
		t.Fatal("assembly omitted reload")
	}
	// Save after assembly but before the first tick must not be lost.
	cfg.Roles.Implementer.Model = "claude-opus-5-5"
	cfg.Roles.Implementer.Provider = "claude"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	s, err := deps.Reload(context.Background())
	if err != nil || s == nil || s.Roles.Implementer.Model != "claude-opus-5-5" || s.Roles.Implementer.ContextTokens != 1000000 {
		t.Fatal(s, err)
	}
}

func TestSettingsReloadInvalidJSON(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	ctx := context.Background()
	putSettings(t, r, `{broken`)
	if s, err := r.reload(ctx); s != nil || err == nil {
		t.Fatal(s, err)
	}
	if s, err := r.reload(ctx); s != nil || err != nil {
		t.Fatal(s, err)
	}
	putSettings(t, r, `{}`)
	if s, err := r.reload(ctx); s == nil || err != nil {
		t.Fatal(s, err)
	}
}

func TestSettingsReloadInvalidContext(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	ctx := context.Background()
	// A role without a known window is rejected once, then retried when fixed.
	putSettings(t, r, `{"roles":{"implementer":{"model":"unknown"}}}`)
	if s, err := r.reload(ctx); s != nil || !errors.Is(err, errRunContextInvalid) {
		t.Fatal(s, err)
	}
	if s, err := r.reload(ctx); s != nil || err != nil {
		t.Fatal(s, err)
	}
	putSettings(t, r, `{"roles":{"implementer":{"model":"unknown","context_tokens":32000}}}`)
	if s, err := r.reload(ctx); s == nil || err != nil || s.Roles.Implementer.ContextTokens != 32000 {
		t.Fatal(s, err)
	}
}

func TestSettingsReloadRestartKeysAndLoggedOut(t *testing.T) {
	t.Parallel()
	r, log := settingsFile(t)
	putSettings(t, r, `{"project":{"branch":"different"},"judge":{"provider":"typesafe","model":"jev-latest"},"roles":{"implementer":{"provider":"xai","model":"grok-4.7"}},"limits":{"max_parallel_tasks":3},"tools":{"run_allow":[["go","test"]]}}`)
	s, err := r.reload(context.Background())
	if err != nil || s == nil || s.Roles.Implementer.Provider != "xai" || s.Roles.Implementer.ContextTokens != 500000 || s.Limits.MaxParallelTasks != 3 || s.RunAllow[0][1] != "test" {
		t.Fatal(s, err)
	}
	text := log.String()
	if strings.Count(text, "settings change needs restart") != 2 || !strings.Contains(text, `"key":"project"`) || !strings.Contains(text, `"key":"judge"`) {
		t.Fatal(text)
	}
	if s, err := r.reload(context.Background()); s != nil || err != nil || log.String() != text {
		t.Fatal(s, err, log.String())
	}
}

func TestSettingsReloadSingleRead(t *testing.T) {
	t.Parallel()
	r, _ := settingsFile(t)
	putSettings(t, r, `{"roles":{"implementer":{"provider":"claude","model":"claude-opus-5-5"}}}`)
	r.afterRead = func() { putSettings(t, r, `{"roles":{"implementer":{"model":"gpt-6.1-sol"}}}`) }
	s, err := r.reload(context.Background())
	if err != nil || s == nil || s.Roles.Implementer.Model != "claude-opus-5-5" {
		t.Fatal(s, err)
	}
	r.afterRead = nil
	s, err = r.reload(context.Background())
	if err != nil || s == nil || s.Roles.Implementer.Model != "gpt-6.1-sol" {
		t.Fatal(s, err)
	}
	if err := os.Remove(r.path); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if s, err := r.reload(context.Background()); s != nil || err == nil {
			t.Fatal(s, err)
		}
	}
	putSettings(t, r, `{}`)
	if s, err := r.reload(context.Background()); s == nil || err != nil {
		t.Fatal(s, err)
	}
}
