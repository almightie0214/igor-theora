package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestFileProviderModelUnsupportedSwitches(t *testing.T) {
	t.Parallel()
	t.Run("switches", func(t *testing.T) { checkModelUnsupportedSwitch(t) })
	t.Run("only account", func(t *testing.T) { checkModelUnsupportedOnlyAccount(t) })
	t.Run("overloaded", func(t *testing.T) { checkOverloadedDoesNotSwitch(t) })
}

func checkModelUnsupportedSwitch(t *testing.T) {
	var calls []string
	var bodies []string
	detail := "The 'm' model is not supported when using Codex with a ChatGPT account. " + strings.Repeat("가", 250)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		if key == "codex" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"detail":%q}`, detail)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	wake, _ := quotaListener(t)
	p.wake = wake
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	if len(bodies) < 2 || bodies[0] != bodies[1] || !strings.Contains(bodies[0], "same-question") || !strings.Contains(bodies[0], "fake-model") {
		t.Fatal("switch changed the request", bodies)
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2"})
	state := readStateFile(t, p.statePath)
	reason := state.Accounts["codex"].Reason
	until := p.now().Add(time.Hour).Format(time.RFC3339)
	if state.Accounts["codex"].State != "exhausted" || state.Accounts["codex"].Until != until || !strings.HasPrefix(reason, "model_unsupported:") || len([]rune(reason)) != 200 {
		t.Fatalf("account state %+v", state.Accounts["codex"])
	}
	assertModelUnsupportedLog(t, logs.String(), detail)
	assertSwitchSuccess(t, p)
	assertAccountCalls(t, calls, []string{"codex", "codex-2", "codex-2"})
}

func assertModelUnsupportedLog(t *testing.T, logs, detail string) {
	count := strings.Count(logs, "provider model unsupported")
	if count != 1 || strings.Count(logs, `"level":"WARN"`) != 1 {
		t.Fatalf("warn lines: %s", logs)
	}
	var line map[string]string
	for _, raw := range strings.Split(logs, "\n") {
		if strings.Contains(raw, "provider model unsupported") {
			if err := json.Unmarshal([]byte(raw), &line); err != nil {
				t.Fatal(err)
			}
		}
	}
	if line["provider"] != "codex" || line["account"] != "codex" || line["model"] != "fake-model" || !strings.Contains(line["body"], "model is not supported") || len([]rune(line["body"])) > 200 || strings.Contains(line["body"], detail) {
		t.Fatalf("warn fields: %#v", line)
	}
}

func checkModelUnsupportedOnlyAccount(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if len(calls) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"detail":"The 'm' model is not supported when using Codex with a ChatGPT account."}`)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	if err := os.Remove(filepath.Join(p.dir, "codex-auth-2.json")); err != nil {
		t.Fatal(err)
	}
	delete(p.files, "codex-2")
	switchClient(p, "codex", srv.URL, nil)
	_, err := p.Complete(context.Background(), switchRequest())
	var exhausted *codex.ErrAccountExhausted
	until := p.now().Add(time.Hour)
	if !errors.As(err, &exhausted) || !exhausted.Until.Equal(until) || !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatal(err)
	}
	assertAccountCalls(t, calls, []string{"codex"})
	p.now = func() time.Time { return until }
	assertSwitchSuccess(t, p)
	assertAccountCalls(t, calls, []string{"codex", "codex"})
}

func checkOverloadedDoesNotSwitch(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		sendFailed(w, "server_is_overloaded", "Our servers are currently overloaded. Please try again later.")
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	result, err := p.Complete(context.Background(), switchRequest())
	var rejected *codex.ErrProviderRejected
	var exhausted *codex.ErrAccountExhausted
	if result.Status != "" || !errors.Is(err, codex.ErrProviderUnavailable) || errors.As(err, &rejected) || errors.As(err, &exhausted) {
		t.Fatalf("result %+v err %v", result, err)
	}
	assertAccountCalls(t, calls, []string{"codex", "codex", "codex", "codex", "codex", "codex"})
	if p.state.Accounts["codex"].State != "" || p.state.Accounts["codex-2"].State != "" {
		t.Fatalf("overload recorded account state: %+v", p.state.Accounts)
	}
	if data, readErr := os.ReadFile(p.statePath); readErr == nil {
		var state accountsState
		if json.Unmarshal(data, &state) != nil || state.Accounts["codex"].State != "" || state.Accounts["codex-2"].State != "" {
			t.Fatalf("overload wrote account state: %s", data)
		}
	}
}
