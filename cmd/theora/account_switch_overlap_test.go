package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestFileProviderKeepsRejectedAfterLateResult(t *testing.T) {
	t.Parallel()
	for _, late := range []string{"success", "exhausted", "failed"} {
		t.Run(late, func(t *testing.T) { checkLateSameAccount(t, late) })
	}
}

func checkLateSameAccount(t *testing.T, late string) {
	var p *fileProvider
	var calls []string
	var rejected accountState
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key != "codex" {
			sendCompleted(w)
			return
		}
		if r.Header.Get("session_id") == "nested" {
			w.WriteHeader(400)
			fmt.Fprint(w, "first A rejection")
			return
		}
		// Both requests selected A. The nested request rejects it and switches
		// to B before the outer request returns its success or exhaustion.
		result, err := p.Complete(context.Background(), codex.Request{CacheKey: "nested"})
		if err != nil || result.Status != "completed" {
			t.Error("nested request did not switch to B", result, err)
		}
		rejected = readStateFile(t, p.statePath).Accounts["codex"]
		switch late {
		case "success":
			sendCompleted(w)
		case "exhausted":
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
		case "failed":
			sendFailed(w, "usage_limit_reached", "late exhaustion")
		}
	}))
	defer srv.Close()
	p = newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	want := []string{"codex", "codex", "codex-2"}
	if late != "success" {
		want = append(want, "codex-2")
	}
	assertAccountCalls(t, calls, want)
	state := readStateFile(t, p.statePath)
	if rejected.State != "rejected" || state.Accounts["codex"] != rejected || state.Accounts["codex-2"].State != "active" {
		t.Fatal("late result erased or changed the original rejection", rejected, state)
	}
	assertSwitchSuccess(t, p)
	until := p.now().Add(11 * time.Minute)
	p.now = func() time.Time { return until }
	assertSwitchSuccess(t, p)
	assertAccountCalls(t, calls, append(want, "codex-2", "codex-2"))
	if readStateFile(t, p.statePath).Accounts["codex"] != rejected {
		t.Fatal("rejection did not last beyond late exhaustion cooldown")
	}
}
