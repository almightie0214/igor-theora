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
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.WriteString(w, `{"models":[{"slug":"watch-model","context_window":272000,"max_context_window":872000}]}`)
	}))
	defer server.Close()
	auth := &codex.Auth{AccessToken: "test", AccountID: "account", ExpiresAt: time.Now().Add(time.Hour)}
	client := codex.NewClient(auth, codex.Options{CatalogURL: server.URL})
	role := config.Role{Provider: "xai", Model: "grok-4.7"}
	roles := config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role, Babysitter: config.Role{Provider: "codex", Model: "watch-model", Effort: "low", ServiceTier: "priority", Fallback: []config.Role{role}}}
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
	if calls != 1 || r.ContextTokens != 500000 || r.Provider != "codex" || r.Effort != "low" || r.ServiceTier != "priority" || len(r.Fallback) != 1 {
		t.Fatal(result, calls)
	}
}

func TestRunRolesBabysitterOff(t *testing.T) {
	role := config.Role{Provider: "xai", Model: "grok-4.7"}
	roles := config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role}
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
