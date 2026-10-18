package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// A model denial cooldown still survives the restart in accounts.state. A
// usage block survives through the quotas table instead (§17.39-3): the old
// usage exhaustion record is dropped and the stored 100% window skips.
func TestRunDepsWithAccountCooldown(t *testing.T) {
	t.Parallel()
	for _, usage := range []bool{false, true} {
		for _, number := range []int{1, 2} {
			name := accountKey("xai", number) + "/model"
			if usage {
				name = accountKey("xai", number) + "/usage"
			}
			t.Run(name, func(t *testing.T) { checkCooldownStart(t, number, usage) })
		}
	}
}

func checkCooldownStart(t *testing.T, number int, usage bool) {
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	// xAI avoids startup CLI-version requests. Catalog requests are injected
	// locally; every role has a known model/context configuration.
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	until := now.Add(time.Hour)
	key := accountKey("xai", number)
	authPath := filepath.Join(dir, ".theora", "config", accountFileName("xai", number, ".json"))
	writeProviderLogin(t, authPath, "xai", "fake-account", now.Add(24*time.Hour), now)
	statePath := filepath.Join(dir, ".theora", "data", "accounts.state")
	saved := writeStartCooldown(t, dir, key, now, usage)
	// Exercise the actual dependency construction used by runEngine, not just
	// the fileProvider constructor. Restored cooldown must not abort startup.
	deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, nil)
	if err != nil {
		t.Fatal("cooldown prevented dependency construction", err)
	}
	defer closeDeps()
	t.Run("judge", func(t *testing.T) {
		if judge, ok := deps.Judge.(liveJudge); !ok || judge.Ready() || deps.JudgeSettings.Model != "jev-latest" {
			t.Fatalf("startup judge: %#v %+v", deps.Judge, deps.JudgeSettings)
		}
	})
	p := deps.Provider.(*fileProvider)
	p.now = func() time.Time { return now }
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		sendCompleted(w)
	}))
	defer srv.Close()
	// Even with a ready client and injected endpoint, Complete cannot contact
	// the blocked account until its reset has elapsed.
	if p.files[key] == nil {
		p.files[key] = &providerFile{path: authPath}
	}
	if _, err := p.loadClient("xai", p.files[key]); err != nil {
		t.Fatal(err)
	}
	switchClient(p, key, srv.URL, nil)
	for i := 0; i < 2; i++ {
		_, err := p.Complete(context.Background(), codex.Request{Provider: "xai", Model: "grok-test", CacheKey: "startup"})
		var exhausted *codex.ErrAccountExhausted
		if !errors.As(err, &exhausted) || !exhausted.Until.Equal(until) || !errors.Is(err, codex.ErrProviderUnavailable) {
			t.Fatal("cooldown did not reach request backoff", err)
		}
	}
	state, kept := readStateFile(t, statePath).Accounts[key]
	if calls != 0 || kept == usage || (!usage && state != saved) {
		t.Fatal("startup consumed or kept the wrong cooldown", calls, state)
	}
	if err := os.Remove(authPath); err != nil {
		t.Fatal(err)
	}
	// A stale cooldown must not excuse a missing credential file at startup.
	_, _, err = runDeps(context.Background(), cfg, nil)
	assertProviderBody(t, err, "not logged in to xai; run theora login --provider xai")
}

// writeStartCooldown records an exhausted entry for key that ends an hour
// after now. A usage entry (old reason "limit") also stores a 100% window in
// the quotas table, which is what blocks the account after the restart.
func writeStartCooldown(t *testing.T, dir, key string, now time.Time, usage bool) accountState {
	until := now.Add(time.Hour)
	saved := accountState{State: "exhausted", Until: until.Format(time.RFC3339), Reason: "model_unsupported: m", At: now}
	if usage {
		saved.Reason = "limit"
		saveStartQuota(t, dir, key, codex.QuotaWindow{Label: "1주", UsedPercent: 100, ResetsAt: until})
	}
	statePath := filepath.Join(dir, ".theora", "data", "accounts.state")
	if err := writeAccountState(statePath, accountsState{Accounts: map[string]accountState{key: saved}, CacheKeys: map[string]accountCache{}}); err != nil {
		t.Fatal(err)
	}
	return saved
}

func saveStartQuota(t *testing.T, dir, key string, w codex.QuotaWindow) {
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q := storedQuota(codex.Quota{Windows: []codex.QuotaWindow{w}})
	if err := s.SaveQuota(context.Background(), key, q, w.ResetsAt.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
}
