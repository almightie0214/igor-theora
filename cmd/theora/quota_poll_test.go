package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func refreshSignals(t *testing.T, p *fileProvider) *childSignals {
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p.store = s
	ctx, cancel := context.WithCancel(context.Background())
	signals := &childSignals{project: filepath.Dir(filepath.Dir(p.dir)), ctx: ctx, cancel: cancel, store: s, now: p.now, wake: "invalid-test-address", query: p.quota}
	t.Cleanup(signals.close)
	return signals
}

func TestNoSkippedAccountPoll(t *testing.T) {
	t.Parallel()
	project := gitProject(t)
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	var seconds, queries atomic.Int64
	queried := make(chan struct{}, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries.Add(1)
		fmt.Fprintf(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":99,"limit_window_seconds":18000,"reset_at":%d}}}`, start.Add(time.Hour).Unix())
		queried <- struct{}{}
	}))
	defer srv.Close()
	p := newFileProvider(project, nil)
	p.now = func() time.Time { return start.Add(time.Duration(seconds.Load()) * time.Second) }
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	writeProviderLogin(t, filepath.Join(p.dir, "codex-auth.json"), "codex", "codex", start.Add(24*time.Hour), start)
	if _, err := p.client(context.Background(), "codex"); err != nil {
		t.Fatal(err)
	}
	connectQuotaClient(p, "codex", srv.URL, nil)
	seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: start.Add(time.Hour)})
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p.store = s
	repo, err := gitops.Open(context.Background(), project, "main")
	if err != nil {
		t.Fatal(err)
	}
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p.wake = port.listener.Addr().String()
	cfg := config.Default(project, config.DefaultRoles(project))
	ticks := make(chan struct{}, 16)
	role := engine.Role{ContextTokens: 1000}
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: p, Clock: wakeClock{}, Limits: engineLimits(cfg), ProjectPath: project, Branch: "main", Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}, AfterTick: func() { ticks <- struct{}{} }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveChild(ctx, project, deps, port, p.quota) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(30 * time.Second):
			t.Error("child did not stop")
		}
	}()
	awaitSignal(t, ticks)
	for _, elapsed := range []int64{600, 1800} {
		seconds.Store(elapsed)
		connectWake(p.wake)
		awaitSignal(t, ticks)
		if queries.Load() != 0 {
			t.Fatal("skipped account queried on tick", queries.Load())
		}
	}
	if err := writeRuntimeSignal(project, "quota"); err != nil {
		t.Fatal(err)
	}
	connectWake(p.wake)
	awaitSignal(t, queried)
	awaitSignal(t, ticks)
	// The refresh job saves before its completion wake produces this tick.
	deadline := time.After(15 * time.Second)
	for len(quotaRowsByKey(t, s)["codex"].Windows) == 0 {
		select {
		case <-ticks:
		case <-deadline:
			t.Fatal("manual refresh did not save quota")
		}
	}
	row := quotaRowsByKey(t, s)["codex"]
	if queries.Load() != 1 || row.Windows[0].UsedPercent != 99 {
		t.Fatal("manual refresh result", queries.Load(), row)
	}
	p.mu.Lock()
	_, skipped := p.quotaSkip("codex", "codex", "first", p.now())
	p.mu.Unlock()
	if skipped {
		t.Fatal("manual refresh did not make account usable")
	}
}

// With polling removed, a manual refresh still excludes logged-out accounts.
func TestPollSkipsLoggedOutAccount(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	srv := targets.server(t, noModelCall(t), func(w http.ResponseWriter, key string) { w.WriteHeader(503) })
	p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	signals := refreshSignals(t, p)
	if err := os.Remove(p.files["codex-2"].path); err != nil {
		t.Fatal(err)
	}
	full := codex.QuotaWindow{Label: "1주", UsedPercent: 100, ResetsAt: p.now().Add(7 * 24 * time.Hour)}
	seedQuota(p, "codex-2", "", full)
	seedQuota(p, "codex-3", "", full)
	signals.refresh()
	assertAccountCalls(t, targets.calls, []string{"codex/quota"})
}

// With no periodic job to wait for, an active manual refresh covers the request.
func TestPollLeavesRefreshRequest(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	release, entered := make(chan struct{}, 1), make(chan struct{}, 4)
	defer close(release)
	srv := targets.server(t, noModelCall(t), func(w http.ResponseWriter, key string) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(503)
	})
	p := newQuotaSkipProvider(t, "codex", srv.URL, true, nil)
	signals := refreshSignals(t, p)
	if err := writeRuntimeSignal(signals.project, "quota"); err != nil {
		t.Fatal(err)
	}
	signals.check()
	awaitSignal(t, entered)
	signals.mu.Lock()
	done := signals.done
	signals.mu.Unlock()
	if err := writeRuntimeSignal(signals.project, "quota"); err != nil {
		t.Fatal(err)
	}
	signals.check()
	release <- struct{}{}
	awaitSignal(t, done)
	if _, err := os.Stat(runtimePath(signals.project, "quota")); !os.IsNotExist(err) {
		t.Fatal("running refresh did not cover request", err)
	}
	assertAccountCalls(t, targets.calls, []string{"codex/quota"})
}
