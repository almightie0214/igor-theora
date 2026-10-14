package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

// localRunDeps uses the production assembly with fixture clients, so new
// startup queries never contact real provider endpoints in dependency tests.
func localRunDeps(t *testing.T, ctx context.Context, cfg config.Config, logger *slog.Logger, checks ...func(context.Context, string) error) (engine.Deps, func() error, error) {
	check := func(context.Context, string) error { return nil }
	if len(checks) > 0 {
		check = checks[0]
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[]}`)
	}))
	t.Cleanup(server.Close)
	p := newFileProvider(cfg.Project.Path, logger)
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	for _, entry := range consoleRoleEntries(consoleRoleLists(cfg.Roles)) {
		// Selection also loads numbered accounts; exhausted accounts need no client.
		_, _ = p.client(ctx, entry.Provider)
	}
	for _, file := range p.files {
		if file.current != nil {
			file.current = codex.NewClient(file.auth, codex.Options{ModelsURL: server.URL, CatalogURL: server.URL})
		}
	}
	judge := runJudge(cfg)
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return engine.Deps{}, nil, err
	}
	deps, err := assembleRunDeps(ctx, cfg, logger, s, func() *fileProvider { return p }, judge, check)
	if err != nil {
		return engine.Deps{}, nil, errors.Join(err, s.Close())
	}
	return deps, s.Close, nil
}

func localDeps(t *testing.T) func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
	return func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		return localRunDeps(t, ctx, cfg, logger)
	}
}

func TestRunRolesMergesProviderCatalogs(t *testing.T) {
	for _, failed := range []string{"", "codex", "claude", "xai", "client"} {
		t.Run(failed, func(t *testing.T) {
			requests := map[string]int{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				provider := strings.TrimPrefix(r.URL.Path, "/")
				requests[provider]++
				if provider == failed {
					http.Error(w, "list failed", 500)
					return
				}
				switch provider {
				case "codex":
					fmt.Fprint(w, `{"models":[{"slug":"gpt-6.1-sol","max_context_window":872000}]}`)
				case "claude":
					fmt.Fprint(w, `{"data":[{"id":"claude-opus-4-5","max_input_tokens":200000}]}`)
				case "xai":
					fmt.Fprint(w, `{"data":[{"id":"grok-4.7","context_length":600000}]}`)
				default:
					t.Error("unexpected provider", provider)
				}
			}))
			defer server.Close()
			calls := map[string]int{}
			client := func(provider string) (*codex.Client, error) {
				calls[provider]++
				if failed == "client" && provider == "claude" {
					return nil, codex.ErrNotLoggedIn
				}
				auth := &codex.Auth{Provider: provider, AccessToken: "fixture", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
				return codex.NewClient(auth, codex.Options{CatalogURL: server.URL + "/" + provider, ModelsURL: server.URL + "/" + provider}), nil
			}
			c := config.Role{Provider: "codex", Model: "gpt-6.1-sol"}
			a := config.Role{Provider: "claude", Model: "claude-opus-4-5"}
			x := config.Role{Provider: "xai", Model: "grok-4.7"}
			primary := c
			primary.Fallback = []config.Role{a, x}
			roles := config.Roles{Implementer: primary, Reviewer: c, Maestro: a, Briefer: x, Designer: a}
			var logs bytes.Buffer
			got, err := runRoles(context.Background(), roles, client, slog.New(slog.NewJSONHandler(&logs, nil)))
			expected := map[string]int{"codex": 872000, "claude": 200000, "xai": 600000}
			table := map[string]int{"codex": 1050000, "claude": 1000000, "xai": 500000}
			bad := failed
			if bad == "client" {
				bad = "claude"
			}
			if bad != "" {
				expected[bad] = table[bad]
			}
			minimum := min(expected["codex"], expected["claude"], expected["xai"])
			windows := []int{got.Implementer.ContextTokens, got.Reviewer.ContextTokens, got.Maestro.ContextTokens, got.Briefer.ContextTokens}
			wantWindows := []int{minimum, expected["codex"], expected["claude"], expected["xai"]}
			if err != nil || !reflect.DeepEqual(windows, wantWindows) {
				t.Fatal(got, err, expected)
			}
			if len(got.Implementer.Fallback) != 2 || !reflect.DeepEqual(calls, map[string]int{"codex": 1, "claude": 1, "xai": 1}) {
				t.Fatal(got, calls)
			}
			wantRequests := map[string]int{"codex": 1, "claude": 1, "xai": 1}
			if failed == "client" {
				delete(wantRequests, "claude")
			}
			if !reflect.DeepEqual(requests, wantRequests) {
				t.Fatal(requests)
			}
			if bad != "" && !strings.Contains(logs.String(), bad+" catalog unavailable; falling back to context table") {
				t.Fatal(logs.String())
			}
			if strings.Contains(logs.String(), `"level":"WARN"`) || !strings.Contains(logs.String(), `"source":"catalog"`) || bad != "" && !strings.Contains(logs.String(), `"source":"table"`) {
				t.Fatal(logs.String())
			}
		})
	}
}

func TestRunRolesCatalogCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	role := config.Role{Provider: "xai", Model: "grok-4.7"}
	_, err := runRoles(ctx, config.Roles{Implementer: role}, func(string) (*codex.Client, error) {
		cancel()
		return nil, codex.ErrNotLoggedIn
	}, slog.Default())
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
