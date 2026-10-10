package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// pollSignals is the child's quota job slot over p, with its own store.
func pollSignals(t *testing.T, p *fileProvider) *childSignals {
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p.store = s
	ctx, cancel := context.WithCancel(context.Background())
	signals := &childSignals{project: filepath.Dir(filepath.Dir(p.dir)), ctx: ctx, cancel: cancel, store: s, now: p.now, wake: "invalid-test-address", query: p.quota, due: p.pollDue}
	t.Cleanup(signals.close)
	return signals
}

// pollOnce runs one tick's poll and reports whether a query job started; a
// started job is awaited.
func pollOnce(t *testing.T, signals *childSignals) bool {
	signals.mu.Lock()
	before := signals.done
	signals.mu.Unlock()
	signals.poll()
	signals.mu.Lock()
	done := signals.done
	signals.mu.Unlock()
	if done == before {
		return false
	}
	awaitSignal(t, done)
	return true
}

func TestSkippedAccountPolledEveryTenMinutes(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	var p *fileProvider
	used := 100
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) { sendCompleted(w) }, func(w http.ResponseWriter, key string) {
		fmt.Fprintf(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":%d,"limit_window_seconds":18000,"reset_at":%d}}}`, used, p.now().Add(time.Hour).Unix())
	})
	p = newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	start := p.now()
	now := start
	p.now = func() time.Time { return now }
	signals := pollSignals(t, p)
	req := quotaRequest("codex", "first")

	// No skipped account: no query.
	seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 99, ResetsAt: start.Add(time.Hour)})
	if pollOnce(t, signals) {
		t.Fatal("polled without a skipped account", targets.calls)
	}
	// A skipped account never queried (as after a restart) is queried at once.
	seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: start.Add(time.Hour)})
	completeTo(t, p, req, "codex-2", "first")
	if !pollOnce(t, signals) {
		t.Fatal("skipped account was not queried")
	}
	completeTo(t, p, req, "codex-2", "first")
	assertAccountCalls(t, targets.calls, []string{"codex-2/first", "codex/quota", "codex-2/first"})
	// Before ten minutes: no query, the target is still skipped.
	now = start.Add(10*time.Minute - time.Second)
	if pollOnce(t, signals) {
		t.Fatal("polled inside ten minutes", targets.calls)
	}
	// At ten minutes: one query; 99 sends the next request back to codex.
	used = 99
	now = start.Add(10 * time.Minute)
	if !pollOnce(t, signals) {
		t.Fatal("skipped account was not queried after ten minutes")
	}
	completeTo(t, p, req, "codex", "first")
	// Nothing is skipped any more: no query even ten minutes later.
	now = start.Add(30 * time.Minute)
	if pollOnce(t, signals) {
		t.Fatal("polled an account that is no longer skipped")
	}
	assertAccountCalls(t, targets.calls, []string{"codex-2/first", "codex/quota", "codex-2/first", "codex/quota", "codex/first"})
	if row := quotaRowsByKey(t, p.store)["codex"]; len(row.Windows) != 1 || row.Windows[0].UsedPercent != 99 {
		t.Fatal("poll result not saved", row)
	}
}

func TestPollSkipsLoggedOutAccount(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) { sendCompleted(w) }, func(w http.ResponseWriter, key string) {
		w.WriteHeader(503)
	})
	p := newQuotaSkipProvider(t, "codex", srv.URL, false, nil)
	signals := pollSignals(t, p)
	wake, accepted := quotaListener(t)
	signals.wake = wake
	if err := os.Remove(p.files["codex-2"].path); err != nil {
		t.Fatal(err)
	}
	full := codex.QuotaWindow{Label: "1주", UsedPercent: 100, ResetsAt: p.now().Add(7 * 24 * time.Hour)}
	// Logged out (codex-2) or never present (codex-3, a stored row only).
	seedQuota(p, "codex-2", "", full)
	seedQuota(p, "codex-3", "", full)
	for i := 0; i < 3; i++ {
		if pollOnce(t, signals) {
			t.Fatal("polled an account without an auth file", targets.calls)
		}
	}
	select {
	case <-accepted:
		t.Fatal("poll without a query sent a wake")
	default:
	}
	// A logged-in skipped account is still queried, and only it.
	seedQuota(p, "codex", "", full)
	if !pollOnce(t, signals) {
		t.Fatal("logged-in skipped account was not queried")
	}
	awaitSignal(t, accepted)
	if pollOnce(t, signals) {
		t.Fatal("polled again inside ten minutes", targets.calls)
	}
	assertAccountCalls(t, targets.calls, []string{"codex/quota"})
}

func TestPollLeavesRefreshRequest(t *testing.T) {
	t.Parallel()
	var targets quotaTargets
	release := make(chan struct{})
	srv := targets.server(t, func(w http.ResponseWriter, key, model string) {}, func(w http.ResponseWriter, key string) {
		<-release
		w.WriteHeader(503)
	})
	p := newQuotaSkipProvider(t, "codex", srv.URL, true, nil)
	signals := pollSignals(t, p)
	seedQuota(p, "codex", "", codex.QuotaWindow{Label: "5h", UsedPercent: 100, ResetsAt: p.now().Add(time.Hour)})
	signals.poll()
	if err := writeRuntimeSignal(signals.project, "quota"); err != nil {
		t.Fatal(err)
	}
	signals.check()
	if _, err := os.Stat(runtimePath(signals.project, "quota")); err != nil {
		t.Fatal("running poll dropped the refresh request", err)
	}
	close(release)
	signals.mu.Lock()
	done := signals.done
	signals.mu.Unlock()
	awaitSignal(t, done)
	signals.check()
	if _, err := os.Stat(runtimePath(signals.project, "quota")); !os.IsNotExist(err) {
		t.Fatal("refresh request not taken after the poll", err)
	}
	signals.mu.Lock()
	refreshing := signals.done != done && !signals.polling
	signals.mu.Unlock()
	if !refreshing {
		t.Fatal("refresh did not start after the poll")
	}
}
