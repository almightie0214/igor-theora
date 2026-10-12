package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func TestBabysitterOnlyCodexCatalog(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		tokens      int
	}{
		{"babysitter", "watch-model", 500000},
		{"briefer", "brief-model", 872000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "briefer" {
				t.Parallel()
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				_, _ = io.WriteString(w, `{"models":[{"slug":"`+tc.model+`","context_window":272000,"max_context_window":872000}]}`)
			}))
			defer server.Close()
			auth := &codex.Auth{AccessToken: "test", AccountID: "account", ExpiresAt: time.Now().Add(time.Hour)}
			client := codex.NewClient(auth, codex.Options{CatalogURL: server.URL})
			role := config.Role{Provider: "xai", Model: "grok-4.7"}
			roles := config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role, Designer: role}
			catalogRole := config.Role{Provider: "codex", Model: tc.model, Effort: "low", ServiceTier: "priority"}
			if tc.name == "babysitter" {
				catalogRole.Fallback = []config.Role{role}
				roles.Babysitter = catalogRole
			} else {
				roles.Briefer = catalogRole
			}
			result, err := runRoles(context.Background(), roles, func(provider string) (*codex.Client, error) {
				if provider != "codex" {
					return nil, codex.ErrNotLoggedIn
				}
				return client, nil
			}, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			r := result.Babysitter
			if tc.name == "briefer" {
				r = result.Briefer
			}
			if calls != 1 || r.ContextTokens != tc.tokens || r.Provider != "codex" || r.Effort != "low" || r.ServiceTier != "priority" || len(r.Fallback) != len(catalogRole.Fallback) {
				t.Fatal(result, calls)
			}
		})
	}
}

func TestRunRolesBabysitterOff(t *testing.T) {
	role := config.Role{Provider: "xai", Model: "grok-4.7"}
	roles := config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role, Designer: role}
	result, err := runRoles(context.Background(), roles, func(provider string) (*codex.Client, error) {
		if provider != "xai" {
			t.Error("disabled role requested catalog", provider)
		}
		return nil, codex.ErrNotLoggedIn
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || result.Babysitter.Provider != "" || result.Babysitter.Model != "" {
		t.Fatal(result, err)
	}
}
